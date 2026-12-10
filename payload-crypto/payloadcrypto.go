// Package payloadcrypto implements node-payload encryption at rest.
//
// The raw vendor payload carries credentials (password / uuid / psk / private key), so
// it is sealed with XChaCha20-Poly1305 (a 256-bit SYMMETRIC AEAD) and the node id is
// bound as AAD. Key material comes from PHLOGO_PAYLOAD_KEY (32 bytes, base64 or
// 64-char hex). An absent key installs a process-local ephemeral key; an invalid key is
// a hard error. This is NOT a post-quantum algorithm.
package payloadcrypto

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	// KeyLen is the AES-256-grade symmetric key length.
	KeyLen = 32
	// NonceLen is the XChaCha20 nonce length (random per message).
	NonceLen = 24
	// KeyVersion is stamped next to each ciphertext for future rotation.
	KeyVersion int32 = 1
)

// Sealed is a sealed payload as stored in node_payloads.
type Sealed struct {
	KeyVersion int32
	Nonce      [NonceLen]byte
	Ciphertext []byte
}

// CryptoError is a typed crypto failure. Kind is one of: bad_key, seal, open, bad_nonce.
type CryptoError struct {
	Kind string
	Msg  string
}

func (e *CryptoError) Error() string { return e.Msg }

func badKey(msg string) error { return &CryptoError{Kind: "bad_key", Msg: msg} }
func sealErr() error          { return &CryptoError{Kind: "seal", Msg: "payload encryption failed"} }
func openErr() error {
	return &CryptoError{Kind: "open", Msg: "payload decryption failed (wrong key, tampered ciphertext, or wrong node id)"}
}

// PayloadKey holds 32 bytes of key material. It deliberately has no exported field and
// its String method refuses to reveal key bytes.
type PayloadKey struct {
	key [KeyLen]byte
}

func (k PayloadKey) String() string { return "PayloadKey(<redacted>)" }

// FromBytes constructs a key from raw bytes.
func FromBytes(key [KeyLen]byte) PayloadKey { return PayloadKey{key: key} }

// FromEncoded accepts a 64-char hex string, or base64/base64url with or without padding.
func FromEncoded(encoded string) (PayloadKey, error) {
	s := strings.TrimSpace(encoded)
	if len(s) == KeyLen*2 {
		if raw, err := hex.DecodeString(s); err == nil && len(raw) == KeyLen {
			var key [KeyLen]byte
			copy(key[:], raw)
			return PayloadKey{key: key}, nil
		}
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if raw, err := enc.DecodeString(s); err == nil && len(raw) == KeyLen {
			var key [KeyLen]byte
			copy(key[:], raw)
			return PayloadKey{key: key}, nil
		}
	}
	return PayloadKey{}, badKey(fmt.Sprintf("payload key must be 32 bytes (base64 or 64-char hex), got %d", len(s)))
}

// FromEnv returns nil when PHLOGO_PAYLOAD_KEY is unset or empty.
func FromEnv() (*PayloadKey, error) {
	v := os.Getenv("PHLOGO_PAYLOAD_KEY")
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	k, err := FromEncoded(v)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// Seal encrypts plaintext and binds it to aad (use AADFor).
func (k PayloadKey) Seal(aad, plaintext []byte) (Sealed, error) {
	aead, err := chacha20poly1305.NewX(k.key[:])
	if err != nil {
		return Sealed{}, sealErr()
	}
	var nonce [NonceLen]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Sealed{}, sealErr()
	}
	ciphertext := aead.Seal(nil, nonce[:], plaintext, aad)
	return Sealed{KeyVersion: KeyVersion, Nonce: nonce, Ciphertext: ciphertext}, nil
}

// Open decrypts a sealed payload; it fails on wrong key, tampered bytes or wrong AAD.
func (k PayloadKey) Open(aad, nonce, ciphertext []byte) ([]byte, error) {
	if len(nonce) != NonceLen {
		return nil, &CryptoError{Kind: "bad_nonce", Msg: fmt.Sprintf("bad nonce length: expected %d, got %d", NonceLen, len(nonce))}
	}
	aead, err := chacha20poly1305.NewX(k.key[:])
	if err != nil {
		return nil, openErr()
	}
	out, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, openErr()
	}
	return out, nil
}

// AADFor returns the AAD for a node payload: the node's hyphenated uuid string.
func AADFor(nodeID string) []byte { return []byte(nodeID) }

var (
	globalMu   sync.Mutex
	globalKey  *PayloadKey
	initOnce   sync.Once
	initResult bool
	initErr    error
)

func ephemeral() PayloadKey {
	var key [KeyLen]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic("payloadcrypto: cannot generate ephemeral key: " + err.Error())
	}
	return PayloadKey{key: key}
}

// InitFromEnv installs the process key. true = configured key installed; false = an
// ephemeral key is in use (payloads will not survive a restart).
func InitFromEnv() (bool, error) {
	initOnce.Do(func() {
		k, err := FromEnv()
		if err != nil {
			initErr = err
			return
		}
		globalMu.Lock()
		defer globalMu.Unlock()
		if k != nil {
			globalKey = k
			initResult = true
		} else {
			eph := ephemeral()
			globalKey = &eph
			initResult = false
		}
	})
	if initErr != nil {
		return false, initErr
	}
	return initResult, nil
}

// Global returns the process-wide key (configured, or the ephemeral fallback).
func Global() *PayloadKey {
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalKey == nil {
		eph := ephemeral()
		globalKey = &eph
	}
	return globalKey
}

// IsBadKey reports whether err is a bad-key error.
func IsBadKey(err error) bool {
	var e *CryptoError
	return errors.As(err, &e) && e.Kind == "bad_key"
}

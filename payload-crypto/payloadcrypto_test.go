package payloadcrypto

import (
	"encoding/base64"
	"testing"
)

const testHex = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

func testKey(t *testing.T) PayloadKey {
	t.Helper()
	k, err := FromEncoded(testHex)
	if err != nil {
		t.Fatalf("hex key: %v", err)
	}
	return k
}

func TestRoundtripBindsTheNodeID(t *testing.T) {
	k := testKey(t)
	aad := AADFor("6f96f9e0-8d1d-4c1a-9d3f-1a2b3c4d5e6f")
	sealed, err := k.Seal(aad, []byte(`{"password":"pw"}`))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if sealed.KeyVersion != KeyVersion {
		t.Fatalf("key_version = %d", sealed.KeyVersion)
	}
	if len(sealed.Nonce) != NonceLen {
		t.Fatalf("nonce length = %d", len(sealed.Nonce))
	}
	out, err := k.Open(aad, sealed.Nonce[:], sealed.Ciphertext)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if string(out) != `{"password":"pw"}` {
		t.Fatalf("plaintext = %q", out)
	}
}

func TestCiphertextCannotMoveToAnotherNode(t *testing.T) {
	k := testKey(t)
	sealed, err := k.Seal(AADFor("node-a"), []byte("secret"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if _, err := k.Open(AADFor("node-b"), sealed.Nonce[:], sealed.Ciphertext); err == nil {
		t.Fatalf("ciphertext moved to another node must fail")
	}
}

func TestTamperingAndWrongKeyFail(t *testing.T) {
	k := testKey(t)
	aad := AADFor("n")
	sealed, err := k.Seal(aad, []byte("secret"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	sealed.Ciphertext[0] ^= 0x01
	if _, err := k.Open(aad, sealed.Nonce[:], sealed.Ciphertext); err == nil {
		t.Fatalf("tampered ciphertext must fail")
	}
	other := FromBytes([KeyLen]byte{9})
	fresh, _ := k.Seal(aad, []byte("secret"))
	if _, err := other.Open(aad, fresh.Nonce[:], fresh.Ciphertext); err == nil {
		t.Fatalf("wrong key must fail")
	}
}

func TestNonceLengthIsChecked(t *testing.T) {
	if _, err := testKey(t).Open([]byte("aad"), []byte{0, 0, 0}, []byte("x")); err == nil {
		t.Fatalf("bad nonce length must fail")
	}
}

func TestEncodedKeyAcceptsHexAndBase64(t *testing.T) {
	if _, err := FromEncoded(testHex); err != nil {
		t.Fatalf("hex key rejected: %v", err)
	}
	raw := [KeyLen]byte{7}
	b64 := base64.StdEncoding.EncodeToString(raw[:])
	fromB64, err := FromEncoded(b64)
	if err != nil {
		t.Fatalf("base64 key rejected: %v", err)
	}
	fromRaw := FromBytes(raw)
	aad := AADFor("n")
	sealed, _ := fromRaw.Seal(aad, []byte("x"))
	if _, err := fromB64.Open(aad, sealed.Nonce[:], sealed.Ciphertext); err != nil {
		t.Fatalf("base64 key must decrypt raw-key ciphertext: %v", err)
	}
	if _, err := FromEncoded("too-short"); err == nil || !IsBadKey(err) {
		t.Fatalf("short key must be bad_key, got %v", err)
	}
}

func TestGlobalKeyIsStable(t *testing.T) {
	a := Global()
	b := Global()
	aad := AADFor("n")
	sealed, err := a.Seal(aad, []byte("x"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if _, err := b.Open(aad, sealed.Nonce[:], sealed.Ciphertext); err != nil {
		t.Fatalf("global key must be stable: %v", err)
	}
}

func TestFromEnvUnsetReturnsNil(t *testing.T) {
	t.Setenv("PHLOGO_PAYLOAD_KEY", "")
	if k, err := FromEnv(); err != nil || k != nil {
		t.Fatalf("empty env must be nil,nil; got %v,%v", k, err)
	}
}

// Node fingerprint: per-protocol primary credential + repeated percent-decoding +
// SHA-256 over the canonical string. Go port of the Rust `fingerprint.rs` design.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// CurrentFingerprintVersion is v2: same canonical formula as v1, but marks the
	// epoch where parsers populate NetworkOptions with connection-affecting params.
	CurrentFingerprintVersion uint8 = 2
	// LegacyFingerprintVersion is the pre-v2 fingerprint version.
	LegacyFingerprintVersion uint8 = 1
)

// NormalizeCredential repeatedly percent-decodes until stable (max 16 rounds).
// Invalid escapes / invalid UTF-8 keep the string as-is (mirrors Go normalizeCredential).
func NormalizeCredential(s string) string {
	cur := s
	for i := 0; i < 16; i++ {
		decoded, err := url.PathUnescape(cur)
		if err != nil || !utf8.ValidString(decoded) {
			break
		}
		if decoded == cur {
			break
		}
		cur = decoded
	}
	return cur
}

func passwordOf(cred Credential) string {
	switch cred.Kind {
	case CredentialPassword:
		return cred.Password
	case CredentialUsernamePassword, CredentialTUIC:
		return cred.Password
	default:
		return ""
	}
}

// NodeAuth returns the per-protocol primary credential (mirrors Go nodeAuth switch).
func NodeAuth(ptype string, cred Credential) string {
	switch ptype {
	case "vmess", "vless":
		if cred.Kind == CredentialUUID {
			return cred.UUID
		}
		return ""
	case "trojan", "anytls", "hysteria", "hysteria2", "ss", "ssr":
		return passwordOf(cred)
	case "tuic":
		if cred.Kind == CredentialTUIC {
			if cred.UUID != "" {
				return cred.UUID + ":" + cred.Password
			}
			return cred.Password
		}
		if cred.Kind == CredentialPassword {
			return cred.Password
		}
		return ""
	case "wireguard":
		if cred.Kind == CredentialPrivateKey {
			return cred.PrivateKey
		}
		return ""
	case "socks5", "http", "mieru":
		switch cred.Kind {
		case CredentialUsernamePassword:
			return cred.Username + ":" + cred.Password
		case CredentialPassword:
			return ":" + cred.Password
		default:
			return ""
		}
	case "snell":
		if cred.Kind == CredentialPSK {
			return cred.PSK
		}
		return ""
	case "sudoku":
		if cred.Kind == CredentialKey {
			return cred.Key
		}
		return ""
	default:
		return ""
	}
}

func canonTransport(t *Transport) string {
	if t == nil {
		return "-"
	}
	if strings.TrimSpace(t.Kind) == "" && t.Path == nil && t.Host == nil && t.ServiceName == nil {
		return "-"
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return fmt.Sprintf("t:%s|%s|%s|%s", strings.TrimSpace(t.Kind), str(t.Path), str(t.Host), str(t.ServiceName))
}

func canonTLS(t *TLSSettings) string {
	if t == nil {
		return "-"
	}
	if !t.Enabled && t.SNI == nil && len(t.ALPN) == 0 && t.Reality == nil {
		return "-"
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return fmt.Sprintf("s:%t|%s|%s|%s", t.Enabled, str(t.SNI), strings.Join(t.ALPN, ","), str(t.Reality))
}

func jsonString(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// canonicalJSON emits object keys recursively sorted (identity independent of insertion
// order). Numbers/bools/null use encoding/json; strings avoid HTML escaping (serde_json
// does not HTML-escape either).
func canonicalJSON(v any) string {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, jsonString(k)+":"+canonicalJSON(x[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			parts = append(parts, canonicalJSON(item))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case string:
		return jsonString(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			// serde_json cannot represent these; keep deterministic text.
			return strconv.FormatFloat(x, 'g', -1, 64)
		}
		b, _ := json.Marshal(x)
		return string(b)
	case float32:
		b, _ := json.Marshal(float64(x))
		return string(b)
	case int:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case json.Number:
		return x.String()
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func canonNet(v map[string]any) string {
	if v == nil {
		return "-"
	}
	return canonicalJSON(v)
}

// ComputeIdentity computes identity_hash (hex of first 16 SHA-256 bytes); ok=false when
// protocol/server/port are empty (Go returns "").
func ComputeIdentity(nn *NormalizedNode) (string, bool) {
	if nn == nil || nn.Protocol == "" || nn.Server == "" || nn.Port == 0 {
		return "", false
	}
	auth := NormalizeCredential(NodeAuth(nn.Protocol, nn.Credentials))
	canonical := fmt.Sprintf("%s|%s|%d|%s|%s|%s|%s",
		nn.Protocol, nn.Server, nn.Port, auth, canonTransport(nn.Transport), canonTLS(nn.TLS), canonNet(nn.NetworkOptions))
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:16]), true
}

// Stamp fills IdentityHash + FingerprintVersion when identity is computable.
func Stamp(nn *NormalizedNode) {
	if hash, ok := ComputeIdentity(nn); ok {
		nn.IdentityHash = hash
		nn.FingerprintVersion = CurrentFingerprintVersion
	}
}

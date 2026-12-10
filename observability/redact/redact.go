// Package redact implements secret redaction helpers and a slog handler that DETECTS
// secret-named fields (it cannot rewrite a recorded record; callers must use the helpers).
// Go port of `crates/observability/src/redact.rs`.
package redact

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
)

// SecretFieldNames is the field-name whitelist used by the detector.
var SecretFieldNames = []string{
	"secret", "password", "passwd", "token", "psk", "private_key", "privatekey",
	"raw", "credential", "authorization", "cookie", "url", "dsn",
}

const (
	// Redacted is the fixed mask for a secret value.
	Redacted = "[REDACTED]"
	// RedactedDSN is written in place of a whole connection string.
	RedactedDSN = "[REDACTED-DSN]"
)

var credentialKeys = []string{"password", "passwd", "pwd", "secret", "token", "user", "username"}

// RedactSecret replaces any non-blank secret-bearing string with a fixed mask.
func RedactSecret(value string) string {
	if strings.TrimSpace(value) == "" {
		return value
	}
	return Redacted
}

// RedactSubscriptionURL keeps only scheme://host/path (queries carry tokens).
func RedactSubscriptionURL(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err != nil || u.Scheme == "" {
		return "[REDACTED-URL]"
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func fieldNameIsSecret(name string) bool {
	lower := strings.ToLower(name)
	for _, s := range SecretFieldNames {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// countSecretFields counts secret-named attributes in a record.
func countSecretFields(r slog.Record) int {
	n := 0
	r.Attrs(func(a slog.Attr) bool {
		if fieldNameIsSecret(a.Key) {
			n++
		}
		return true
	})
	return n
}

type redactHandler struct{ next slog.Handler }

// NewHandler wraps a slog.Handler with secret-field detection. The record is passed
// through unchanged; a violation is reported on stderr (the Rust layer's warning).
func NewHandler(next slog.Handler) slog.Handler { return &redactHandler{next: next} }

func (h *redactHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *redactHandler) Handle(ctx context.Context, r slog.Record) error {
	if n := countSecretFields(r); n > 0 {
		_, _ = fmt.Fprintf(os.Stderr, "redaction: %d secret-named fields were recorded and must be redacted at the call site\n", n)
	}
	return h.next.Handle(ctx, r)
}

func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &redactHandler{next: h.next.WithAttrs(attrs)}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{next: h.next.WithGroup(name)}
}

// RedactDSNInText removes a connection string's credentials from free-form text while
// preserving the failure class. Four passes: verbatim DSN, its password, URI userinfo,
// keyword credentials.
func RedactDSNInText(text, dsn string) string {
	out := text
	dsn = strings.TrimSpace(dsn)
	if dsn != "" {
		out = strings.ReplaceAll(out, dsn, RedactedDSN)
		if password, ok := dsnPassword(dsn); ok {
			scheme := dsnScheme(dsn)
			if scheme != "" && strings.Contains(scheme, strings.ToLower(password)) {
				return scrubURIUserinfo(scrubKeywordCredentials(out))
			}
			out = maskPasswordOccurrences(out, password)
		}
	}
	return scrubURIUserinfo(scrubKeywordCredentials(out))
}

// DSNDatabaseName returns the database name of a DSN (the only safe part to log).
func DSNDatabaseName(dsn string) string {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil {
		scheme := strings.ToLower(u.Scheme)
		if scheme == "postgres" || scheme == "postgresql" {
			return strings.TrimPrefix(u.Path, "/")
		}
	}
	for _, token := range strings.Fields(trimmed) {
		if key, value, ok := strings.Cut(token, "="); ok && strings.EqualFold(key, "dbname") {
			return value
		}
	}
	return dsnPathName(trimmed)
}

func dsnPathName(trimmed string) string {
	var authority string
	if i := strings.Index(trimmed, "://"); i >= 0 {
		authority = trimmed[i+3:]
	} else if strings.HasPrefix(trimmed, "//") {
		authority = trimmed[2:]
	} else {
		return ""
	}
	end := strings.IndexAny(authority, "/?#")
	if end < 0 {
		end = len(authority)
	}
	path := authority[end:]
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return strings.TrimPrefix(path, "/")
}

func dsnPassword(dsn string) (string, bool) {
	trimmed := strings.TrimSpace(dsn)
	if u, err := url.Parse(trimmed); err == nil {
		if p, ok := u.User.Password(); ok {
			return p, true
		}
	}
	for _, token := range strings.Fields(trimmed) {
		if key, value, ok := strings.Cut(token, "="); ok && strings.EqualFold(key, "password") {
			return value, true
		}
	}
	return "", false
}

func dsnScheme(dsn string) string {
	if i := strings.Index(dsn, "://"); i >= 0 {
		return strings.ToLower(dsn[:i])
	}
	return ""
}

func maskPasswordOccurrences(text, password string) string {
	if password == "" {
		return text
	}
	maskEverywhere := len(password) >= 6
	var out strings.Builder
	rest := text
	for {
		pos := strings.Index(rest, password)
		if pos < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:pos])
		after := rest[pos+len(password):]
		var beforeChar rune
		if pos > 0 {
			rs := []rune(rest[:pos])
			beforeChar = rs[len(rs)-1]
		}
		var afterChar rune
		if after != "" {
			afterChar = []rune(after)[0]
		}
		contextual := (pos > 0 && isCredentialDelimiter(beforeChar)) || (after != "" && isCredentialDelimiter(afterChar))
		if maskEverywhere || contextual {
			out.WriteString(Redacted)
		} else {
			out.WriteString(password)
		}
		rest = after
	}
}

func isCredentialDelimiter(c rune) bool {
	switch c {
	case ':', '=', '/', '"', '\'', '@':
		return true
	}
	return false
}

func scrubURIUserinfo(text string) string {
	var out strings.Builder
	rest := text
	for {
		pos := strings.Index(rest, "://")
		if pos < 0 {
			out.WriteString(rest)
			return out.String()
		}
		head := rest[:pos+3]
		out.WriteString(head)
		tail := rest[pos+3:]
		end := len(tail)
		for i, r := range tail {
			if r == '/' || r == '?' || r == '#' || isSpace(r) {
				end = i
				break
			}
		}
		authority := tail[:end]
		remainder := tail[end:]
		if at := strings.Index(authority, "@"); at >= 0 {
			out.WriteString(Redacted)
			out.WriteString("@")
			out.WriteString(authority[at+1:])
		} else {
			out.WriteString(authority)
		}
		rest = remainder
	}
}

func scrubKeywordCredentials(text string) string {
	var out strings.Builder
	bytes := []byte(text)
	i := 0
	for i < len(bytes) {
		matched := false
		if i == 0 || !isKeyByte(bytes[i-1]) {
			for _, key := range credentialKeys {
				if !strings.HasPrefix(text[i:], key) || i+len(key) >= len(bytes) || bytes[i+len(key)] != '=' {
					continue
				}
				out.WriteString(key)
				out.WriteString("=")
				i += len(key) + 1
				rest := text[i:]
				if rest != "" {
					q := rest[0]
					if q == '"' || q == '\'' {
						out.WriteString(Redacted)
						i++ // skip opening quote
						for i < len(bytes) {
							ch := text[i]
							i++
							if ch == q {
								break
							}
						}
					} else {
						out.WriteString(Redacted)
						for i < len(bytes) {
							ch := text[i]
							if isValueTerminator(rune(ch)) {
								break
							}
							i++
						}
					}
				}
				matched = true
				break
			}
		}
		if !matched {
			out.WriteByte(bytes[i])
			i++
		}
	}
	return out.String()
}

func isKeyByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f'
}

func isValueTerminator(c rune) bool {
	switch c {
	case ',', ';', '(', ')', '{', '}', '"', '\'', '&', '|':
		return true
	}
	return isSpace(c)
}

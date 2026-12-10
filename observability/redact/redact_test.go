package redact

import (
	"strings"
	"testing"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

func TestRedactsSecrets(t *testing.T) {
	if got := RedactSecret("vmess-uuid-1234"); got != Redacted {
		t.Fatalf("got %q", got)
	}
	if got := RedactSecret(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
	if got := RedactSecret("   "); got != "   " {
		t.Fatalf("blank: %q", got)
	}
}

func TestRedactsSubscriptionURLQuery(t *testing.T) {
	cases := map[string]string{
		"https://sub.example.com/abc?token=SECRET": "https://sub.example.com/abc",
		"http://x.y/z#frag":                        "http://x.y/z",
		"not a url":                                "[REDACTED-URL]",
	}
	for in, want := range cases {
		if got := RedactSubscriptionURL(in); got != want {
			t.Fatalf("RedactSubscriptionURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFieldWhitelist(t *testing.T) {
	for _, name := range []string{"password", "MIAOSPEED_SECRET", "raw_config", "jobs_dsn"} {
		if !fieldNameIsSecret(name) {
			t.Fatalf("%q must be secret", name)
		}
	}
	for _, name := range []string{"node_count", "run_id"} {
		if fieldNameIsSecret(name) {
			t.Fatalf("%q must not be secret", name)
		}
	}
}

func TestRedactDSNInTextDropsTheWholeDSN(t *testing.T) {
	dsn := "postgres://phlogo:card02-unique-pw@db.internal:5432/phlogo_jobs"
	text := "cannot connect to " + dsn + " while starting up"
	out := RedactDSNInText(text, dsn)
	if contains(out, "card02-unique-pw") || contains(out, "db.internal") {
		t.Fatalf("secret leaked: %s", out)
	}
	if !contains(out, RedactedDSN) || !contains(out, "while starting up") {
		t.Fatalf("context lost: %s", out)
	}
}

func TestRedactDSNInTextDropsPasswordOfRerenderedDSN(t *testing.T) {
	dsn := "postgres://phlogo:card02-unique-pw@db.internal:5432/phlogo_jobs"
	text := "connect failed: postgres://phlogo:card02-unique-pw@db.internal:5432/phlogo_jobs?sslmode=require"
	out := RedactDSNInText(text, dsn)
	if contains(out, "card02-unique-pw") {
		t.Fatalf("secret leaked: %s", out)
	}
}

func TestRedactDSNInTextMasksKeywordCredentials(t *testing.T) {
	out := RedactDSNInText("host=db password=hunter2 dbname=phlogo", "")
	if contains(out, "hunter2") || !contains(out, "dbname=phlogo") {
		t.Fatalf("bad output: %s", out)
	}
}

func TestRedactDSNInTextMasksURIUserinfo(t *testing.T) {
	out := RedactDSNInText("failed for postgres://alice:s3cr3t@db/x", "")
	if contains(out, "s3cr3t") || !contains(out, "db/x") {
		t.Fatalf("bad output: %s", out)
	}
}

func TestRedactDSNInTextKeepsFailureClass(t *testing.T) {
	out := RedactDSNInText("error connecting to server: password authentication failed for user \"phlogo\"",
		"postgres://phlogo:card02-unique-pw@db/phlogo")
	if !contains(out, "password authentication failed") || !contains(out, "error connecting to server") || contains(out, "card02-unique-pw") {
		t.Fatalf("bad output: %s", out)
	}
}

func TestRedactDSNInTextKeepsUnrelatedText(t *testing.T) {
	in := "worker started (fetch + check + scheduler)"
	if got := RedactDSNInText(in, ""); got != in {
		t.Fatalf("got %q", got)
	}
}

func TestRedactDSNInTextMasksShortPasswordInCredentialPosition(t *testing.T) {
	dsn := "postgres://phlogo:pw@db/phlogo"
	out := RedactDSNInText("cannot connect to postgres://phlogo:pw@db/phlogo", dsn)
	if contains(out, "pw@") {
		t.Fatalf("short password leaked: %s", out)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestTargetRedaction(t *testing.T) {
	if got := RedactHost("secret.example.com"); got == "secret.example.com" || !strings.HasPrefix(got, "host-") {
		t.Fatalf("host redaction = %q", got)
	}
	if RedactHost("secret.example.com") != RedactHost("SECRET.example.com") {
		t.Fatal("host redaction must be case-insensitive")
	}
	target := domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: "secret.example.com", Port: 443}}
	rendered := RedactTarget(target)
	if strings.Contains(rendered, "secret") || !strings.Contains(rendered, ":443") {
		t.Fatalf("target rendering = %q", rendered)
	}
	prov := domain.Provenance{
		Target: target, LocalAddress: "192.0.2.10:1234", RemoteAddress: "203.0.113.5:443",
		Source: domain.SourceActiveProbe, Observer: "local", Scope: domain.ScopePathEndToEnd,
		PathID: "11111111-1111-1111-1111-111111111111",
	}
	redacted := RedactProvenance(prov)
	if redacted.Target.Endpoint == nil || strings.Contains(redacted.Target.Endpoint.Host, "secret") {
		t.Fatalf("redacted provenance target = %+v", redacted.Target)
	}
	if strings.Contains(redacted.LocalAddress, "192.0.2.10") || strings.Contains(redacted.RemoteAddress, "203.0.113.5") {
		t.Fatalf("addresses were not redacted: %+v", redacted)
	}
	if redacted.PathID != prov.PathID {
		t.Fatal("opaque path id should remain stable for correlation")
	}
}

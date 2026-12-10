package filter

import "testing"

const sample = `{"operator":"and","conditions":[
  {"field":"health","operator":"eq","value":"alive"},
  {"field":"region","operator":"eq","value":"JP"},
  {"field":"score","operator":"gte","value":0.7}]}`

func TestParseOK(t *testing.T) {
	ast, err := Parse(sample)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if ast.Operator != "and" || len(ast.Conditions) != 3 {
		t.Fatalf("got %+v", ast)
	}
}

func TestRejectsUnknownField(t *testing.T) {
	_, err := Parse(`{"field":"password","operator":"eq","value":"x"}`)
	if e, ok := err.(*Error); !ok || e.Kind != "unknown_field" || e.Value != "password" {
		t.Fatalf("got %v", err)
	}
}

func TestRejectsUnknownOperator(t *testing.T) {
	_, err := Parse(`{"field":"region","operator":"like","value":"JP"}`)
	if e, ok := err.(*Error); !ok || e.Kind != "json" {
		t.Fatalf("got %v", err)
	}
}

func TestGeneratesParameterizedSQL(t *testing.T) {
	ast, err := Parse(sample)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	sql, params := ToSQL(ast, "hk")
	for _, want := range []string{"s.health = $2", "n.region = $3", "sc.score >= $4::float8"} {
		if !containsString(sql, want) {
			t.Fatalf("sql missing %q: %s", want, sql)
		}
	}
	want := []SqlParam{
		{Kind: "str", Str: "hk"},
		{Kind: "str", Str: "alive"},
		{Kind: "str", Str: "JP"},
		{Kind: "num", Num: 0.7},
	}
	if len(params) != len(want) {
		t.Fatalf("params = %#v", params)
	}
	for i := range want {
		if params[i] != want[i] {
			t.Fatalf("param %d = %#v, want %#v", i, params[i], want[i])
		}
	}
}

func TestLimitsEnforced(t *testing.T) {
	inner := `{"field":"region","operator":"eq","value":"JP"}`
	for i := 0; i < 8; i++ {
		inner = `{"operator":"not","condition":` + inner + `}`
	}
	if _, err := Parse(inner); err == nil {
		t.Fatalf("expected too deep")
	} else if e, ok := err.(*Error); !ok || e.Kind != "too_deep" {
		t.Fatalf("got %v", err)
	}

	conds := ""
	for i := 0; i < 33; i++ {
		if i > 0 {
			conds += ","
		}
		conds += `{"field":"region","operator":"eq","value":"r` + itoa(i) + `"}`
	}
	wide := `{"operator":"or","conditions":[` + conds + `]}`
	if _, err := Parse(wide); err == nil {
		t.Fatalf("expected too many conditions")
	} else if e, ok := err.(*Error); !ok || e.Kind != "too_many_conditions" {
		t.Fatalf("got %v", err)
	}
}

func TestEvalMatches(t *testing.T) {
	ast, _ := Parse(sample)
	region := "JP"
	okView := NodeView{Health: "alive", Region: &region, Score: 0.8, Protocol: "trojan", Server: "a.example.com"}
	if !Matches(okView, ast) {
		t.Fatalf("expected match")
	}
	other := "US"
	badView := okView
	badView.Region = &other
	if Matches(badView, ast) {
		t.Fatalf("expected no match")
	}
}

func TestEmptyAndUnlock(t *testing.T) {
	if _, err := Parse(""); err == nil {
		t.Fatalf("expected empty error")
	} else if e, ok := err.(*Error); !ok || e.Kind != "empty" {
		t.Fatalf("got %v", err)
	}
	if _, err := Parse("   "); err == nil {
		t.Fatalf("expected empty error")
	}
	ast, err := Parse(`{"field":"unlock","operator":"contains","value":"Netflix"}`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	unlocked := NodeView{Streaming: map[string]bool{"netflix": true}}
	if !Matches(unlocked, ast) {
		t.Fatalf("expected unlock match")
	}
	if Matches(NodeView{}, ast) {
		t.Fatalf("empty streaming must not match")
	}
}

func containsString(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

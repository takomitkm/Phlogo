package vproxyadapter

import (
	"reflect"
	"testing"
)

func TestSSCipherIsConnectionAffecting(t *testing.T) {
	a := map[string]any{"type": "ss", "server": "s", "port": 443, "password": "p", "cipher": "aes-256-gcm"}
	b := map[string]any{"type": "ss", "server": "s", "port": 443, "password": "p", "cipher": "chacha20-ietf-poly1305"}
	if reflect.DeepEqual(ConnectionOptions("ss", a), ConnectionOptions("ss", b)) {
		t.Fatalf("different ciphers must differ")
	}
}

func TestDisplayAndSourceFieldsExcluded(t *testing.T) {
	a := map[string]any{"type": "ss", "password": "p", "cipher": "aes-256-gcm", "name": "JP", "source_id": "x"}
	b := map[string]any{"type": "ss", "password": "p", "cipher": "aes-256-gcm", "name": "US", "source_id": "y"}
	if !reflect.DeepEqual(ConnectionOptions("ss", a), ConnectionOptions("ss", b)) {
		t.Fatalf("display/source must not change identity options")
	}
}

func TestNoExtraOptionsReturnsNil(t *testing.T) {
	if ConnectionOptions("trojan", map[string]any{"type": "trojan", "password": "p"}) != nil {
		t.Fatalf("plain trojan must return nil")
	}
}

func TestDialectFieldNamesNormalize(t *testing.T) {
	clash := map[string]any{"alterId": 0, "cipher": "auto"}
	singbox := map[string]any{"alterId": 0, "scy": "auto"}
	if !reflect.DeepEqual(ConnectionOptions("vmess", clash), ConnectionOptions("vmess", singbox)) {
		t.Fatalf("dialect field names must normalize")
	}
}

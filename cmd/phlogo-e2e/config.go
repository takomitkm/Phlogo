package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// deriveMihomoConfig writes a minimal Mihomo configuration that keeps the real
// proxies and proxy groups from src but removes TUN/DNS/controller settings that
// would conflict with an already running instance. Rules route everything to the
// selected group so measurements actually traverse the requested proxy.
func deriveMihomoConfig(srcPath, dstPath string, mixedPort, apiPort int, secret, group string) error {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	src := string(raw)
	proxies, err := yamlSection(src, "proxies", "proxy-groups")
	if err != nil {
		return err
	}
	groups, err := yamlSection(src, "proxy-groups", "rules")
	if err != nil {
		return err
	}
	if !sectionHasGroup(groups, group) {
		return fmt.Errorf("group %q not found in proxy-groups", group)
	}
	if mixedPort < 1 || mixedPort > 65535 || apiPort < 1 || apiPort > 65535 {
		return errors.New("ports must be within 1..65535")
	}
	if strings.TrimSpace(secret) == "" {
		return errors.New("secret is required for the derived instance")
	}
	var b strings.Builder
	b.WriteString("# Derived by phlogo-e2e for a real proxy validation run.\n")
	fmt.Fprintf(&b, "mixed-port: %d\n", mixedPort)
	b.WriteString("allow-lan: false\n")
	b.WriteString("mode: rule\n")
	b.WriteString("log-level: info\n")
	fmt.Fprintf(&b, "external-controller: 127.0.0.1:%d\n", apiPort)
	fmt.Fprintf(&b, "secret: %s\n", secret)
	b.WriteString("unified-delay: true\n")
	b.WriteString("tcp-concurrent: true\n")
	b.WriteString(proxies)
	if !strings.HasSuffix(proxies, "\n") {
		b.WriteString("\n")
	}
	b.WriteString(groups)
	if !strings.HasSuffix(groups, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("rules:\n")
	fmt.Fprintf(&b, "  - MATCH,%s\n", yamlScalar(group))
	return os.WriteFile(dstPath, []byte(b.String()), 0o600)
}

// yamlSection returns the top-level block from "name:" up to (excluding) the
// next top-level key. It does not attempt full YAML parsing; the Mihomo config is
// a flat top-level mapping and this preserves credentials byte-for-byte.
func yamlSection(src, name, next string) (string, error) {
	start := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `:\s*$`).FindStringIndex(src)
	end := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(next) + `:\s*$`).FindStringIndex(src)
	if start == nil {
		return "", fmt.Errorf("top-level %q section not found", name)
	}
	if end == nil || end[0] < start[0] {
		return "", fmt.Errorf("top-level %q section not found after %q", next, name)
	}
	return src[start[0]:end[0]], nil
}

func sectionHasGroup(groups, group string) bool {
	for _, line := range strings.Split(groups, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "- name:") {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(trimmed, "- name:"))
		name = strings.Trim(name, `"'`)
		if name == group {
			return true
		}
	}
	return false
}

func yamlScalar(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, ":#,{}[]&*!|>'\"%@`") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "?") {
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return s
}

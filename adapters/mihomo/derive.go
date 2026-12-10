package mihomo

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// DeriveOptions configures an agent-ready Mihomo config derived from a real YAML.
type DeriveOptions struct {
	MixedPort    int
	APIPort      int
	MeasurePort  int
	LiveGroup    string
	MeasureGroup string
	Secret       string
}

type groupInfo struct {
	name    string
	typ     string
	proxies []string
}

// DeriveConfig creates a minimal config that keeps the real proxies/groups but
// adds a dedicated measurement Selector group and a SOCKS listener bound to it.
// TUN, DNS and the original ports/controller are dropped so the instance cannot
// conflict with a live host.
func DeriveConfig(srcPath, dstPath string, opts DeriveOptions) error {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return err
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
	if opts.LiveGroup == "" {
		return errors.New("live group is required")
	}
	if opts.MeasureGroup == "" {
		opts.MeasureGroup = "__phlogo_measure"
	}
	if opts.MixedPort < 1 || opts.APIPort < 1 || opts.MeasurePort < 1 {
		return errors.New("ports must be positive")
	}
	if opts.Secret == "" {
		return errors.New("secret is required")
	}
	parsed := parseGroups(groups)
	live, ok := parsed[opts.LiveGroup]
	if !ok {
		return fmt.Errorf("live group %q not found", opts.LiveGroup)
	}
	if live.typ != "select" {
		return fmt.Errorf("live group %q is %s, not select", opts.LiveGroup, live.typ)
	}
	measure, hasMeasure := parsed[opts.MeasureGroup]
	if hasMeasure && measure.typ != "select" {
		return fmt.Errorf("measure group %q is %s, not select", opts.MeasureGroup, measure.typ)
	}
	leaf := leafNames(live, parsed)
	if len(leaf) == 0 {
		return errors.New("live group has no leaf proxy nodes")
	}
	groupsBlock := groups
	if !hasMeasure {
		var b strings.Builder
		b.WriteString("- name: ")
		b.WriteString(yamlScalar(opts.MeasureGroup))
		b.WriteString("\n  type: select\n  proxies:\n")
		for _, n := range leaf {
			b.WriteString("    - ")
			b.WriteString(yamlScalar(n))
			b.WriteString("\n")
		}
		groupsBlock += b.String()
	}
	var out strings.Builder
	out.WriteString("# Derived by phlogognosis-agent: real proxies + measurement listener.\n")
	fmt.Fprintf(&out, "mixed-port: %d\n", opts.MixedPort)
	out.WriteString("allow-lan: false\nmode: rule\nlog-level: info\n")
	fmt.Fprintf(&out, "external-controller: 127.0.0.1:%d\n", opts.APIPort)
	fmt.Fprintf(&out, "secret: %s\n", yamlScalar(opts.Secret))
	out.WriteString("unified-delay: true\ntcp-concurrent: true\n")
	out.WriteString("listeners:\n  - name: phlogo-measure\n    type: mixed\n    listen: 127.0.0.1\n")
	fmt.Fprintf(&out, "    port: %d\n    proxy: %s\n    udp: true\n", opts.MeasurePort, yamlScalar(opts.MeasureGroup))
	out.WriteString(proxies)
	if !strings.HasSuffix(proxies, "\n") {
		out.WriteString("\n")
	}
	out.WriteString(groupsBlock)
	if !strings.HasSuffix(groupsBlock, "\n") {
		out.WriteString("\n")
	}
	out.WriteString("rules:\n  - MATCH,")
	out.WriteString(yamlScalar(opts.LiveGroup))
	out.WriteString("\n")
	return os.WriteFile(dstPath, []byte(out.String()), 0o600)
}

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

func parseGroups(groups string) map[string]groupInfo {
	out := map[string]groupInfo{}
	re := regexp.MustCompile(`(?m)^\s*-\s*name:\s*(.+)$`)
	matches := re.FindAllStringSubmatchIndex(groups, -1)
	for i, m := range matches {
		name := strings.Trim(strings.TrimSpace(groups[m[2]:m[3]]), `"'`)
		end := len(groups)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		block := groups[m[0]:end]
		typ := ""
		if tm := regexp.MustCompile(`(?m)^\s*type:\s*(\S+)`).FindStringSubmatch(block); len(tm) == 2 {
			typ = strings.ToLower(tm[1])
		}
		var proxies []string
		pm := regexp.MustCompile(`(?ms)^\s+proxies:\s*\n(.*)`).FindStringSubmatch(block)
		if len(pm) == 2 {
			for _, line := range strings.Split(pm[1], "\n") {
				trimmed := strings.TrimSpace(line)
				if !strings.HasPrefix(trimmed, "- ") {
					continue
				}
				item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				item = strings.Trim(item, `"'`)
				if item != "" {
					proxies = append(proxies, item)
				}
			}
		}
		out[name] = groupInfo{name: name, typ: typ, proxies: proxies}
	}
	return out
}

func leafNames(group groupInfo, all map[string]groupInfo) []string {
	skip := regexp.MustCompile(`剩余流量|套餐到期|距离下次`)
	out := []string{}
	for _, n := range group.proxies {
		if _, isGroup := all[n]; isGroup {
			continue
		}
		switch n {
		case "DIRECT", "REJECT", "GLOBAL":
			continue
		}
		if skip.MatchString(n) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func yamlScalar(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, ":#,{}[]&*!|>'\"%@`") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "?") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

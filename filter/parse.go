// JSON -> AST with whitelist validation + resource limits.
package filter

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FieldWhitelist is the node-level field whitelist.
var FieldWhitelist = []string{
	"health", "region", "score", "protocol", "server", "source_id", "unlock",
}

// SourceFieldWhitelist is the source-level field whitelist.
var SourceFieldWhitelist = []string{"id", "identifier", "type", "status", "info"}

const (
	MaxASTDepth       = 8
	MaxConditionCount = 32
	MaxResultSize     = 1000
)

// Error is a typed filter error. Kind: unknown_field, unknown_operator, too_deep,
// too_many_conditions, json, empty.
type Error struct {
	Kind  string
	Value string
}

func (e *Error) Error() string {
	switch e.Kind {
	case "unknown_field":
		return "unknown field: " + e.Value
	case "unknown_operator":
		return "unknown operator: " + e.Value
	case "too_deep":
		return fmt.Sprintf("ast too deep (max %d)", MaxASTDepth)
	case "too_many_conditions":
		return fmt.Sprintf("too many conditions (max %d)", MaxConditionCount)
	case "json":
		return "json: " + e.Value
	case "empty":
		return "empty expression (no filtering)"
	default:
		return e.Value
	}
}

func validate(node FilterNode, depth int, leaves *int, allowed []string) error {
	if depth > MaxASTDepth {
		return &Error{Kind: "too_deep"}
	}
	switch node.Operator {
	case "and", "or":
		for _, c := range node.Conditions {
			if err := validate(c, depth+1, leaves, allowed); err != nil {
				return err
			}
		}
	case "not":
		if node.Condition != nil {
			if err := validate(*node.Condition, depth+1, leaves, allowed); err != nil {
				return err
			}
		}
	default:
		*leaves = *leaves + 1
		if *leaves > MaxConditionCount {
			return &Error{Kind: "too_many_conditions"}
		}
		found := false
		for _, f := range allowed {
			if f == node.Field {
				found = true
				break
			}
		}
		if !found {
			return &Error{Kind: "unknown_field", Value: node.Field}
		}
		if !CompareOp(node.Operator).Valid() {
			return &Error{Kind: "unknown_operator", Value: node.Operator}
		}
	}
	return nil
}

// Parse parses an AST JSON string against the node whitelist.
func Parse(text string) (FilterNode, error) {
	return ParseWith(text, FieldWhitelist)
}

// ParseWith parses against another whitelist.
func ParseWith(text string, allowed []string) (FilterNode, error) {
	if strings.TrimSpace(text) == "" {
		return FilterNode{}, &Error{Kind: "empty"}
	}
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return FilterNode{}, &Error{Kind: "json", Value: err.Error()}
	}
	node, err := parseJSONNode(raw)
	if err != nil {
		// serde errors surface as Json(...) in the Rust API; keep the same class.
		return FilterNode{}, &Error{Kind: "json", Value: err.Error()}
	}
	leaves := 0
	if err := validate(node, 1, &leaves, allowed); err != nil {
		return FilterNode{}, err
	}
	return node, nil
}

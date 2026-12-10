// Package filter is the typed Filter-AST (parse/eval/parameterized SQL).
// Go port of `crates/filter`; field/operator whitelists and limits are preserved.
package filter

import (
	"encoding/json"
	"fmt"
)

// CompareOp is the operator enum. The set itself is the whitelist.
type CompareOp string

const (
	OpEq       CompareOp = "eq"
	OpNe       CompareOp = "ne"
	OpGt       CompareOp = "gt"
	OpGte      CompareOp = "gte"
	OpLt       CompareOp = "lt"
	OpLte      CompareOp = "lte"
	OpIn       CompareOp = "in"
	OpNotIn    CompareOp = "not_in"
	OpContains CompareOp = "contains"
	OpIsNull   CompareOp = "is_null"
)

// Valid reports whether the operator name is one of the whitelist.
func (o CompareOp) Valid() bool {
	switch o {
	case OpEq, OpNe, OpGt, OpGte, OpLt, OpLte, OpIn, OpNotIn, OpContains, OpIsNull:
		return true
	}
	return false
}

// FilterNode is either a logical node (and/or/not) or a leaf condition.
type FilterNode struct {
	Operator   string // and | or | not | eq | ne | gt | gte | lt | lte | in | not_in | contains | is_null
	Conditions []FilterNode
	Condition  *FilterNode
	Field      string
	Value      any
}

// IsLogical reports whether the node is and/or/not.
func (n FilterNode) IsLogical() bool {
	return n.Operator == "and" || n.Operator == "or" || n.Operator == "not"
}

// ParseJSONNode converts a decoded JSON value into a FilterNode (hand-written because
// the wire format has no wrapper tag).
func parseJSONNode(v any) (FilterNode, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return FilterNode{}, fmt.Errorf("filter node must be an object")
	}
	op, ok := obj["operator"].(string)
	if !ok {
		return FilterNode{}, fmt.Errorf("missing operator")
	}
	switch op {
	case "and", "or":
		raw, ok := obj["conditions"].([]any)
		if !ok {
			return FilterNode{}, fmt.Errorf("`%s` requires conditions array", op)
		}
		conditions := make([]FilterNode, 0, len(raw))
		for _, item := range raw {
			c, err := parseJSONNode(item)
			if err != nil {
				return FilterNode{}, err
			}
			conditions = append(conditions, c)
		}
		return FilterNode{Operator: op, Conditions: conditions}, nil
	case "not":
		inner, ok := obj["condition"]
		if !ok {
			return FilterNode{}, fmt.Errorf("`not` requires condition")
		}
		c, err := parseJSONNode(inner)
		if err != nil {
			return FilterNode{}, err
		}
		return FilterNode{Operator: "not", Condition: &c}, nil
	default:
		opValue := CompareOp(op)
		if !opValue.Valid() {
			return FilterNode{}, fmt.Errorf("unknown operator: %s", op)
		}
		field, ok := obj["field"].(string)
		if !ok {
			return FilterNode{}, fmt.Errorf("`%s` requires field", op)
		}
		var value any
		if v, ok := obj["value"]; ok {
			value = v
		} else {
			value = true // is_null sentinel
		}
		return FilterNode{Operator: op, Field: field, Value: value}, nil
	}
}

// ValueAsString implements the Rust FilterValue::as_str helper.
func ValueAsString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// ValueAsNumber returns a numeric filter value.
func ValueAsNumber(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok
}

// ValueAsText converts a filter value to text (string/bool/number); lists fail.
func ValueAsText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		if x {
			return "true", true
		}
		return "false", true
	case float64:
		return formatFloat(x), true
	default:
		return "", false
	}
}

func formatFloat(f float64) string {
	return fmt.Sprintf("%v", f)
}

// MarshalJSON emits the wire shape (used only for diagnostics/tests).
func (n FilterNode) MarshalJSON() ([]byte, error) {
	if n.IsLogical() {
		if n.Operator == "not" {
			return json.Marshal(map[string]any{"operator": "not", "condition": n.Condition})
		}
		return json.Marshal(map[string]any{"operator": n.Operator, "conditions": n.Conditions})
	}
	return json.Marshal(map[string]any{"field": n.Field, "operator": n.Operator, "value": n.Value})
}

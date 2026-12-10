// In-memory boolean evaluation (sponsor matching / preview / tests).
package filter

import (
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// NodeView is the whitelist-shaped view of a node for evaluation.
type NodeView struct {
	Health    string
	Region    *string
	Score     float64
	Protocol  string
	Server    string
	SourceID  *uuid.UUID
	Streaming map[string]bool
}

func valueText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	default:
		return "", false
	}
}

func valueNumber(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok
}

func compareStrings(op CompareOp, a, b string) bool {
	switch op {
	case OpEq:
		return a == b
	case OpNe:
		return a != b
	case OpGt:
		return a > b
	case OpGte:
		return a >= b
	case OpLt:
		return a < b
	case OpLte:
		return a <= b
	default:
		return false
	}
}

// Matches evaluates the AST against a node view.
func Matches(node NodeView, ast FilterNode) bool {
	switch ast.Operator {
	case "and":
		for _, c := range ast.Conditions {
			if !Matches(node, c) {
				return false
			}
		}
		return true
	case "or":
		for _, c := range ast.Conditions {
			if Matches(node, c) {
				return true
			}
		}
		return false
	case "not":
		if ast.Condition == nil {
			return false
		}
		return !Matches(node, *ast.Condition)
	default:
		op := CompareOp(ast.Operator)
		switch ast.Field {
		case "health":
			v, ok := valueText(ast.Value)
			return ok && compareStrings(op, node.Health, v)
		case "region":
			if node.Region == nil {
				return op == OpIsNull
			}
			v, ok := valueText(ast.Value)
			return ok && compareStrings(op, *node.Region, v)
		case "score":
			v, ok := valueNumber(ast.Value)
			if !ok {
				return false
			}
			switch op {
			case OpEq:
				return node.Score == v
			case OpNe:
				return node.Score != v
			case OpGt:
				return node.Score > v
			case OpGte:
				return node.Score >= v
			case OpLt:
				return node.Score < v
			case OpLte:
				return node.Score <= v
			default:
				return false
			}
		case "protocol":
			v, ok := valueText(ast.Value)
			return ok && compareStrings(op, node.Protocol, v)
		case "server":
			v, ok := valueText(ast.Value)
			return ok && compareStrings(op, node.Server, v)
		case "source_id":
			if node.SourceID == nil {
				return op == OpIsNull
			}
			v, ok := valueText(ast.Value)
			if !ok {
				return false
			}
			switch op {
			case OpEq:
				return node.SourceID.String() == v
			case OpNe:
				return node.SourceID.String() != v
			default:
				return false
			}
		case "unlock":
			want, ok := valueText(ast.Value)
			if !ok {
				return false
			}
			hit := false
			for svc, ok := range node.Streaming {
				if ok && strings.EqualFold(svc, want) {
					hit = true
					break
				}
			}
			switch op {
			case OpContains, OpEq:
				return hit
			case OpNe:
				return !hit
			default:
				return false
			}
		default:
			return false
		}
	}
}

// SourceView is the whitelist-shaped view of a source.
type SourceView struct {
	ID         string
	Identifier string
	SourceType string
	Status     string
	Info       string
}

// MatchesSource evaluates the AST against a source view (`id|identifier|type|status|info`).
func MatchesSource(source SourceView, ast FilterNode) bool {
	switch ast.Operator {
	case "and":
		for _, c := range ast.Conditions {
			if !MatchesSource(source, c) {
				return false
			}
		}
		return true
	case "or":
		for _, c := range ast.Conditions {
			if MatchesSource(source, c) {
				return true
			}
		}
		return false
	case "not":
		if ast.Condition == nil {
			return false
		}
		return !MatchesSource(source, *ast.Condition)
	default:
		op := CompareOp(ast.Operator)
		field := ""
		switch ast.Field {
		case "id":
			field = source.ID
		case "identifier":
			field = source.Identifier
		case "type":
			field = source.SourceType
		case "status":
			field = source.Status
		case "info":
			field = source.Info
		default:
			return false
		}
		switch op {
		case OpContains:
			v, ok := valueText(ast.Value)
			return ok && strings.Contains(strings.ToLower(field), strings.ToLower(v))
		case OpIsNull:
			return field == ""
		default:
			v, ok := valueText(ast.Value)
			return ok && compareStrings(op, field, v)
		}
	}
}

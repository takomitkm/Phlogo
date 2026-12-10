// AST -> parameterized SQL (PostgreSQL $n placeholders). Column names are fixed by the
// whitelist mapping; user values always bind — never interpolated.
package filter

import "fmt"

// SqlParam is one bound parameter.
type SqlParam struct {
	Kind string // str | num | bool
	Str  string
	Num  float64
	Bool bool
}

func paramFromValue(v any) SqlParam {
	switch x := v.(type) {
	case string:
		return SqlParam{Kind: "str", Str: x}
	case float64:
		return SqlParam{Kind: "num", Num: x}
	case bool:
		return SqlParam{Kind: "bool", Bool: x}
	default:
		return SqlParam{Kind: "str", Str: ""}
	}
}

func columnOf(field string) string {
	switch field {
	case "health":
		return "s.health"
	case "score":
		return "sc.score"
	case "region":
		return "n.region"
	case "protocol":
		return "n.protocol"
	case "server":
		return "n.server"
	default:
		return "n.id"
	}
}

func viewColumnOf(field string) string {
	switch field {
	case "health":
		return "v.health"
	case "score":
		return "v.score"
	case "region":
		return "v.region"
	case "protocol":
		return "v.protocol"
	case "server":
		return "v.server"
	default:
		return "v.id"
	}
}

func opSQL(op CompareOp) string {
	switch op {
	case OpEq:
		return "="
	case OpNe:
		return "<>"
	case OpGt:
		return ">"
	case OpGte:
		return ">="
	case OpLt:
		return "<"
	case OpLte:
		return "<="
	default:
		return ""
	}
}

type compiler struct {
	params []SqlParam
}

func (c *compiler) push(p SqlParam) int {
	c.params = append(c.params, p)
	return len(c.params) // $n is 1-based
}

func (c *compiler) leaf(field string, op CompareOp, value any) string {
	switch {
	case field == "source_id" && op == OpEq:
		n := c.push(paramFromValue(value))
		return fmt.Sprintf("EXISTS (SELECT 1 FROM node_sources ns WHERE ns.node_id=n.id AND ns.source_id=$%d::uuid)", n)
	case field == "source_id" && op == OpNe:
		n := c.push(paramFromValue(value))
		return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM node_sources ns WHERE ns.node_id=n.id AND ns.source_id=$%d::uuid)", n)
	case field == "unlock" && (op == OpContains || op == OpEq):
		n := c.push(paramFromValue(value))
		return fmt.Sprintf("EXISTS (SELECT 1 FROM node_streaming ns2 WHERE ns2.node_id=n.id AND lower(ns2.service)=lower($%d) AND ns2.ok=true)", n)
	case field == "unlock" && op == OpNe:
		n := c.push(paramFromValue(value))
		return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM node_streaming ns2 WHERE ns2.node_id=n.id AND lower(ns2.service)=lower($%d) AND ns2.ok=true)", n)
	case op == OpIsNull:
		col := columnOf(field)
		if b, ok := value.(bool); ok && b {
			return col + " IS NULL"
		}
		return col + " IS NOT NULL"
	case op == OpIn || op == OpNotIn:
		col := columnOf(field)
		list := []any{value}
		if items, ok := value.([]any); ok {
			list = items
		}
		marks := make([]string, 0, len(list))
		for _, item := range list {
			n := c.push(paramFromValue(item))
			marks = append(marks, fmt.Sprintf("$%d", n))
		}
		if op == OpIn {
			return fmt.Sprintf("%s IN (%s)", col, join(marks, ","))
		}
		return fmt.Sprintf("%s NOT IN (%s)", col, join(marks, ","))
	default:
		col := columnOf(field)
		n := c.push(paramFromValue(value))
		if field == "score" {
			return fmt.Sprintf("%s %s $%d::float8", col, opSQL(op), n)
		}
		return fmt.Sprintf("%s %s $%d", col, opSQL(op), n)
	}
}

func (c *compiler) compile(node FilterNode) string {
	switch node.Operator {
	case "and":
		parts := make([]string, 0, len(node.Conditions))
		for _, child := range node.Conditions {
			parts = append(parts, c.compile(child))
		}
		return "(" + join(parts, " AND ") + ")"
	case "or":
		parts := make([]string, 0, len(node.Conditions))
		for _, child := range node.Conditions {
			parts = append(parts, c.compile(child))
		}
		return "(" + join(parts, " OR ") + ")"
	case "not":
		if node.Condition == nil {
			return "(NOT )"
		}
		return "(NOT " + c.compile(*node.Condition) + ")"
	default:
		return c.leaf(node.Field, CompareOp(node.Operator), node.Value)
	}
}

func (c *compiler) compileView(node FilterNode) string {
	switch node.Operator {
	case "and":
		parts := make([]string, 0, len(node.Conditions))
		for _, child := range node.Conditions {
			parts = append(parts, c.compileView(child))
		}
		return "(" + join(parts, " AND ") + ")"
	case "or":
		parts := make([]string, 0, len(node.Conditions))
		for _, child := range node.Conditions {
			parts = append(parts, c.compileView(child))
		}
		return "(" + join(parts, " OR ") + ")"
	case "not":
		if node.Condition == nil {
			return "(NOT )"
		}
		return "(NOT " + c.compileView(*node.Condition) + ")"
	default:
		field := node.Field
		op := CompareOp(node.Operator)
		value := node.Value
		switch {
		case field == "source_id" && op == OpEq:
			n := c.push(paramFromValue(value))
			return fmt.Sprintf("EXISTS (SELECT 1 FROM node_sources nsv WHERE nsv.node_id=v.id AND nsv.source_id=$%d::uuid)", n)
		case field == "source_id" && op == OpNe:
			n := c.push(paramFromValue(value))
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM node_sources nsv WHERE nsv.node_id=v.id AND nsv.source_id=$%d::uuid)", n)
		case field == "unlock":
			c.push(paramFromValue(value))
			return "FALSE"
		case op == OpIsNull:
			col := viewColumnOf(field)
			if b, ok := value.(bool); ok && b {
				return col + " IS NULL"
			}
			return col + " IS NOT NULL"
		case op == OpIn || op == OpNotIn:
			col := viewColumnOf(field)
			list := []any{value}
			if items, ok := value.([]any); ok {
				list = items
			}
			marks := make([]string, 0, len(list))
			for _, item := range list {
				n := c.push(paramFromValue(item))
				marks = append(marks, fmt.Sprintf("$%d", n))
			}
			if op == OpIn {
				return fmt.Sprintf("%s IN (%s)", col, join(marks, ", "))
			}
			return fmt.Sprintf("%s NOT IN (%s)", col, join(marks, ", "))
		case op == OpContains:
			col := viewColumnOf(field)
			n := c.push(paramFromValue(value))
			return fmt.Sprintf("(%s ILIKE '%%' || $%d || '%%' OR %s ILIKE $%d)", col, n, col, n)
		default:
			col := viewColumnOf(field)
			n := c.push(paramFromValue(value))
			if field == "score" {
				return fmt.Sprintf("%s %s $%d::float8", col, opSQL(op), n)
			}
			return fmt.Sprintf("%s %s $%d", col, opSQL(op), n)
		}
	}
}

func join(items []string, sep string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += sep
		}
		out += item
	}
	return out
}

// ToSQL compiles the AST into a SELECT with $1 = checker tag and expression params $2+.
func ToSQL(node FilterNode, checkerTag string) (string, []SqlParam) {
	c := &compiler{params: []SqlParam{{Kind: "str", Str: checkerTag}}}
	where := c.compile(node)
	sql := "SELECT n.id FROM nodes n " +
		"JOIN node_status s ON s.node_id = n.id AND s.checker_tag = $1 " +
		"JOIN node_scores sc ON sc.node_id = n.id AND sc.checker_tag = $1 " +
		"WHERE " + where
	return sql, c.params
}

// ToSearchSQL compiles the AST for the search view (where clause only, params start at $1).
func ToSearchSQL(node FilterNode) (string, []SqlParam) {
	c := &compiler{}
	return c.compileView(node), c.params
}

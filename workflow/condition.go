package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ConditionFunc evaluates whether a conditional transition should be taken
// given the current step's JSON output.
type ConditionFunc func(ctx context.Context, input json.RawMessage) (bool, error)

// TypedCondition adapts a strongly-typed Go predicate into a ConditionFunc.
func TypedCondition[In any](fn func(ctx context.Context, in In) (bool, error)) ConditionFunc {
	return func(ctx context.Context, raw json.RawMessage) (bool, error) {
		var in In
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &in); err != nil {
				return false, fmt.Errorf("unmarshal condition input: %w", err)
			}
		}
		return fn(ctx, in)
	}
}

// EvaluateCondition evaluates a transition condition against JSON data.
// If a ConditionFunc with the exact name is registered in reg, it is invoked.
// Otherwise, expr is evaluated as a JSON field expression (e.g. "amount > 100",
// "status == 'approved'", "customer.vip == true", "active", "!blocked").
func EvaluateCondition(ctx context.Context, reg *TaskRegistry, expr string, input json.RawMessage) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true, nil
	}
	if reg != nil {
		if fn, ok := reg.GetCondition(expr); ok {
			return fn(ctx, cloneRawJSON(input))
		}
	}
	return evalExpression(expr, input)
}

var operators = []string{"==", "!=", ">=", "<=", ">", "<"}

func evalExpression(expr string, input json.RawMessage) (bool, error) {
	var data any
	if len(input) > 0 {
		if err := json.Unmarshal(input, &data); err != nil {
			return false, fmt.Errorf("condition %q: invalid json input: %w", expr, err)
		}
	}

	// Check for binary comparison operator.
	for _, op := range operators {
		if idx := strings.Index(expr, op); idx != -1 {
			leftPath := strings.TrimSpace(expr[:idx])
			rightRaw := strings.TrimSpace(expr[idx+len(op):])
			if leftPath == "" || rightRaw == "" {
				return false, fmt.Errorf("invalid condition expression %q", expr)
			}
			leftVal, exists := lookupPath(data, leftPath)
			rightVal, err := parseLiteral(rightRaw)
			if err != nil {
				return false, fmt.Errorf("condition %q: %w", expr, err)
			}
			return compareValues(leftVal, exists, op, rightVal)
		}
	}

	// Bare boolean path: "flag" or "!flag"
	negate := false
	path := expr
	if strings.HasPrefix(path, "!") {
		negate = true
		path = strings.TrimSpace(path[1:])
	}
	val, exists := lookupPath(data, path)
	if !exists {
		return negate, nil
	}
	b, ok := val.(bool)
	if !ok {
		return false, fmt.Errorf("condition %q: field %q is not a boolean", expr, path)
	}
	if negate {
		return !b, nil
	}
	return b, nil
}

func lookupPath(data any, path string) (any, bool) {
	cur := data
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[part]
		if !exists {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func parseLiteral(raw string) (any, error) {
	if raw == "null" {
		return nil, nil
	}
	if raw == "true" {
		return true, nil
	}
	if raw == "false" {
		return false, nil
	}
	if (strings.HasPrefix(raw, "'") && strings.HasSuffix(raw, "'") && len(raw) >= 2) ||
		(strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") && len(raw) >= 2) {
		return raw[1 : len(raw)-1], nil
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return f, nil
	}
	return nil, fmt.Errorf("unsupported literal %q", raw)
}

func compareValues(left any, exists bool, op string, right any) (bool, error) {
	if !exists {
		if op == "==" {
			return right == nil, nil
		}
		if op == "!=" {
			return right != nil, nil
		}
		return false, nil
	}
	if left == nil || right == nil {
		switch op {
		case "==":
			return left == right, nil
		case "!=":
			return left != right, nil
		default:
			return false, nil
		}
	}

	// Numeric comparison (encoding/json decodes all JSON numbers to float64)
	if lf, lok := left.(float64); lok {
		rf, rok := right.(float64)
		if !rok {
			return false, fmt.Errorf("cannot compare number with %T", right)
		}
		switch op {
		case "==":
			return lf == rf, nil
		case "!=":
			return lf != rf, nil
		case ">":
			return lf > rf, nil
		case ">=":
			return lf >= rf, nil
		case "<":
			return lf < rf, nil
		case "<=":
			return lf <= rf, nil
		}
	}

	// String comparison
	if ls, lok := left.(string); lok {
		rs, rok := right.(string)
		if !rok {
			return false, fmt.Errorf("cannot compare string with %T", right)
		}
		switch op {
		case "==":
			return ls == rs, nil
		case "!=":
			return ls != rs, nil
		case ">":
			return ls > rs, nil
		case ">=":
			return ls >= rs, nil
		case "<":
			return ls < rs, nil
		case "<=":
			return ls <= rs, nil
		}
	}

	// Boolean comparison
	if lb, lok := left.(bool); lok {
		rb, rok := right.(bool)
		if !rok {
			return false, fmt.Errorf("cannot compare bool with %T", right)
		}
		switch op {
		case "==":
			return lb == rb, nil
		case "!=":
			return lb != rb, nil
		default:
			return false, fmt.Errorf("operator %q is not supported for booleans", op)
		}
	}

	return false, fmt.Errorf("unsupported comparison between %T and %T", left, right)
}

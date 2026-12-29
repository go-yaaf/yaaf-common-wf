package workflow

import (
	"bytes"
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
		if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, nullJSON) {
			if err := json.Unmarshal(trimmed, &in); err != nil {
				return false, fmt.Errorf("unmarshal condition input: %w", err)
			}
		}
		return fn(ctx, in)
	}
}

// EvaluateCondition evaluates a transition condition against JSON data, shared context (ctx.XXX),
// and workflow/step configuration (config.XXX).
// If a ConditionFunc with the exact name is registered in reg, it is invoked.
// Otherwise, expr is evaluated as a field expression (e.g. "amount > 100",
// "ctx.tier == 'vip'", "amount >= config.threshold", "active", "!blocked").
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
	return evalExpression(ctx, expr, input)
}

var operators = []string{"==", "!=", ">=", "<=", ">", "<"}

func evalExpression(ctx context.Context, expr string, input json.RawMessage) (bool, error) {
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
			leftVal, exists := resolveOperandValue(ctx, data, leftPath)
			var (
				rightVal any
				err      error
			)
			if hasVarPrefix(rightRaw) {
				rightVal, _ = resolveOperandValue(ctx, data, rightRaw)
			} else {
				rightVal, err = parseLiteral(rightRaw)
				if err != nil {
					return false, fmt.Errorf("condition %q: %w", expr, err)
				}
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
	val, exists := resolveOperandValue(ctx, data, path)
	if !exists {
		return negate, nil
	}
	var b bool
	switch v := val.(type) {
	case bool:
		b = v
	case string:
		if strings.EqualFold(strings.TrimSpace(v), "true") {
			b = true
		} else if strings.EqualFold(strings.TrimSpace(v), "false") {
			b = false
		} else {
			return false, fmt.Errorf("condition %q: field %q is not a boolean", expr, path)
		}
	default:
		return false, fmt.Errorf("condition %q: field %q is not a boolean", expr, path)
	}
	if negate {
		return !b, nil
	}
	return b, nil
}

func hasVarPrefix(expr string) bool {
	return strings.HasPrefix(expr, "ctx.") ||
		strings.HasPrefix(expr, "config.") ||
		strings.HasPrefix(expr, "cfg.") ||
		strings.HasPrefix(expr, "step.") ||
		strings.HasPrefix(expr, "input.") ||
		strings.HasPrefix(expr, "$.")
}

func resolveOperandValue(ctx context.Context, data any, rawPath string) (any, bool) {
	switch {
	case strings.HasPrefix(rawPath, "ctx."):
		key := rawPath[4:]
		if !strings.ContainsRune(key, '.') {
			return GlobalContextFrom(ctx).Get(key)
		}
		return lookupMapOrPath(map[string]any(GlobalContextFrom(ctx).Snapshot()), key)
	case strings.HasPrefix(rawPath, "config."):
		key := rawPath[7:]
		if !strings.ContainsRune(key, '.') {
			return GetConfig(ctx, key)
		}
		return lookupMapOrPath(map[string]any(ConfigFromContext(ctx)), key)
	case strings.HasPrefix(rawPath, "cfg."):
		key := rawPath[4:]
		if !strings.ContainsRune(key, '.') {
			return GetConfig(ctx, key)
		}
		return lookupMapOrPath(map[string]any(ConfigFromContext(ctx)), key)
	case strings.HasPrefix(rawPath, "step."):
		return lookupPath(data, rawPath[5:])
	case strings.HasPrefix(rawPath, "input."):
		return lookupPath(data, rawPath[6:])
	case strings.HasPrefix(rawPath, "$."):
		return lookupPath(data, rawPath[2:])
	default:
		return lookupPath(data, rawPath)
	}
}

func lookupPath(data any, path string) (any, bool) {
	cur := data
	for {
		part, rest, hasDot := strings.Cut(path, ".")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[part]
		if !exists {
			return nil, false
		}
		cur = v
		if !hasDot {
			return cur, true
		}
		path = rest
	}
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

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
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

	// Numeric comparison (normalizes float64, int, int64, and numeric string when compared with a number)
	lf, lNum := toFloat64(left)
	rf, rNum := toFloat64(right)
	if lNum && !rNum {
		if rs, ok := right.(string); ok {
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(rs), 64); err == nil {
				rf, rNum = parsed, true
			}
		}
	} else if !lNum && rNum {
		if ls, ok := left.(string); ok {
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(ls), 64); err == nil {
				lf, lNum = parsed, true
			}
		}
	}
	if lNum || rNum {
		if !lNum || !rNum {
			return false, fmt.Errorf("cannot compare %T with %T", left, right)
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

	// Boolean comparison (supports comparing bool with boolean strings from config.XXX)
	lb, lBool := left.(bool)
	rb, rBool := right.(bool)
	if lBool && !rBool {
		if rs, ok := right.(string); ok {
			if parsed, err := strconv.ParseBool(strings.TrimSpace(rs)); err == nil {
				rb, rBool = parsed, true
			}
		}
	} else if !lBool && rBool {
		if ls, ok := left.(string); ok {
			if parsed, err := strconv.ParseBool(strings.TrimSpace(ls)); err == nil {
				lb, lBool = parsed, true
			}
		}
	}
	if lBool || rBool {
		if !lBool || !rBool {
			return false, fmt.Errorf("cannot compare %T with %T", left, right)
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

	return false, fmt.Errorf("unsupported comparison between %T and %T", left, right)
}

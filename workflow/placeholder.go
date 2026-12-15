package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

type stepDefContextKey struct{}

func withStepDefinition(ctx context.Context, step model.StepDefinition) context.Context {
	return context.WithValue(ctx, stepDefContextKey{}, step)
}

// StepFromContext returns the model.StepDefinition currently executing on ctx.
func StepFromContext(ctx context.Context) (model.StepDefinition, bool) {
	step, ok := ctx.Value(stepDefContextKey{}).(model.StepDefinition)
	return step, ok
}

var (
	placeholderRegex           = regexp.MustCompile(`\{\{\s*([^{}\s]+)\s*\}\}`)
	standalonePlaceholderRegex = regexp.MustCompile(`^\{\{\s*([^{}\s]+)\s*\}\}$`)
)

// ResolvePlaceholders replaces {{...}} placeholders in text at runtime using variables from:
//   - Step context (step JSON input):  {{step.path}}, {{input.path}}, {{$.path}}
//   - Shared runtime workflow Context: {{ctx.path}}
//   - Read-only Config parameters:     {{config.path}} (alias: {{cfg.path}})
//   - Bare key {{path}}:               searches step input -> shared Context -> static Config
//
// Unresolved placeholders are left unchanged so missing variables remain visible.
// Resolved nil values render as "null".
func ResolvePlaceholders(ctx context.Context, input json.RawMessage, text string) string {
	if !strings.Contains(text, "{{") {
		return text
	}

	var (
		parsedInput any
		inputReady  bool
	)
	getInput := func() any {
		if !inputReady {
			inputReady = true
			if len(input) > 0 && strings.TrimSpace(string(input)) != "null" {
				_ = json.Unmarshal(input, &parsedInput)
			}
		}
		return parsedInput
	}

	globalCtx := map[string]any(GlobalContextFrom(ctx).Snapshot())
	staticCfg := map[string]any(ConfigFromContext(ctx))

	return placeholderRegex.ReplaceAllStringFunc(text, func(match string) string {
		sub := placeholderRegex.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		val, found := lookupPlaceholder(sub[1], getInput, globalCtx, staticCfg)
		if !found {
			return match
		}
		if val == nil {
			return "null"
		}
		return formatPlaceholderValue(val)
	})
}

// ResolveValuePlaceholders recursively resolves {{...}} placeholders within structured values
// (strings, maps, slices). When a string value consists solely of a single {{expr}} placeholder
// and resolves, its native typed Go value (number, bool, slice, map, string, nil) is returned
// directly without stringification.
func ResolveValuePlaceholders(ctx context.Context, input json.RawMessage, val any) any {
	var (
		parsedInput any
		inputReady  bool
	)
	getInput := func() any {
		if !inputReady {
			inputReady = true
			if len(input) > 0 && strings.TrimSpace(string(input)) != "null" {
				_ = json.Unmarshal(input, &parsedInput)
			}
		}
		return parsedInput
	}

	globalCtx := map[string]any(GlobalContextFrom(ctx).Snapshot())
	staticCfg := map[string]any(ConfigFromContext(ctx))

	var resolve func(cur any) any
	resolve = func(cur any) any {
		switch v := cur.(type) {
		case string:
			trimmed := strings.TrimSpace(v)
			if sub := standalonePlaceholderRegex.FindStringSubmatch(trimmed); len(sub) >= 2 {
				if resolved, found := lookupPlaceholder(sub[1], getInput, globalCtx, staticCfg); found {
					return resolved
				}
				return v
			}
			if strings.Contains(v, "{{") {
				return ResolvePlaceholders(ctx, input, v)
			}
			return v
		case entity.Json:
			out := make(map[string]any, len(v))
			for k, item := range v {
				out[k] = resolve(item)
			}
			return out
		case map[string]any:
			out := make(map[string]any, len(v))
			for k, item := range v {
				out[k] = resolve(item)
			}
			return out
		case []any:
			out := make([]any, len(v))
			for i, item := range v {
				out[i] = resolve(item)
			}
			return out
		default:
			return cur
		}
	}

	return resolve(val)
}

func lookupPlaceholder(expr string, getInput func() any, globalCtx, staticCfg map[string]any) (any, bool) {
	switch {
	case strings.HasPrefix(expr, "ctx."):
		return lookupMapOrPath(globalCtx, expr[4:])
	case strings.HasPrefix(expr, "config."):
		return lookupMapOrPath(staticCfg, expr[7:])
	case strings.HasPrefix(expr, "cfg."):
		return lookupMapOrPath(staticCfg, expr[4:])
	case strings.HasPrefix(expr, "step."):
		return lookupPath(getInput(), expr[5:])
	case strings.HasPrefix(expr, "input."):
		return lookupPath(getInput(), expr[6:])
	case strings.HasPrefix(expr, "$."):
		return lookupPath(getInput(), expr[2:])
	default:
		if v, ok := lookupPath(getInput(), expr); ok {
			return v, true
		}
		if v, ok := lookupMapOrPath(globalCtx, expr); ok {
			return v, true
		}
		if v, ok := lookupMapOrPath(staticCfg, expr); ok {
			return v, true
		}
		return nil, false
	}
}

func lookupMapOrPath(m map[string]any, key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	if v, ok := m[key]; ok {
		return v, true
	}
	return lookupPath(m, key)
}

func formatPlaceholderValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case bool:
		return strconv.FormatBool(val)
	default:
		if encoded, err := json.Marshal(val); err == nil {
			return string(encoded)
		}
		return fmt.Sprint(val)
	}
}

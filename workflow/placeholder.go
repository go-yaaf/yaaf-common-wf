package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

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

var placeholderRegex = regexp.MustCompile(`\{\{\s*([^{}\s]+)\s*\}\}`)

// ResolvePlaceholders replaces {{...}} placeholders in text at runtime using variables from:
//   - Step context (step JSON input):  {{step.path}}, {{input.path}}, {{$.path}}
//   - Workflow runtime GlobalContext:  {{ctx.path}}
//   - Static step/workflow Config:     {{cfg.path}}
//   - Bare key {{path}}:               searches step input -> workflow GlobalContext -> static Config
//
// Unresolved placeholders are left unchanged so missing variables remain visible.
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
		expr := sub[1]

		var (
			val   any
			found bool
		)
		switch {
		case strings.HasPrefix(expr, "ctx."):
			val, found = lookupPath(globalCtx, expr[4:])
		case strings.HasPrefix(expr, "cfg."):
			val, found = lookupPath(staticCfg, expr[4:])
		case strings.HasPrefix(expr, "step."):
			val, found = lookupPath(getInput(), expr[5:])
		case strings.HasPrefix(expr, "input."):
			val, found = lookupPath(getInput(), expr[6:])
		case strings.HasPrefix(expr, "$."):
			val, found = lookupPath(getInput(), expr[2:])
		default:
			if v, ok := lookupPath(getInput(), expr); ok {
				val, found = v, true
			} else if v, ok := lookupPath(globalCtx, expr); ok {
				val, found = v, true
			} else if v, ok := lookupPath(staticCfg, expr); ok {
				val, found = v, true
			}
		}

		if !found || val == nil {
			return match
		}
		return formatPlaceholderValue(val)
	})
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

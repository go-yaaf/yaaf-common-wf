package jsonmap

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for the JSON Mapper task.
const TaskName = "json.map"

// Configuration keys for the JSON Mapper task.
const (
	ConfigMapping         = "mapping"         // Output schema map (required). Supports "$.path", "ctx.key", "config.key", nested maps, and literals.
	ConfigIncludeUnmapped = "includeUnmapped" // If true, start from top-level input fields and overlay mapped fields (default: false).
)

var nullJSON = []byte("null")

// Task transforms and reshapes step JSON input according to the configured mapping rules.
var Task workflow.TaskFunc = func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
	rawMapping, exists := workflow.GetConfig(ctx, ConfigMapping)
	if !exists || rawMapping == nil {
		return nil, fmt.Errorf("jsonmap task: missing required config %q", ConfigMapping)
	}

	mapping, err := toMap(rawMapping)
	if err != nil {
		return nil, fmt.Errorf("jsonmap task: invalid %q config: %w", ConfigMapping, err)
	}

	var parsedInput any
	if trimmed := bytes.TrimSpace(input); len(trimmed) > 0 && !bytes.Equal(trimmed, nullJSON) {
		if err := json.Unmarshal(trimmed, &parsedInput); err != nil {
			return nil, fmt.Errorf("jsonmap task: unmarshal input: %w", err)
		}
	}

	out := make(map[string]any, len(mapping))
	if includeUnmapped, _ := workflow.GetConfigBool(ctx, ConfigIncludeUnmapped); includeUnmapped {
		if inMap, ok := parsedInput.(map[string]any); ok {
			for k, v := range inMap {
				out[k] = v
			}
		}
	}

	globalCtx := workflow.GlobalContextFrom(ctx).Snapshot()
	cfg := workflow.ConfigFromContext(ctx)

	for k, expr := range mapping {
		out[k] = resolveValue(ctx, input, expr, parsedInput, globalCtx, cfg)
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("jsonmap task: marshal output: %w", err)
	}
	return encoded, nil
}

func resolveValue(ctx context.Context, rawInput json.RawMessage, expr any, input any, globalCtx entity.Json, cfg entity.Json) any {
	switch v := expr.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		switch {
		case trimmed == "$":
			return input
		case strings.HasPrefix(trimmed, "$."):
			val, _ := lookupPath(input, trimmed[2:])
			return val
		case strings.HasPrefix(trimmed, "step."):
			val, _ := lookupPath(input, trimmed[5:])
			return val
		case strings.HasPrefix(trimmed, "input."):
			val, _ := lookupPath(input, trimmed[6:])
			return val
		case strings.HasPrefix(trimmed, "ctx."):
			val, _ := lookupMapOrDotPath(map[string]any(globalCtx), trimmed[4:])
			return val
		case strings.HasPrefix(trimmed, "$ctx."):
			val, _ := lookupMapOrDotPath(map[string]any(globalCtx), trimmed[5:])
			return val
		case strings.HasPrefix(trimmed, "config."):
			val, _ := lookupMapOrDotPath(map[string]any(cfg), trimmed[7:])
			return val
		case strings.HasPrefix(trimmed, "$config."):
			val, _ := lookupMapOrDotPath(map[string]any(cfg), trimmed[8:])
			return val
		case strings.HasPrefix(trimmed, "$cfg."):
			val, _ := lookupMapOrDotPath(map[string]any(cfg), trimmed[5:])
			return val
		case strings.Contains(v, "{{"):
			return workflow.ResolveValuePlaceholders(ctx, rawInput, v)
		default:
			return v
		}
	case entity.Json:
		nested := make(map[string]any, len(v))
		for nk, nv := range v {
			nested[nk] = resolveValue(ctx, rawInput, nv, input, globalCtx, cfg)
		}
		return nested
	case map[string]any:
		nested := make(map[string]any, len(v))
		for nk, nv := range v {
			nested[nk] = resolveValue(ctx, rawInput, nv, input, globalCtx, cfg)
		}
		return nested
	case []any:
		arr := make([]any, len(v))
		for i, item := range v {
			arr[i] = resolveValue(ctx, rawInput, item, input, globalCtx, cfg)
		}
		return arr
	default:
		return expr
	}
}

func toMap(raw any) (map[string]any, error) {
	switch m := raw.(type) {
	case map[string]any:
		return m, nil
	case entity.Json:
		return map[string]any(m), nil
	default:
		return nil, fmt.Errorf("expected map[string]any or entity.Json, got %T", raw)
	}
}

func lookupMapOrDotPath(m map[string]any, key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	if v, ok := m[key]; ok {
		return v, true
	}
	return lookupPath(m, key)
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

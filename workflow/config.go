package workflow

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"
)

type configContextKey struct{}

type stepConfigData struct {
	workflow map[string]string
	step     entity.Json
}

func withStepConfig(ctx context.Context, wfConfig map[string]string, stepConfig entity.Json) context.Context {
	return context.WithValue(ctx, configContextKey{}, stepConfigData{
		workflow: wfConfig,
		step:     stepConfig,
	})
}

func tuplesToConfigMap(tuples []entity.Tuple[string, string]) map[string]string {
	if len(tuples) == 0 {
		return nil
	}
	out := make(map[string]string, len(tuples))
	for _, t := range tuples {
		k := strings.TrimSpace(t.Key)
		if k != "" {
			out[k] = t.Value
		}
	}
	return out
}

func cloneConfigTuples(src []entity.Tuple[string, string]) []entity.Tuple[string, string] {
	if len(src) == 0 {
		return nil
	}
	cp := make([]entity.Tuple[string, string], len(src))
	copy(cp, src)
	return cp
}

// ConfigFromContext returns a merged copy of workflow-level global configuration parameters (config.XXX)
// and step-level configuration variables. When the same key exists in both, the step-level variable takes precedence.
func ConfigFromContext(ctx context.Context) entity.Json {
	out := make(entity.Json)
	data, ok := ctx.Value(configContextKey{}).(stepConfigData)
	if !ok {
		return out
	}
	for k, v := range data.workflow {
		out[k] = v
	}
	for k, v := range data.step {
		out[k] = v
	}
	return out
}

// WorkflowConfigFromContext returns a copy of only the read-only workflow-level global configuration parameters.
func WorkflowConfigFromContext(ctx context.Context) map[string]string {
	data, ok := ctx.Value(configContextKey{}).(stepConfigData)
	if !ok || len(data.workflow) == 0 {
		return make(map[string]string)
	}
	out := make(map[string]string, len(data.workflow))
	for k, v := range data.workflow {
		out[k] = v
	}
	return out
}

// GetWorkflowConfig looks up a read-only workflow-level global configuration parameter by key (config.XXX).
func GetWorkflowConfig(ctx context.Context, key string) (string, bool) {
	data, ok := ctx.Value(configContextKey{}).(stepConfigData)
	if !ok || data.workflow == nil {
		return "", false
	}
	v, exists := data.workflow[key]
	return v, exists
}

// StepConfigFromContext returns a copy of only the current step's configuration variables.
func StepConfigFromContext(ctx context.Context) entity.Json {
	out := make(entity.Json)
	data, ok := ctx.Value(configContextKey{}).(stepConfigData)
	if !ok {
		return out
	}
	for k, v := range data.step {
		out[k] = v
	}
	return out
}

// GetConfig looks up a configuration variable by key, checking step-level config first
// and falling back to workflow-level global config (config.XXX).
func GetConfig(ctx context.Context, key string) (any, bool) {
	data, ok := ctx.Value(configContextKey{}).(stepConfigData)
	if !ok {
		return nil, false
	}
	if data.step != nil {
		if v, exists := data.step[key]; exists {
			return v, true
		}
	}
	if data.workflow != nil {
		if v, exists := data.workflow[key]; exists {
			return v, true
		}
	}
	return nil, false
}

// GetConfigString returns a string configuration variable (step-level overrides workflow-level).
func GetConfigString(ctx context.Context, key string) (string, bool) {
	v, ok := GetConfig(ctx, key)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// GetConfigInt returns an int configuration variable (handles int, int64, JSON-decoded float64, and numeric strings).
func GetConfigInt(ctx context.Context, key string) (int, bool) {
	v, ok := GetConfig(ctx, key)
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(n))
		return parsed, err == nil
	default:
		return 0, false
	}
}

// GetConfigFloat returns a float64 configuration variable (handles float64, int, int64, and numeric strings).
func GetConfigFloat(ctx context.Context, key string) (float64, bool) {
	v, ok := GetConfig(ctx, key)
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

// GetConfigBool returns a bool configuration variable (handles bool and boolean strings).
func GetConfigBool(ctx context.Context, key string) (bool, bool) {
	v, ok := GetConfig(ctx, key)
	if !ok {
		return false, false
	}
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(b))
		return parsed, err == nil
	default:
		return false, false
	}
}

func cloneJsonMap(src entity.Json) entity.Json {
	return deepCloneJsonMap(src)
}

func deepCloneJsonMap(src entity.Json) entity.Json {
	if len(src) == 0 {
		return nil
	}
	cp := make(entity.Json, len(src))
	for k, v := range src {
		cp[k] = deepCloneValue(v)
	}
	return cp
}

func deepCloneValue(v any) any {
	switch val := v.(type) {
	case entity.Json:
		cp := make(entity.Json, len(val))
		for k, item := range val {
			cp[k] = deepCloneValue(item)
		}
		return cp
	case map[string]any:
		cp := make(map[string]any, len(val))
		for k, item := range val {
			cp[k] = deepCloneValue(item)
		}
		return cp
	case []any:
		cp := make([]any, len(val))
		for i, item := range val {
			cp[i] = deepCloneValue(item)
		}
		return cp
	case []string:
		return append([]string(nil), val...)
	default:
		return v
	}
}

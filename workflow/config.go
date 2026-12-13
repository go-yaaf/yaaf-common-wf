package workflow

import (
	"context"

	"github.com/go-yaaf/yaaf-common/entity"
)

type configContextKey struct{}

type stepConfigData struct {
	workflow entity.Json
	step     entity.Json
}

func withStepConfig(ctx context.Context, wfConfig, stepConfig entity.Json) context.Context {
	return context.WithValue(ctx, configContextKey{}, stepConfigData{
		workflow: wfConfig,
		step:     stepConfig,
	})
}

// ConfigFromContext returns a merged copy of workflow-level and step-level configuration variables.
// When the same key exists in both, the step-level variable takes precedence.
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

// WorkflowConfigFromContext returns a copy of only the workflow-level global configuration variables.
func WorkflowConfigFromContext(ctx context.Context) entity.Json {
	out := make(entity.Json)
	data, ok := ctx.Value(configContextKey{}).(stepConfigData)
	if !ok {
		return out
	}
	for k, v := range data.workflow {
		out[k] = v
	}
	return out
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
// and falling back to workflow-level global config.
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

// GetConfigInt returns an int configuration variable (handles both int and JSON-decoded float64).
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
	default:
		return 0, false
	}
}

// GetConfigFloat returns a float64 configuration variable (handles float64, int, and int64).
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
	default:
		return 0, false
	}
}

// GetConfigBool returns a bool configuration variable (step-level overrides workflow-level).
func GetConfigBool(ctx context.Context, key string) (bool, bool) {
	v, ok := GetConfig(ctx, key)
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func cloneJsonMap(src entity.Json) entity.Json {
	if len(src) == 0 {
		return nil
	}
	cp := make(entity.Json, len(src))
	for k, v := range src {
		cp[k] = v
	}
	return cp
}

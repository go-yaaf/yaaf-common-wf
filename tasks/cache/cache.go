package cachetask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for cache operations.
const TaskName = "cache.op"

// Legacy generic config keys (used only when StepDefinition.CacheConfig is nil).
const (
	ConfigOperation  = "operation"
	ConfigKey        = "key"
	ConfigField      = "field"
	ConfigValue      = "value"
	ConfigTTLSec     = "ttlSec"
	ConfigFailOnMiss = "failOnMiss"
)

var (
	defaultCacheOnce sync.Once
	defaultCache     database.IDataCache
	defaultCacheErr  error
)

func getDefaultCache() (database.IDataCache, error) {
	defaultCacheOnce.Do(func() {
		defaultCache, defaultCacheErr = database.NewInMemoryDataCache()
	})
	return defaultCache, defaultCacheErr
}

// Response is the JSON output produced by cache.op.
type Response struct {
	Operation string `json:"operation"`
	Key       string `json:"key"`
	Field     string `json:"field,omitempty"`
	Found     bool   `json:"found,omitempty"`
	Exists    bool   `json:"exists,omitempty"`
	Stored    bool   `json:"stored,omitempty"`
	Deleted   bool   `json:"deleted,omitempty"`
	Value     any    `json:"value,omitempty"`
}

// Task executes cache operations against a shared in-memory IDataCache.
var Task workflow.TaskFunc = New(nil)

// New creates a Cache TaskFunc backed by the provided database.IDataCache.
// If cache is nil, a shared in-memory IDataCache is used.
func New(cache database.IDataCache) workflow.TaskFunc {
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		targetCache := cache
		if targetCache == nil {
			var err error
			targetCache, err = getDefaultCache()
			if err != nil {
				return nil, fmt.Errorf("cache task: init default cache: %w", err)
			}
		}

		cfg := resolveCacheConfig(ctx)
		op := strings.ToUpper(strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Operation)))
		if op == "" {
			op = "GET"
		}
		key := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Key))
		if key == "" {
			return nil, fmt.Errorf("cache task: missing required cache key")
		}
		field := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Field))

		var ttlArgs []time.Duration
		if cfg.TTLSec > 0 {
			ttlArgs = []time.Duration{time.Duration(cfg.TTLSec) * time.Second}
		}

		resp := Response{
			Operation: op,
			Key:       key,
			Field:     field,
		}

		switch op {
		case "GET":
			exists, err := targetCache.Exists(key)
			if err != nil {
				return nil, fmt.Errorf("cache task: exists %q: %w", key, err)
			}
			if !exists {
				if cfg.FailOnMiss {
					return nil, fmt.Errorf("cache task: key %q not found", key)
				}
				resp.Found = false
				break
			}
			raw, err := targetCache.GetRaw(key)
			if err != nil {
				if cfg.FailOnMiss {
					return nil, fmt.Errorf("cache task: get %q: %w", key, err)
				}
				resp.Found = false
				break
			}
			resp.Found = true
			resp.Value = decodeRawCacheValue(raw)

		case "SET":
			rawVal := resolveCacheWriteBytes(ctx, input, cfg.Value)
			if err := targetCache.SetRaw(key, rawVal, ttlArgs...); err != nil {
				return nil, fmt.Errorf("cache task: set %q: %w", key, err)
			}
			resp.Stored = true
			resp.Value = decodeRawCacheValue(rawVal)

		case "SETNX":
			rawVal := resolveCacheWriteBytes(ctx, input, cfg.Value)
			stored, err := targetCache.SetRawNX(key, rawVal, ttlArgs...)
			if err != nil {
				return nil, fmt.Errorf("cache task: setnx %q: %w", key, err)
			}
			resp.Stored = stored
			if stored {
				resp.Value = decodeRawCacheValue(rawVal)
			}

		case "DELETE", "DEL":
			if err := targetCache.Del(key); err != nil {
				return nil, fmt.Errorf("cache task: delete %q: %w", key, err)
			}
			resp.Operation = "DELETE"
			resp.Deleted = true

		case "EXISTS":
			exists, err := targetCache.Exists(key)
			if err != nil {
				return nil, fmt.Errorf("cache task: exists %q: %w", key, err)
			}
			resp.Exists = exists

		case "HGET":
			if field == "" {
				return nil, fmt.Errorf("cache task: HGET requires hash field")
			}
			exists, err := targetCache.HExists(key, field)
			if err != nil {
				return nil, fmt.Errorf("cache task: hexists %q/%q: %w", key, field, err)
			}
			if !exists {
				if cfg.FailOnMiss {
					return nil, fmt.Errorf("cache task: hash field %q/%q not found", key, field)
				}
				resp.Found = false
				break
			}
			raw, err := targetCache.HGetRaw(key, field)
			if err != nil {
				if cfg.FailOnMiss {
					return nil, fmt.Errorf("cache task: hget %q/%q: %w", key, field, err)
				}
				resp.Found = false
				break
			}
			resp.Found = true
			resp.Value = decodeRawCacheValue(raw)

		case "HSET":
			if field == "" {
				return nil, fmt.Errorf("cache task: HSET requires hash field")
			}
			rawVal := resolveCacheWriteBytes(ctx, input, cfg.Value)
			if err := targetCache.HSetRaw(key, field, rawVal); err != nil {
				return nil, fmt.Errorf("cache task: hset %q/%q: %w", key, field, err)
			}
			resp.Stored = true
			resp.Value = decodeRawCacheValue(rawVal)

		case "HDEL":
			if field == "" {
				return nil, fmt.Errorf("cache task: HDEL requires hash field")
			}
			if err := targetCache.HDel(key, field); err != nil {
				return nil, fmt.Errorf("cache task: hdel %q/%q: %w", key, field, err)
			}
			resp.Deleted = true

		default:
			return nil, fmt.Errorf("cache task: unsupported operation %q", op)
		}

		encoded, err := json.Marshal(resp)
		if err != nil {
			return nil, fmt.Errorf("cache task: marshal response: %w", err)
		}
		return encoded, nil
	}
}

func resolveCacheWriteBytes(ctx context.Context, input json.RawMessage, rawTemplate string) []byte {
	resolved := workflow.ResolvePlaceholders(ctx, input, rawTemplate)
	if strings.TrimSpace(resolved) != "" {
		return []byte(resolved)
	}
	trimmedIn := bytes.TrimSpace(input)
	if len(trimmedIn) > 0 && string(trimmedIn) != "null" {
		return trimmedIn
	}
	return []byte("{}")
}

func decodeRawCacheValue(raw []byte) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if json.Valid(trimmed) {
		var parsed any
		if err := json.Unmarshal(trimmed, &parsed); err == nil {
			return parsed
		}
	}
	return string(raw)
}

func resolveCacheConfig(ctx context.Context) model.CacheTaskConfig {
	if step, ok := workflow.StepFromContext(ctx); ok && step.CacheConfig != nil {
		return *step.CacheConfig
	}
	var cfg model.CacheTaskConfig
	if v, ok := workflow.GetConfigString(ctx, ConfigOperation); ok {
		cfg.Operation = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigKey); ok {
		cfg.Key = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigField); ok {
		cfg.Field = v
	}
	if v, ok := workflow.GetConfig(ctx, ConfigValue); ok && v != nil {
		switch s := v.(type) {
		case string:
			cfg.Value = s
		default:
			if enc, err := json.Marshal(s); err == nil {
				cfg.Value = string(enc)
			}
		}
	}
	if v, ok := workflow.GetConfigInt(ctx, ConfigTTLSec); ok {
		cfg.TTLSec = v
	}
	if v, ok := workflow.GetConfigBool(ctx, ConfigFailOnMiss); ok {
		cfg.FailOnMiss = v
	}
	return cfg
}

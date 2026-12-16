package workflow

import (
	"context"
	"sync"

	"github.com/go-yaaf/yaaf-common/entity"
)

type globalCtxKey struct{}

// GlobalContext is a thread-safe runtime key/value store shared across all steps
// (including concurrent parallel branches) of a running workflow instance.
type GlobalContext struct {
	mu   sync.RWMutex
	data entity.Json
}

func newGlobalContext() *GlobalContext {
	return &GlobalContext{
		data: make(entity.Json),
	}
}

func newGlobalContextFrom(initial entity.Json) *GlobalContext {
	data := deepCloneJsonMap(initial)
	if data == nil {
		data = make(entity.Json)
	}
	return &GlobalContext{
		data: data,
	}
}

func withGlobalContext(ctx context.Context, gc *GlobalContext) context.Context {
	return context.WithValue(ctx, globalCtxKey{}, gc)
}

// Set stores or updates a runtime value in the workflow's global context.
func (g *GlobalContext) Set(key string, value any) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.data[key] = value
	g.mu.Unlock()
}

// Get retrieves a runtime value from the workflow's global context.
func (g *GlobalContext) Get(key string) (any, bool) {
	if g == nil {
		return nil, false
	}
	g.mu.RLock()
	v, ok := g.data[key]
	g.mu.RUnlock()
	return v, ok
}

// GetString retrieves a string value from the global context.
func (g *GlobalContext) GetString(key string) (string, bool) {
	v, ok := g.Get(key)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// GetInt retrieves an int value from the global context.
func (g *GlobalContext) GetInt(key string) (int, bool) {
	v, ok := g.Get(key)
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

// GetFloat retrieves a float64 value from the global context.
func (g *GlobalContext) GetFloat(key string) (float64, bool) {
	v, ok := g.Get(key)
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

// GetBool retrieves a bool value from the global context.
func (g *GlobalContext) GetBool(key string) (bool, bool) {
	v, ok := g.Get(key)
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

// Delete removes a key from the global context.
func (g *GlobalContext) Delete(key string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	delete(g.data, key)
	g.mu.Unlock()
}

// Snapshot returns a deep copy of all key/value pairs currently in the global context.
func (g *GlobalContext) Snapshot() entity.Json {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	cp := make(entity.Json, len(g.data))
	for k, v := range g.data {
		cp[k] = deepCloneValue(v)
	}
	return cp
}

func (g *GlobalContext) replaceAll(next entity.Json) {
	if g == nil {
		return
	}
	cloned := deepCloneJsonMap(next)
	if cloned == nil {
		cloned = make(entity.Json)
	}
	g.mu.Lock()
	g.data = cloned
	g.mu.Unlock()
}

// GlobalContextFrom returns the workflow's shared *GlobalContext attached to ctx,
// or nil if ctx is not associated with a running workflow instance.
func GlobalContextFrom(ctx context.Context) *GlobalContext {
	gc, _ := ctx.Value(globalCtxKey{}).(*GlobalContext)
	return gc
}

// SetVar sets a key/value pair in the running workflow's shared global context.
func SetVar(ctx context.Context, key string, value any) {
	GlobalContextFrom(ctx).Set(key, value)
}

// GetVar gets a value from the running workflow's shared global context.
func GetVar(ctx context.Context, key string) (any, bool) {
	return GlobalContextFrom(ctx).Get(key)
}

// GetVarString gets a string value from the running workflow's shared global context.
func GetVarString(ctx context.Context, key string) (string, bool) {
	return GlobalContextFrom(ctx).GetString(key)
}

// GetVarInt gets an int value from the running workflow's shared global context.
func GetVarInt(ctx context.Context, key string) (int, bool) {
	return GlobalContextFrom(ctx).GetInt(key)
}

// GetVarFloat gets a float64 value from the running workflow's shared global context.
func GetVarFloat(ctx context.Context, key string) (float64, bool) {
	return GlobalContextFrom(ctx).GetFloat(key)
}

// GetVarBool gets a bool value from the running workflow's shared global context.
func GetVarBool(ctx context.Context, key string) (bool, bool) {
	return GlobalContextFrom(ctx).GetBool(key)
}

// DeleteVar removes a key from the running workflow's shared global context.
func DeleteVar(ctx context.Context, key string) {
	GlobalContextFrom(ctx).Delete(key)
}

package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// TaskFunc is the execution signature for a workflow task.
// It receives JSON input from the previous step (or workflow input) and returns
// JSON output to pass to the next step.
type TaskFunc func(ctx context.Context, input json.RawMessage) (json.RawMessage, error)

// TypedTask adapts a strongly-typed Go function or method into a TaskFunc,
// handling JSON unmarshaling of input and marshaling of output automatically.
func TypedTask[In, Out any](fn func(ctx context.Context, in In) (Out, error)) TaskFunc {
	return func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		var in In
		if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, nullJSON) {
			if err := json.Unmarshal(trimmed, &in); err != nil {
				return nil, fmt.Errorf("unmarshal task input: %w", err)
			}
		}
		out, err := fn(ctx, in)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("marshal task output: %w", err)
		}
		return encoded, nil
	}
}

// TaskRegistry is a thread-safe registry mapping task names to Go TaskFuncs
// and optional condition names to Go ConditionFuncs.
type TaskRegistry struct {
	mu         sync.RWMutex
	tasks      map[string]TaskFunc
	conditions map[string]ConditionFunc
}

// NewTaskRegistry creates an empty TaskRegistry.
func NewTaskRegistry() *TaskRegistry {
	return &TaskRegistry{
		tasks:      make(map[string]TaskFunc),
		conditions: make(map[string]ConditionFunc),
	}
}

// Register binds a task name to a TaskFunc. Returns ErrDuplicateTask if the name is already registered.
func (r *TaskRegistry) Register(name string, fn TaskFunc) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("task name cannot be empty")
	}
	if fn == nil {
		return fmt.Errorf("task function for %q cannot be nil", name)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.tasks[name]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateTask, name)
	}
	r.tasks[name] = fn
	return nil
}

// MustRegister registers a task and panics if registration fails.
func (r *TaskRegistry) MustRegister(name string, fn TaskFunc) {
	if err := r.Register(name, fn); err != nil {
		panic(err)
	}
}

// Get returns the TaskFunc registered under name.
func (r *TaskRegistry) Get(name string) (TaskFunc, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	fn, ok := r.tasks[name]
	return fn, ok
}

// Has reports whether a task with the given name is registered.
func (r *TaskRegistry) Has(name string) bool {
	_, ok := r.Get(name)
	return ok
}

// List returns a sorted list of all registered task names.
func (r *TaskRegistry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.tasks))
	for name := range r.tasks {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RegisterCondition binds a condition name to a Go ConditionFunc for conditional transitions.
func (r *TaskRegistry) RegisterCondition(name string, fn ConditionFunc) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("condition name cannot be empty")
	}
	if fn == nil {
		return fmt.Errorf("condition function for %q cannot be nil", name)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.conditions[name]; exists {
		return fmt.Errorf("duplicate condition registration: %q", name)
	}
	r.conditions[name] = fn
	return nil
}

// MustRegisterCondition registers a condition and panics if registration fails.
func (r *TaskRegistry) MustRegisterCondition(name string, fn ConditionFunc) {
	if err := r.RegisterCondition(name, fn); err != nil {
		panic(err)
	}
}

// GetCondition returns the ConditionFunc registered under name.
func (r *TaskRegistry) GetCondition(name string) (ConditionFunc, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	fn, ok := r.conditions[name]
	return fn, ok
}

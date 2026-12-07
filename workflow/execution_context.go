package workflow

import (
	"fmt"
	"sync"
)

var _ StepContext = (*executionContext)(nil)

type executionContext struct {
	instanceId     string
	stepName       string
	idempotencyKey string
	retryCount     int
	variables      map[string]any
	mu             sync.RWMutex
}

func (c *executionContext) InstanceId() string {
	return c.instanceId
}

func (c *executionContext) StepName() string {
	return c.stepName
}

func (c *executionContext) IdempotencyKey() string {
	return c.idempotencyKey
}

func (c *executionContext) RetryCount() int {
	return c.retryCount
}

func (c *executionContext) CloneData() map[string]any {
	result := make(map[string]any, len(c.variables))
	for k, v := range c.variables {
		result[k] = v
	}

	return result
}

func (c *executionContext) GetVariable(key string) (any, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	val, ok := c.variables[key]

	return val, ok
}

func (c *executionContext) GetVariableAsString(key string) (string, bool) {
	val, ok := c.GetVariable(key)
	if !ok {
		return "", false
	}

	return fmt.Sprint(val), true
}

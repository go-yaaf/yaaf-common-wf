package cachetask_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	cachetask "github.com/go-yaaf/yaaf-common-wf/tasks/cache"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry, opts ...workflow.EngineOption) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	st, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, st.InitDDL())

	eng, err := workflow.NewEngine(reg, st, opts...)
	require.NoError(t, err)
	return eng
}

func TestCacheOperationsWorkflow(t *testing.T) {
	dc, err := database.NewInMemoryDataCache()
	require.NoError(t, err)
	defer func() { _ = dc.Close() }()

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(cachetask.TaskName, cachetask.Task)

	def, err := workflow.NewBuilder("cache-wf", "Cache Workflow").
		Context("env", "test").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("set", cachetask.TaskName, workflow.WithCacheConfig(model.CacheTaskConfig{
			Operation: "SET",
			Key:       "order:{{step.orderId}}",
			Value:     `{"orderId":"{{step.orderId}}","env":"{{ctx.env}}"}`,
			TTLSec:    60,
		})).
		AddTask("setnx-dup", cachetask.TaskName, workflow.WithCacheConfig(model.CacheTaskConfig{
			Operation: "SETNX",
			Key:       "order:{{ctx.env}}:lock",
			Value:     "locked",
		})).
		AddTask("hset", cachetask.TaskName, workflow.WithCacheConfig(model.CacheTaskConfig{
			Operation: "HSET",
			Key:       "order-hash",
			Field:     "latest",
			Value:     "ok",
		})).
		AddTask("hget", cachetask.TaskName, workflow.WithCacheConfig(model.CacheTaskConfig{
			Operation: "HGET",
			Key:       "order-hash",
			Field:     "latest",
		})).
		AddTask("get", cachetask.TaskName, workflow.WithCacheConfig(model.CacheTaskConfig{
			Operation: "GET",
			Key:       "order:ORD-50",
		})).
		AddFinal("end").
		Chain("start", "set", "setnx-dup", "hset", "hget", "get", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg, workflow.WithTaskDataCache(dc))
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"orderId":"ORD-50"}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"operation":"GET","key":"order:ORD-50","found":true,"value":{"orderId":"ORD-50","env":"test"}}`, string(inst.Output))

	// Test FailOnMiss returns error on missing key
	missDef, err := workflow.NewBuilder("cache-miss", "Cache Miss").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("get-missing", cachetask.TaskName, workflow.WithCacheConfig(model.CacheTaskConfig{
			Operation:  "GET",
			Key:        "missing-key",
			FailOnMiss: true,
		})).
		AddFinal("end").
		Chain("start", "get-missing", "end").
		Build()
	require.NoError(t, err)

	missInst, err := engine.Run(context.Background(), missDef, json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.FAILED, missInst.Status)
}

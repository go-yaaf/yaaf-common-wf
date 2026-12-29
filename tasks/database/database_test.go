package dbtask_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	dbtask "github.com/go-yaaf/yaaf-common-wf/tasks/database"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// stubIDatabase wraps *database.InMemoryDatabase and captures ExecuteSQL / ExecuteQuery calls.
type stubIDatabase struct {
	*database.InMemoryDatabase
	mu        sync.Mutex
	lastSQL   string
	lastQuery string
	lastArgs  []any
	queryRows []entity.Json
	execCount int64
}

func newStubIDatabase(t *testing.T, rows []entity.Json) *stubIDatabase {
	t.Helper()
	mem, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = mem.Close() })
	return &stubIDatabase{
		InMemoryDatabase: mem.(*database.InMemoryDatabase),
		queryRows:        rows,
		execCount:        1,
	}
}

func (s *stubIDatabase) ExecuteSQL(ctx context.Context, sql string, args ...any) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastSQL = sql
	s.lastArgs = append([]any(nil), args...)
	return s.execCount, nil
}

func (s *stubIDatabase) ExecuteQuery(ctx context.Context, _ string, query string, args ...any) ([]entity.Json, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastQuery = query
	s.lastArgs = append([]any(nil), args...)
	out := make([]entity.Json, len(s.queryRows))
	copy(out, s.queryRows)
	return out, nil
}

func TestDatabaseTaskUsesInjectedIDatabase(t *testing.T) {
	mainDB := newStubIDatabase(t, []entity.Json{
		{"id": "ORD-10", "amount": 149.99},
	})
	taskDB := newStubIDatabase(t, []entity.Json{
		{"id": "ORD-99", "amount": 42.5},
	})

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(dbtask.TaskName, dbtask.Task)

	def, err := workflow.NewBuilder("db-wf", "DB Workflow").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("insert", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation: "EXEC",
			Query:     "INSERT INTO orders (id, amount) VALUES ($1, $2)",
			Params:    []string{"{{step.orderId}}", "{{step.amount}}"},
		}), workflow.WithSetContext("targetId", "ORD-10")).
		AddTask("select", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation:   "QUERY",
			Query:       "SELECT id, amount FROM orders WHERE id = $1",
			Params:      []string{"{{ctx.targetId}}"},
			SingleRow:   true,
			FailOnEmpty: true,
		})).
		AddFinal("end").
		Chain("start", "insert", "select", "end").
		Build()
	require.NoError(t, err)

	// 1. Engine with only WithDatabase -> falls back to mainDB.
	engMain, err := workflow.NewEngine(reg, workflow.WithDatabase(mainDB))
	require.NoError(t, err)
	inst, err := engMain.Run(context.Background(), def, json.RawMessage(`{"orderId":"ORD-10","amount":149.99}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"operation":"QUERY","count":1,"row":{"id":"ORD-10","amount":149.99}}`, string(inst.Output))
	assert.Equal(t, "INSERT INTO orders (id, amount) VALUES ($1, $2)", mainDB.lastSQL)
	assert.Equal(t, "SELECT id, amount FROM orders WHERE id = $1", mainDB.lastQuery)
	assert.Equal(t, []any{"ORD-10"}, mainDB.lastArgs)

	// 2. Engine with explicit WithTaskDatabase -> routes strictly to taskDB.
	engTask, err := workflow.NewEngine(reg, workflow.WithDatabase(mainDB), workflow.WithTaskDatabase(taskDB))
	require.NoError(t, err)
	inst2, err := engTask.Run(context.Background(), def, json.RawMessage(`{"orderId":"ORD-99","amount":42.5}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst2.Status)
	assert.JSONEq(t, `{"operation":"QUERY","count":1,"row":{"id":"ORD-99","amount":42.5}}`, string(inst2.Output))

	// 3. FailOnEmpty against empty IDatabase result.
	emptyDB := newStubIDatabase(t, nil)
	engEmpty, err := workflow.NewEngine(reg, workflow.WithDatabase(emptyDB))
	require.NoError(t, err)
	emptyDef, err := workflow.NewBuilder("db-empty", "DB Empty").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("q", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation:   "QUERY",
			Query:       "SELECT id FROM orders WHERE id = $1",
			Params:      []string{"NONE"},
			FailOnEmpty: true,
		})).
		AddFinal("end").
		Chain("start", "q", "end").
		Build()
	require.NoError(t, err)
	_, err = engEmpty.Run(context.Background(), emptyDef, json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "returned 0 rows")

	// 4. Direct dbtask.New(explicitDB) bypasses context lookup and uses explicitDB.
	explicitDB := newStubIDatabase(t, []entity.Json{{"ok": true}})
	explicitReg := workflow.NewTaskRegistry()
	explicitReg.MustRegister(dbtask.TaskName, dbtask.New(explicitDB))
	engExplicit, err := workflow.NewEngine(explicitReg, workflow.WithDatabase(mainDB))
	require.NoError(t, err)
	expDef, err := workflow.NewBuilder("db-explicit", "DB Explicit").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("q", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation: "QUERY",
			Query:     "SELECT true AS ok",
		})).
		AddFinal("end").
		Chain("start", "q", "end").
		Build()
	require.NoError(t, err)
	inst3, err := engExplicit.Run(context.Background(), expDef, json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"operation":"QUERY","count":1,"row":{"ok":true},"rows":[{"ok":true}]}`, string(inst3.Output))
}

package dbtask_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	dbtask "github.com/go-yaaf/yaaf-common-wf/tasks/database"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	st, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, st.InitDDL())

	eng, err := workflow.NewEngine(reg, st, workflow.WithTaskDatabase(db))
	require.NoError(t, err)
	return eng
}

func TestDatabaseSQLiteExecAndParameterizedQuery(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() { _ = sqlDB.Close() }()

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(dbtask.TaskName, dbtask.NewWithSQL(sqlDB))

	def, err := workflow.NewBuilder("db-wf", "DB Workflow").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("ddl", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation: "EXEC",
			Query:     "CREATE TABLE IF NOT EXISTS orders (id TEXT PRIMARY KEY, amount REAL)",
		})).
		AddTask("insert", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation: "EXEC",
			Query:     "INSERT INTO orders (id, amount) VALUES (?, ?)",
			Params:    []string{"{{step.orderId}}", "{{step.amount}}"},
		})).
		AddTask("select", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation:   "QUERY",
			Query:       "SELECT id, amount FROM orders WHERE id = ?",
			Params:      []string{"{{ctx.targetId}}"},
			SingleRow:   true,
			FailOnEmpty: true,
		})).
		AddFinal("end").
		Connect("start", "ddl").
		Connect("ddl", "insert").
		Connect("insert", "select").
		Connect("select", "end").
		Build()
	require.NoError(t, err)

	// Re-feed initial input on insert and set context via Context helper in a simpler run test:
	def.Steps[1].SetContext = entity.Json{"targetId": "ORD-10"}
	def.Steps[2].DbConfig.Params = []string{"ORD-10", "149.99"}

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"orderId":"ORD-10","amount":149.99}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"operation":"QUERY","count":1,"row":{"id":"ORD-10","amount":149.99}}`, string(inst.Output))

	// FailOnEmpty test
	emptyDef, err := workflow.NewBuilder("db-empty", "DB Empty").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("q", dbtask.TaskName, workflow.WithDbConfig(model.DbTaskConfig{
			Operation:   "QUERY",
			Query:       "SELECT id FROM orders WHERE id = ?",
			Params:      []string{"NONE"},
			FailOnEmpty: true,
		})).
		AddFinal("end").
		Chain("start", "q", "end").
		Build()
	require.NoError(t, err)

	emptyInst, err := engine.Run(context.Background(), emptyDef, json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.FAILED, emptyInst.Status)
}

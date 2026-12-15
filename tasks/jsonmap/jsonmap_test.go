package jsonmap_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/tasks/jsonmap"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func TestJSONMapTask(t *testing.T) {
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL())

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(jsonmap.TaskName, jsonmap.Task)
	reg.MustRegister("seed", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
		workflow.SetVar(ctx, "traceId", "tr-42")
		return in, nil
	})

	def, err := workflow.NewBuilder("map-demo", "Map Demo").
		Config("env", "prod").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("seed", "seed").
		AddTask("reshape", jsonmap.TaskName,
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"orderId":    "$.order.id",
				"total":      "$.order.amount",
				"typedTotal": "{{step.order.amount}}",
				"traceId":    "ctx.traceId",
				"meta": entity.Json{
					"env":    "config.env",
					"source": "checkout",
				},
			}),
		).
		AddFinal("end").
		Chain("start", "seed", "reshape", "end").
		Build()
	require.NoError(t, err)

	engine, err := workflow.NewEngine(reg, store)
	require.NoError(t, err)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order":{"id":"ORD-1","amount":99.5}}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{
		"orderId": "ORD-1",
		"total": 99.5,
		"typedTotal": 99.5,
		"traceId": "tr-42",
		"meta": {"env": "prod", "source": "checkout"}
	}`, string(inst.Output))
}

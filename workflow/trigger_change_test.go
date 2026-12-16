package workflow_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/messaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

type testOrderEntity struct {
	entity.BaseEntityEx
	OrderId string  `json:"orderId"`
	Amount  float64 `json:"amount"`
	Tenant  string  `json:"tenant"`
}

func (o *testOrderEntity) TABLE() string { return "orders" }
func (o *testOrderEntity) NAME() string  { return o.OrderId }
func (o *testOrderEntity) KEY() string   { return o.Tenant }

func TestEntityChangeTriggerFiltersEventsShardsAndMetadata(t *testing.T) {
	ctx := context.Background()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	st, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, st.InitDDL())

	bus, err := messaging.NewInMemoryMessageBus()
	require.NoError(t, err)
	defer func() { _ = bus.Close() }()

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("capture", func(taskCtx context.Context, input json.RawMessage) (json.RawMessage, error) {
		var payload map[string]any
		_ = json.Unmarshal(input, &payload)
		action, _ := workflow.GetVarString(taskCtx, "triggerAction")
		entName, _ := workflow.GetVarString(taskCtx, "triggerEntity")
		tblName, _ := workflow.GetVarString(taskCtx, "triggerTable")
		entID, _ := workflow.GetVarString(taskCtx, "triggerEntityId")
		shard, _ := workflow.GetVarString(taskCtx, "triggerShardKey")
		return json.Marshal(map[string]any{
			"orderId": payload["orderId"],
			"amount":  payload["amount"],
			"action":  action,
			"entity":  entName,
			"table":   tblName,
			"id":      entID,
			"shard":   shard,
		})
	})

	// Workflow 1: Unsharded "Order" (table "orders"), create-only with filter amount >= 100
	defCreate, err := workflow.NewBuilder("wf-order-create", "Order Create Workflow").
		AddInitial("start", model.TriggerTypeCodes.ENTITY_CHANGE,
			workflow.WithConfig("entityName", "Order"),
			workflow.WithConfig("events", []string{"create"}),
			workflow.WithConfig("filter", "amount >= 100"),
		).
		AddTask("run", "capture").
		AddFinal("end").
		Chain("start", "run", "end").
		Build()
	require.NoError(t, err)
	require.NoError(t, st.SaveDefinition(ctx, defCreate))

	engine, err := workflow.NewEngine(
		reg,
		st,
		workflow.WithMessageBus(bus),
		workflow.WithTriggerShardKey("tenant-eu"),
	)
	require.NoError(t, err)
	require.NoError(t, engine.StartTriggerListener(ctx))
	defer engine.StopTriggerListener()

	// Dynamically add Workflow 2 after StartTriggerListener: sharded table match, update+delete events
	defSharded, err := workflow.NewBuilder("wf-order-eu-updates", "EU Order Update/Delete").
		AddInitial("start", model.TriggerTypeCodes.ENTITY_CHANGE,
			workflow.WithConfig("table", "orders"),
			workflow.WithConfig("shardKey", "tenant-eu"),
			workflow.WithConfig("events", []string{"update", "delete"}),
		).
		AddTask("run", "capture").
		AddFinal("end").
		Chain("start", "run", "end").
		Build()
	require.NoError(t, err)
	require.NoError(t, engine.SaveDefinition(ctx, defSharded))

	// 1. Create event below filter (amount 40 < 100) -> should NOT trigger wf-order-create
	require.NoError(t, workflow.PublishEntityChange(bus, entity.AddEntity, &testOrderEntity{
		BaseEntityEx: entity.BaseEntityEx{Id: "ord-low"},
		OrderId:      "ORD-LOW",
		Amount:       40,
	}))

	// 2. Create event matching filter (amount 150 >= 100) -> SHOULD trigger wf-order-create
	require.NoError(t, workflow.PublishEntityChange(bus, entity.AddEntity, &testOrderEntity{
		BaseEntityEx: entity.BaseEntityEx{Id: "ord-high"},
		OrderId:      "ORD-HIGH",
		Amount:       150,
	}))

	// 3. Delete event on shard tenant-eu -> SHOULD trigger wf-order-eu-updates (and NOT wf-order-create)
	require.NoError(t, workflow.PublishEntityChange(bus, entity.DeleteEntity, &testOrderEntity{
		BaseEntityEx: entity.BaseEntityEx{Id: "ord-eu-1"},
		OrderId:      "ORD-EU-1",
		Amount:       25,
		Tenant:       "tenant-eu",
	}))

	// 4. Self-trigger guard: wf_inst changes must never trigger anything
	require.NoError(t, workflow.PublishEntityChange(bus, entity.AddEntity, &model.WorkflowInstance{
		BaseEntityEx: entity.BaseEntityEx{Id: "inst-noise"},
		WorkflowId:   "wf-order-create",
	}))

	require.Eventually(t, func() bool {
		c1, _ := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-order-create", Status: model.WorkflowStatusCodes.COMPLETED})
		c2, _ := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-order-eu-updates", Status: model.WorkflowStatusCodes.COMPLETED})
		return len(c1) == 1 && len(c2) == 1
	}, 2*time.Second, 20*time.Millisecond)

	// Give a small moment to make sure no extra unwanted instances were spawned
	time.Sleep(50 * time.Millisecond)

	createInsts, err := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-order-create"})
	require.NoError(t, err)
	require.Len(t, createInsts, 1)
	assert.JSONEq(t, `{"orderId":"ORD-HIGH","amount":150,"action":"create","entity":"testOrderEntity","table":"orders","id":"ord-high","shard":""}`, string(createInsts[0].Output))
	assert.Equal(t, "create", createInsts[0].Context["triggerAction"])
	assert.Equal(t, "orders", createInsts[0].Context["triggerTable"])
	assert.Equal(t, "ord-high", createInsts[0].Context["triggerEntityId"])

	// Verify second workflow matched explicit table "orders" + shard "tenant-eu" + "delete"
	euInsts, err := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-order-eu-updates"})
	require.NoError(t, err)
	require.Len(t, euInsts, 1)
	assert.JSONEq(t, `{"orderId":"ORD-EU-1","amount":25,"action":"delete","entity":"testOrderEntity","table":"orders","id":"ord-eu-1","shard":"tenant-eu"}`, string(euInsts[0].Output))
	assert.Equal(t, "tenant-eu", euInsts[0].Context["triggerShardKey"])
}

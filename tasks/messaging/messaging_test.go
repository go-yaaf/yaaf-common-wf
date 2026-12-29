package messagingtask_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/messaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	messagingtask "github.com/go-yaaf/yaaf-common-wf/tasks/messaging"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry, opts ...workflow.EngineOption) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	allOpts := append([]workflow.EngineOption{workflow.WithDatabase(db)}, opts...)
	eng, err := workflow.NewEngine(reg, allOpts...)
	require.NoError(t, err)
	return eng
}

func TestMessagingPublishAndPush(t *testing.T) {
	bus, err := messaging.NewInMemoryMessageBus()
	require.NoError(t, err)
	defer func() { _ = bus.Close() }()

	received := make(chan messaging.IMessage, 1)
	subID, err := bus.Subscribe(context.Background(), "sub-orders", messaging.NewEntityMessage, func(msg messaging.IMessage) bool {
		received <- msg
		return true
	}, "orders.created")
	require.NoError(t, err)
	defer bus.Unsubscribe(context.Background(), subID)

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(messagingtask.TaskName, messagingtask.Task)

	def, err := workflow.NewBuilder("mq-wf", "Messaging Test").
		Config("env", "prod").
		Context("traceId", "trace-77").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("pub", messagingtask.TaskName, workflow.WithMessagingConfig(model.MessagingTaskConfig{
			Pattern:   "PUBLISH",
			Topic:     "orders.created",
			OpCode:    10,
			Addressee: "billing-{{config.env}}",
			SessionId: "{{ctx.traceId}}",
			Headers:   map[string]string{"X-Env": "{{config.env}}"},
			Payload:   `{"orderId":"{{step.orderId}}","amount":{{step.amount}}}`,
		})).
		AddTask("push-q", messagingtask.TaskName, workflow.WithMessagingConfig(model.MessagingTaskConfig{
			Pattern: "PUSH",
			Topic:   "jobs.email",
		})).
		AddFinal("end").
		Chain("start", "pub", "push-q", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg, workflow.WithTaskMessageBus(bus))
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"orderId":"ORD-88","amount":42.5}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)

	select {
	case msg := <-received:
		assert.Equal(t, "orders.created", msg.Topic())
		assert.Equal(t, 10, msg.OpCode())
		assert.Equal(t, "billing-prod", msg.Addressee())
		assert.Equal(t, "trace-77", msg.SessionId())
		payload, ok := msg.Payload().(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "ORD-88", payload["orderId"])
		assert.Equal(t, float64(42.5), payload["amount"])
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for published message")
	}

	popped, err := bus.Pop(context.Background(), messaging.NewMessage[any], 500*time.Millisecond, "jobs.email")
	require.NoError(t, err)
	assert.Equal(t, "jobs.email", popped.Topic())
}

func TestMessagingMissingTopicFails(t *testing.T) {
	bus, err := messaging.NewInMemoryMessageBus()
	require.NoError(t, err)
	defer func() { _ = bus.Close() }()

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(messagingtask.TaskName, messagingtask.Task)

	def, err := workflow.NewBuilder("mq-err", "Messaging Error").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("pub", messagingtask.TaskName, workflow.WithMessagingConfig(model.MessagingTaskConfig{
			Pattern: "PUBLISH",
			Topic:   "",
		})).
		AddFinal("end").
		Chain("start", "pub", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg, workflow.WithTaskMessageBus(bus))
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
}

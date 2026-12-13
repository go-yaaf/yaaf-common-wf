package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL())

	engine, err := workflow.NewEngine(reg, store)
	require.NoError(t, err)
	return engine
}

func TestEngineSequentialWorkflow(t *testing.T) {
	type numberPayload struct {
		Value int `json:"value"`
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("math.double", workflow.TypedTask(func(_ context.Context, in numberPayload) (numberPayload, error) {
		return numberPayload{Value: in.Value * 2}, nil
	}))
	reg.MustRegister("math.addTen", workflow.TypedTask(func(_ context.Context, in numberPayload) (numberPayload, error) {
		return numberPayload{Value: in.Value + 10}, nil
	}))

	def, err := workflow.NewBuilder("math-seq", "Sequential Math").
		Version("1.0").
		Step("double", "math.double").
		Step("add-ten", "math.addTen").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"value":5}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"value":20}`, string(inst.Output))
	assert.Len(t, inst.Steps, 2)
	assert.Equal(t, "double", inst.Steps[0].StepId)
	assert.JSONEq(t, `{"value":10}`, string(inst.Steps[0].Output))
	assert.Equal(t, "add-ten", inst.Steps[1].StepId)
	assert.JSONEq(t, `{"value":20}`, string(inst.Steps[1].Output))
	assert.NotZero(t, inst.CompletedOn)

	// Verify instance is tracked in store
	stored, err := engine.GetInstance(context.Background(), inst.Id)
	require.NoError(t, err)
	assert.Equal(t, inst.Id, stored.Id)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, stored.Status)
}

func TestEngineParallelForkJoin(t *testing.T) {
	type order struct {
		OrderID string  `json:"order_id"`
		Amount  float64 `json:"amount"`
	}
	type paymentResult struct {
		ReceiptID string `json:"receipt_id"`
	}
	type inventoryResult struct {
		Reserved bool `json:"reserved"`
	}
	type fulfillmentJoin struct {
		Payment   paymentResult   `json:"payment"`
		Inventory inventoryResult `json:"inventory"`
	}
	type summary struct {
		Done      bool   `json:"done"`
		ReceiptID string `json:"receipt_id"`
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("order.validate", workflow.TypedTask(func(_ context.Context, in order) (order, error) {
		return in, nil
	}))
	reg.MustRegister("payment.charge", workflow.TypedTask(func(_ context.Context, in order) (paymentResult, error) {
		time.Sleep(20 * time.Millisecond)
		return paymentResult{ReceiptID: "rcpt-" + in.OrderID}, nil
	}))
	reg.MustRegister("inventory.reserve", workflow.TypedTask(func(_ context.Context, _ order) (inventoryResult, error) {
		time.Sleep(20 * time.Millisecond)
		return inventoryResult{Reserved: true}, nil
	}))
	reg.MustRegister("order.notify", workflow.TypedTask(func(_ context.Context, in fulfillmentJoin) (summary, error) {
		return summary{
			Done:      in.Inventory.Reserved && in.Payment.ReceiptID != "",
			ReceiptID: in.Payment.ReceiptID,
		}, nil
	}))

	def, err := workflow.NewBuilder("order-flow", "Order Flow").
		Step("validate", "order.validate").
		Fork("fulfillment",
			workflow.Branch("payment", func(b *workflow.BranchBuilder) {
				b.Step("charge", "payment.charge")
			}),
			workflow.Branch("inventory", func(b *workflow.BranchBuilder) {
				b.Step("reserve", "inventory.reserve")
			}),
		).
		Step("notify", "order.notify").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order_id":"ORD-42","amount":99.5}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"done":true,"receipt_id":"rcpt-ORD-42"}`, string(inst.Output))
	// Steps: validate + fulfillment (parallel) + charge + reserve + notify = 5
	assert.Len(t, inst.Steps, 5)
}

func TestEngineParallelFailFastAndWaitAll(t *testing.T) {
	boom := errors.New("branch failure")

	t.Run("fail_fast cancels sibling branch", func(t *testing.T) {
		var siblingCanceled atomic.Bool
		siblingStarted := make(chan struct{})

		reg := workflow.NewTaskRegistry()
		reg.MustRegister("fail.now", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			<-siblingStarted
			return nil, boom
		})
		reg.MustRegister("slow.sibling", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
			close(siblingStarted)
			select {
			case <-ctx.Done():
				siblingCanceled.Store(true)
				return nil, ctx.Err()
			case <-time.After(2 * time.Second):
				return in, nil
			}
		})

		def, err := workflow.NewBuilder("ff-wf", "Fail Fast").
			Fork("parallel",
				workflow.Branch("failing", func(b *workflow.BranchBuilder) { b.Step("s1", "fail.now") }),
				workflow.Branch("slow", func(b *workflow.BranchBuilder) { b.Step("s2", "slow.sibling") }),
			).
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
		require.Error(t, err)
		assert.ErrorIs(t, err, boom)
		assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
		assert.True(t, siblingCanceled.Load(), "expected sibling branch to be canceled on fail-fast")
	})

	t.Run("wait_all lets sibling complete", func(t *testing.T) {
		var siblingCompleted atomic.Bool

		reg := workflow.NewTaskRegistry()
		reg.MustRegister("fail.now", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			return nil, boom
		})
		reg.MustRegister("ok.sibling", func(_ context.Context, in json.RawMessage) (json.RawMessage, error) {
			time.Sleep(30 * time.Millisecond)
			siblingCompleted.Store(true)
			return in, nil
		})

		def, err := workflow.NewBuilder("wa-wf", "Wait All").
			ForkWaitAll("parallel",
				workflow.Branch("failing", func(b *workflow.BranchBuilder) { b.Step("s1", "fail.now") }),
				workflow.Branch("ok", func(b *workflow.BranchBuilder) { b.Step("s2", "ok.sibling") }),
			).
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
		require.Error(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
		assert.True(t, siblingCompleted.Load(), "expected sibling branch to finish when fail_fast is false")
	})
}

func TestEngineAsyncStartAndCancel(t *testing.T) {
	started := make(chan struct{})

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("wait.forever", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})

	def, err := workflow.NewBuilder("async-wf", "Async Workflow").
		Step("wait", "wait.forever").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	instanceID, err := engine.Start(context.Background(), def, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.NotEmpty(t, instanceID)

	<-started
	require.NoError(t, engine.Cancel(instanceID))

	require.Eventually(t, func() bool {
		inst, err := engine.GetInstance(context.Background(), instanceID)
		return err == nil && inst.Status == model.WorkflowStatusCodes.CANCELED
	}, 2*time.Second, 10*time.Millisecond)
}

func TestEngineRunByIDAndListInstances(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	reg.MustRegister("echo", func(_ context.Context, in json.RawMessage) (json.RawMessage, error) {
		return in, nil
	})

	def, err := workflow.NewBuilder("echo-wf", "Echo").
		Step("echo", "echo").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	require.NoError(t, engine.SaveDefinition(context.Background(), def))

	_, err = engine.RunByID(context.Background(), "echo-wf", json.RawMessage(`{"n":1}`))
	require.NoError(t, err)
	_, err = engine.RunByID(context.Background(), "echo-wf", json.RawMessage(`{"n":2}`))
	require.NoError(t, err)

	list, err := engine.ListInstances(context.Background(), model.InstanceFilter{
		WorkflowId: "echo-wf",
		Status:     model.WorkflowStatusCodes.COMPLETED,
	})
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

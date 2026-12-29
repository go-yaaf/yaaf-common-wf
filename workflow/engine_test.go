package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/messaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	engine, err := workflow.NewEngine(reg, workflow.WithDatabase(db))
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
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("double", "math.double").
		AddTask("add-ten", "math.addTen").
		AddFinal("end").
		Chain("start", "double", "add-ten", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"value":5}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"value":20}`, string(inst.Output))
	assert.Len(t, inst.Steps, 4)
	assert.Equal(t, "start", inst.Steps[0].StepId)
	assert.Equal(t, "double", inst.Steps[1].StepId)
	assert.JSONEq(t, `{"value":10}`, string(inst.Steps[1].Output))
	assert.Equal(t, "add-ten", inst.Steps[2].StepId)
	assert.JSONEq(t, `{"value":20}`, string(inst.Steps[2].Output))
	assert.Equal(t, "end", inst.Steps[3].StepId)
	assert.NotZero(t, inst.CompletedOn)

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
		Charge  paymentResult   `json:"charge"`
		Reserve inventoryResult `json:"reserve"`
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
			Done:      in.Reserve.Reserved && in.Charge.ReceiptID != "",
			ReceiptID: in.Charge.ReceiptID,
		}, nil
	}))

	def, err := workflow.NewBuilder("order-flow", "Order Flow").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("validate", "order.validate").
		AddFork("fulfillment-fork").
		AddTask("charge", "payment.charge").
		AddTask("reserve", "inventory.reserve").
		AddJoin("fulfillment-join").
		AddTask("notify", "order.notify").
		AddFinal("end").
		Chain("start", "validate", "fulfillment-fork").
		Connect("fulfillment-fork", "charge").
		Connect("fulfillment-fork", "reserve").
		Connect("charge", "fulfillment-join").
		Connect("reserve", "fulfillment-join").
		Chain("fulfillment-join", "notify", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order_id":"ORD-42","amount":99.5}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"done":true,"receipt_id":"rcpt-ORD-42"}`, string(inst.Output))
	// start + validate + fork + charge + reserve + join + notify + end = 8
	assert.Len(t, inst.Steps, 8)
}

func TestEngineConditionalRoutes(t *testing.T) {
	type order struct {
		Amount float64 `json:"amount"`
		Tier   string  `json:"tier"`
	}
	type decision struct {
		Route string `json:"route"`
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("order.check", workflow.TypedTask(func(_ context.Context, in order) (order, error) {
		return in, nil
	}))
	reg.MustRegister("route.vip", workflow.TypedTask(func(_ context.Context, _ order) (decision, error) {
		return decision{Route: "vip"}, nil
	}))
	reg.MustRegister("route.review", workflow.TypedTask(func(_ context.Context, _ order) (decision, error) {
		return decision{Route: "review"}, nil
	}))
	reg.MustRegister("route.standard", workflow.TypedTask(func(_ context.Context, _ order) (decision, error) {
		return decision{Route: "standard"}, nil
	}))
	reg.MustRegisterCondition("isVIP", workflow.TypedCondition(func(_ context.Context, in order) (bool, error) {
		return in.Tier == "vip", nil
	}))

	def, err := workflow.NewBuilder("cond-wf", "Conditional Routing").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("check", "order.check").
		AddTask("vip-path", "route.vip").
		AddTask("review-path", "route.review").
		AddTask("standard-path", "route.standard").
		AddFinal("end").
		Connect("start", "check").
		ConnectWhen("check", "vip-path", "isVIP").
		ConnectWhen("check", "review-path", "amount > 1000").
		ConnectDefault("check", "standard-path").
		Connect("vip-path", "end").
		Connect("review-path", "end").
		Connect("standard-path", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"amount":50,"tier":"vip"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"route":"vip"}`, string(inst.Output))

	inst, err = engine.Run(context.Background(), def, json.RawMessage(`{"amount":2500,"tier":"regular"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"route":"review"}`, string(inst.Output))

	inst, err = engine.Run(context.Background(), def, json.RawMessage(`{"amount":40,"tier":"regular"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"route":"standard"}`, string(inst.Output))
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
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddFork("fork").
			AddTask("s1", "fail.now").
			AddTask("s2", "slow.sibling").
			AddJoin("join").
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "s1").
			Connect("fork", "s2").
			Connect("s1", "join").
			Connect("s2", "join").
			Connect("join", "end").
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
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddForkWaitAll("fork").
			AddTask("s1", "fail.now").
			AddTask("s2", "ok.sibling").
			AddJoin("join").
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "s1").
			Connect("fork", "s2").
			Connect("s1", "join").
			Connect("s2", "join").
			Connect("join", "end").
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
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("wait", "wait.forever").
		AddFinal("end").
		Chain("start", "wait", "end").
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
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("echo", "echo").
		AddFinal("end").
		Chain("start", "echo", "end").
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

func TestEngineWorkflowAndStepConfigVariables(t *testing.T) {
	type cfgReport struct {
		DB       string `json:"db"`
		Timeout  int    `json:"timeout"`
		ReadOnly bool   `json:"readOnly"`
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("step.readConfig", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		db, _ := workflow.GetConfigString(ctx, "dbConnectionString")
		timeout, _ := workflow.GetConfigInt(ctx, "timeoutSec")
		ro, _ := workflow.GetConfigBool(ctx, "readOnly")
		return json.Marshal(cfgReport{DB: db, Timeout: timeout, ReadOnly: ro})
	})

	def, err := workflow.NewBuilder("cfg-wf", "Config Test").
		Config("dbConnectionString", "postgres://global-host/app").
		Config("timeoutSec", "30").
		Config("readOnly", "false").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddFork("fork").
		AddTask("use-global", "step.readConfig").
		AddTask("override-db", "step.readConfig",
			workflow.WithConfig("dbConnectionString", "postgres://replica-host/app"),
			workflow.WithConfig("readOnly", true),
		).
		AddJoin("join").
		AddFinal("end").
		Connect("start", "fork").
		Connect("fork", "use-global").
		Connect("fork", "override-db").
		Connect("use-global", "join").
		Connect("override-db", "join").
		Connect("join", "end").
		Build()
	require.NoError(t, err)

	raw, err := workflow.ToJSON(def)
	require.NoError(t, err)
	reloaded, err := workflow.FromJSON(raw)
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), reloaded, json.RawMessage(`{}`))
	require.NoError(t, err)

	var joined map[string]cfgReport
	require.NoError(t, json.Unmarshal(inst.Output, &joined))

	assert.Equal(t, cfgReport{
		DB:       "postgres://global-host/app",
		Timeout:  30,
		ReadOnly: false,
	}, joined["use-global"])

	assert.Equal(t, cfgReport{
		DB:       "postgres://replica-host/app",
		Timeout:  30,
		ReadOnly: true,
	}, joined["override-db"])
}

func TestEngineGlobalRuntimeContext(t *testing.T) {
	reg := workflow.NewTaskRegistry()

	reg.MustRegister("init", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
		tag, _ := workflow.GetVarString(ctx, "initialTag")
		workflow.SetVar(ctx, "initialTag", tag+"-updated")
		workflow.SetVar(ctx, "traceId", "trace-999")
		workflow.SetVar(ctx, "needsEscalation", true)
		return in, nil
	})
	reg.MustRegister("branch.a", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
		traceID, _ := workflow.GetVarString(ctx, "traceId")
		workflow.SetVar(ctx, "branchA", "ok:"+traceID)
		return in, nil
	})
	reg.MustRegister("branch.b", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
		workflow.SetVar(ctx, "branchBCount", 42)
		return in, nil
	})
	reg.MustRegisterCondition("shouldEscalate", func(ctx context.Context, _ json.RawMessage) (bool, error) {
		v, _ := workflow.GetVarBool(ctx, "needsEscalation")
		return v, nil
	})
	reg.MustRegister("escalate", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		a, _ := workflow.GetVarString(ctx, "branchA")
		b, _ := workflow.GetVarInt(ctx, "branchBCount")
		tag, _ := workflow.GetVarString(ctx, "initialTag")
		mode, _ := workflow.GetWorkflowConfig(ctx, "mode")
		workflow.SetVar(ctx, "finalized", true)
		return json.Marshal(map[string]any{
			"branchA":      a,
			"branchBCount": b,
			"tag":          tag,
			"mode":         mode,
		})
	})

	def, err := workflow.NewBuilder("ctx-wf", "Global Context Test").
		Config("mode", "auto").
		Config("minAmount", "100").
		Context("initialTag", "v1").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("init", "init").
		AddFork("fork").
		AddTask("a", "branch.a").
		AddTask("b", "branch.b").
		AddJoin("join").
		AddTask("escalate", "escalate").
		AddFinal("end").
		Chain("start", "init", "fork").
		Connect("fork", "a").
		Connect("fork", "b").
		Connect("a", "join").
		Connect("b", "join").
		ConnectWhen("join", "escalate", "ctx.needsEscalation == true").
		ConnectDefault("join", "end").
		ConnectWhen("escalate", "end", "config.mode == 'auto'").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"branchA":"ok:trace-999","branchBCount":42,"tag":"v1-updated","mode":"auto"}`, string(inst.Output))

	stored, err := engine.GetInstance(context.Background(), inst.Id)
	require.NoError(t, err)
	assert.Equal(t, "v1-updated", stored.Context["initialTag"])
	assert.Equal(t, "trace-999", stored.Context["traceId"])
	assert.Equal(t, "ok:trace-999", stored.Context["branchA"])
	assert.Equal(t, true, stored.Context["finalized"])
	// Verify initial definition Context was not mutated by runtime execution
	assert.Equal(t, "v1", def.Context["initialTag"])
}

func TestEngineStepDelayRetryTimeoutAndSetContext(t *testing.T) {
	t.Run("delay, retry, and setContext succeed", func(t *testing.T) {
		var attempts atomic.Int32
		reg := workflow.NewTaskRegistry()
		reg.MustRegister("flaky", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			if attempts.Add(1) < 3 {
				return nil, errors.New("transient error")
			}
			return json.RawMessage(`{"order":{"id":"ORD-77"}}`), nil
		})

		def, err := workflow.NewBuilder("step-opts", "Step Options").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("flaky-step", "flaky",
				workflow.WithDelay(15*time.Millisecond),
				workflow.WithRetry(3, 10*time.Millisecond),
				workflow.WithTimeout(2*time.Second),
				workflow.WithSetContext("orderId", "$.order.id"),
				workflow.WithSetContext("stage", "done"),
			).
			AddFinal("end").
			Chain("start", "flaky-step", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		start := time.Now()
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
		require.NoError(t, err)

		assert.GreaterOrEqual(t, time.Since(start), 30*time.Millisecond)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
		assert.Equal(t, 2, inst.Steps[1].RetryCount)
		assert.Equal(t, "ORD-77", inst.Context["orderId"])
		assert.Equal(t, "done", inst.Context["stage"])
	})

	t.Run("step timeout fails when exceeded", func(t *testing.T) {
		reg := workflow.NewTaskRegistry()
		reg.MustRegister("slow", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(2 * time.Second):
				return json.RawMessage(`{}`), nil
			}
		})

		def, err := workflow.NewBuilder("timeout-wf", "Timeout").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("slow-step", "slow", workflow.WithTimeout(25*time.Millisecond)).
			AddFinal("end").
			Chain("start", "slow-step", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
		require.Error(t, err)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
	})
}

func TestEngineJoinAnyAndAllModes(t *testing.T) {
	t.Run("ANY mode continues after fastest branch and cancels slow sibling", func(t *testing.T) {
		var slowCanceled atomic.Bool
		slowStarted := make(chan struct{})

		reg := workflow.NewTaskRegistry()
		reg.MustRegister("fast.branch", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			<-slowStarted
			time.Sleep(10 * time.Millisecond)
			return json.RawMessage(`{"winner":"fast"}`), nil
		})
		reg.MustRegister("slow.branch", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
			close(slowStarted)
			select {
			case <-ctx.Done():
				slowCanceled.Store(true)
				return nil, ctx.Err()
			case <-time.After(2 * time.Second):
				return json.RawMessage(`{"winner":"slow"}`), nil
			}
		})

		def, err := workflow.NewBuilder("join-any-fast", "Join Any Fast").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddFork("fork").
			AddTask("fast", "fast.branch").
			AddTask("slow", "slow.branch").
			AddJoinAny("join").
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "fast").
			Connect("fork", "slow").
			Connect("fast", "join").
			Connect("slow", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		start := time.Now()
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
		require.NoError(t, err)

		assert.Less(t, time.Since(start), 500*time.Millisecond)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
		assert.JSONEq(t, `{"fast":{"winner":"fast"}}`, string(inst.Output))
		require.Eventually(t, func() bool { return slowCanceled.Load() }, time.Second, 10*time.Millisecond)
	})

	t.Run("ANY mode succeeds if one branch fails and another succeeds, fails if all fail", func(t *testing.T) {
		reg := workflow.NewTaskRegistry()
		reg.MustRegister("ok.branch", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			time.Sleep(15 * time.Millisecond)
			return json.RawMessage(`{"ok":true}`), nil
		})
		reg.MustRegister("err.branch", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			return nil, errors.New("branch error")
		})

		oneOKDef, err := workflow.NewBuilder("join-any-one-ok", "Join Any One OK").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddFork("fork").
			AddTask("good", "ok.branch").
			AddTask("bad", "err.branch").
			AddJoin("join", workflow.WithJoinMode(model.JoinModes.ANY)).
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "good").
			Connect("fork", "bad").
			Connect("good", "join").
			Connect("bad", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		inst, err := engine.Run(context.Background(), oneOKDef, json.RawMessage(`{}`))
		require.NoError(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
		assert.JSONEq(t, `{"good":{"ok":true}}`, string(inst.Output))

		allFailDef, err := workflow.NewBuilder("join-any-all-fail", "Join Any All Fail").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddFork("fork").
			AddTask("bad1", "err.branch").
			AddTask("bad2", "err.branch").
			AddJoinAny("join").
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "bad1").
			Connect("fork", "bad2").
			Connect("bad1", "join").
			Connect("bad2", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		inst, err = engine.Run(context.Background(), allFailDef, json.RawMessage(`{}`))
		require.Error(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
	})

	t.Run("XOR convergence enforces ALL vs ANY join mode", func(t *testing.T) {
		reg := workflow.NewTaskRegistry()
		reg.MustRegister("decide", func(_ context.Context, in json.RawMessage) (json.RawMessage, error) {
			return in, nil
		})
		reg.MustRegister("path.b", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"path":"b"}`), nil
		})
		reg.MustRegister("path.c", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"path":"c"}`), nil
		})

		engine := newTestEngine(t, reg)

		allDef, err := workflow.NewBuilder("xor-join-all", "XOR Join ALL").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("a", "decide").
			AddTask("b", "path.b").
			AddTask("c", "path.c").
			AddJoin("join").
			AddFinal("end").
			Connect("start", "a").
			ConnectWhen("a", "b", "go == 'b'").
			ConnectDefault("a", "c").
			Connect("b", "join").
			Connect("c", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		inst, err := engine.Run(context.Background(), allDef, json.RawMessage(`{"go":"b"}`))
		require.Error(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)

		anyDef, err := workflow.NewBuilder("xor-join-any", "XOR Join ANY").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("a", "decide").
			AddTask("b", "path.b").
			AddTask("c", "path.c").
			AddJoinAny("join").
			AddFinal("end").
			Connect("start", "a").
			ConnectWhen("a", "b", "go == 'b'").
			ConnectDefault("a", "c").
			Connect("b", "join").
			Connect("c", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		inst, err = engine.Run(context.Background(), anyDef, json.RawMessage(`{"go":"b"}`))
		require.NoError(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
		assert.JSONEq(t, `{"path":"b"}`, string(inst.Output))
	})
}

func TestEngineTaskDependencyInjectionAndVisibility(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	for _, name := range []string{"http.request", "mq.publish", "db.query", "cache.op"} {
		taskName := name
		reg.MustRegister(taskName, func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
			if taskName == "db.query" {
				if _, ok := workflow.TaskDatabaseFromContext(ctx); !ok {
					return nil, errors.New("missing task db")
				}
			}
			if taskName == "mq.publish" {
				if _, ok := workflow.TaskMessageBusFromContext(ctx); !ok {
					return nil, errors.New("missing task bus")
				}
			}
			if taskName == "cache.op" {
				if _, ok := workflow.TaskDataCacheFromContext(ctx); !ok {
					return nil, errors.New("missing task cache")
				}
			}
			return input, nil
		})
	}

	makeDef := func(task string) *model.WorkflowDefinition {
		def, err := workflow.NewBuilder("vis-"+task, "Visibility "+task).
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("step1", task).
			AddFinal("end").
			Chain("start", "step1", "end").
			Build()
		require.NoError(t, err)
		return def
	}

	// 1. Without explicit task/bus/cache injections (including typed-nil interfaces):
	//    db.query remains available via fallback to main DB, while mq.publish & cache.op are hidden & rejected.
	storeDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = storeDB.Close() }()

	var typedNilCache *database.InMemoryDataCache
	plainEngine, err := workflow.NewEngine(
		reg,
		workflow.WithDatabase(storeDB),
		workflow.WithTaskDatabase(database.IDatabase(nil)),
		workflow.WithTaskMessageBus(messaging.IMessageBus(nil)),
		workflow.WithTaskDataCache(typedNilCache),
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"db.query", "http.request"}, plainEngine.AvailableTasks())
	assert.True(t, plainEngine.IsTaskAvailable("db.query"))
	assert.False(t, plainEngine.IsTaskAvailable("mq.publish"))
	assert.False(t, plainEngine.IsTaskAvailable("cache.op"))
	assert.True(t, plainEngine.IsTaskAvailable("http.request"))

	assert.NoError(t, plainEngine.ValidateDefinition(makeDef("db.query")))
	assert.ErrorIs(t, plainEngine.ValidateDefinition(makeDef("mq.publish")), workflow.ErrTaskNotFound)
	assert.ErrorIs(t, plainEngine.ValidateDefinition(makeDef("cache.op")), workflow.ErrTaskNotFound)
	assert.NoError(t, plainEngine.ValidateDefinition(makeDef("http.request")))

	instFallback, runErr := plainEngine.Run(context.Background(), makeDef("db.query"), json.RawMessage(`{"ok":true}`))
	require.NoError(t, runErr)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, instFallback.Status)

	// 2. Injecting an explicit TaskDatabase keeps db.query available and uses taskDB.
	taskDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = taskDB.Close() }()

	dbOnlyEngine, err := workflow.NewEngine(
		reg,
		workflow.WithDatabase(storeDB),
		workflow.WithTaskDatabase(taskDB),
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"db.query", "http.request"}, dbOnlyEngine.AvailableTasks())
	inst, err := dbOnlyEngine.Run(context.Background(), makeDef("db.query"), json.RawMessage(`{"ok":true}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)

	// 3. Injecting all three exposes all tasks and passes concrete implementations via ctx.
	taskBus, err := messaging.NewInMemoryMessageBus()
	require.NoError(t, err)
	defer func() { _ = taskBus.Close() }()
	taskCache, err := database.NewInMemoryDataCache()
	require.NoError(t, err)
	defer func() { _ = taskCache.Close() }()

	fullEngine, err := workflow.NewEngine(
		reg,
		workflow.WithDatabase(storeDB),
		workflow.WithTaskDatabase(taskDB),
		workflow.WithTaskMessageBus(taskBus),
		workflow.WithTaskDataCache(taskCache),
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"cache.op", "db.query", "http.request", "mq.publish"}, fullEngine.AvailableTasks())

	for _, task := range []string{"db.query", "mq.publish", "cache.op"} {
		res, runTaskErr := fullEngine.Run(context.Background(), makeDef(task), json.RawMessage(`{"ok":true}`))
		require.NoError(t, runTaskErr)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, res.Status)
	}
}

func TestEngineDatabaseOptionsAndFallbacks(t *testing.T) {
	ctx := context.Background()

	mainDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = mainDB.Close() }()

	instDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = instDB.Close() }()

	taskDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = taskDB.Close() }()

	var seenTaskDB database.IDatabase
	reg := workflow.NewTaskRegistry()
	reg.MustRegister("db.probe", func(taskCtx context.Context, in json.RawMessage) (json.RawMessage, error) {
		db, ok := workflow.TaskDatabaseFromContext(taskCtx)
		require.True(t, ok)
		seenTaskDB = db
		return in, nil
	})

	def, err := workflow.NewBuilder("db-routing", "DB Routing").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("probe", "db.probe").
		AddFinal("end").
		Chain("start", "probe", "end").
		Build()
	require.NoError(t, err)

	// 1. Missing / nil / typed-nil WithDatabase must fail.
	_, err = workflow.NewEngine(reg)
	require.Error(t, err)
	_, err = workflow.NewEngine(reg, workflow.WithDatabase(nil))
	require.Error(t, err)
	var typedNilDB *database.InMemoryDatabase
	_, err = workflow.NewEngine(reg, workflow.WithDatabase(typedNilDB))
	require.Error(t, err)

	// 2. Only WithDatabase -> instanceDB and taskDB fall back to mainDB.
	engMainOnly, err := workflow.NewEngine(reg, workflow.WithDatabase(mainDB))
	require.NoError(t, err)
	assert.Same(t, mainDB, engMainOnly.Database())
	assert.Same(t, mainDB, engMainOnly.InstanceDatabase())
	assert.Same(t, mainDB, engMainOnly.TaskDatabase())

	require.NoError(t, engMainOnly.SaveDefinition(ctx, def))
	inst1, err := engMainOnly.RunByID(ctx, "db-routing", json.RawMessage(`{"run":1}`))
	require.NoError(t, err)
	assert.Same(t, mainDB, seenTaskDB)

	exists, err := mainDB.Exists(ctx, model.NewWorkflowDefinition, "db-routing")
	require.NoError(t, err)
	assert.True(t, exists)
	exists, err = mainDB.Exists(ctx, model.NewWorkflowInstance, inst1.Id)
	require.NoError(t, err)
	assert.True(t, exists)

	// 3. Explicit nil / typed-nil on optional DBs still fall back to mainDB.
	engNilOpt, err := workflow.NewEngine(
		reg,
		workflow.WithDatabase(mainDB),
		workflow.WithInstanceDatabase(nil),
		workflow.WithTaskDatabase(typedNilDB),
	)
	require.NoError(t, err)
	assert.Same(t, mainDB, engNilOpt.InstanceDatabase())
	assert.Same(t, mainDB, engNilOpt.TaskDatabase())

	// 4. Separate mainDB, instanceDB, and taskDB route each concern strictly to its own database.
	mainDB2, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = mainDB2.Close() }()

	engSplit, err := workflow.NewEngine(
		reg,
		workflow.WithDatabase(mainDB2),
		workflow.WithInstanceDatabase(instDB),
		workflow.WithTaskDatabase(taskDB),
	)
	require.NoError(t, err)
	assert.Same(t, mainDB2, engSplit.Database())
	assert.Same(t, instDB, engSplit.InstanceDatabase())
	assert.Same(t, taskDB, engSplit.TaskDatabase())

	tmpl := &model.WorkflowTemplate{
		Name:        "Split Template",
		Category:    model.TemplateCategories.ACTION,
		StartStepId: "start",
		Steps: []model.StepDefinition{
			{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
			{Id: "end", Type: model.StepTypeCodes.FINAL},
		},
		Transitions: []model.Transition{{From: "start", To: "end"}},
	}
	tmpl.Id = "tpl-split"
	require.NoError(t, engSplit.SaveTemplate(ctx, tmpl))
	require.NoError(t, engSplit.SaveDefinition(ctx, def))

	seenTaskDB = nil
	inst2, err := engSplit.RunByID(ctx, "db-routing", json.RawMessage(`{"run":2}`))
	require.NoError(t, err)
	assert.Same(t, taskDB, seenTaskDB)

	// Definitions & templates live only in mainDB2.
	defInMain, err := mainDB2.Exists(ctx, model.NewWorkflowDefinition, "db-routing")
	require.NoError(t, err)
	assert.True(t, defInMain)
	defInInst, err := instDB.Exists(ctx, model.NewWorkflowDefinition, "db-routing")
	require.NoError(t, err)
	assert.False(t, defInInst)
	tmplInMain, err := mainDB2.Exists(ctx, model.NewWorkflowTemplate, "tpl-split")
	require.NoError(t, err)
	assert.True(t, tmplInMain)

	// Instances live only in instDB.
	instInMain, err := mainDB2.Exists(ctx, model.NewWorkflowInstance, inst2.Id)
	require.NoError(t, err)
	assert.False(t, instInMain)
	instInInst, err := instDB.Exists(ctx, model.NewWorkflowInstance, inst2.Id)
	require.NoError(t, err)
	assert.True(t, instInInst)

	// Verify DeleteInstance and DeleteDefinition work through Engine helpers.
	require.NoError(t, engSplit.DeleteInstance(ctx, inst2.Id))
	_, err = engSplit.GetInstance(ctx, inst2.Id)
	assert.ErrorIs(t, err, workflow.ErrInstanceNotFound)
	require.NoError(t, engSplit.DeleteDefinition(ctx, "db-routing"))
	_, err = engSplit.GetDefinition(ctx, "db-routing")
	assert.ErrorIs(t, err, workflow.ErrDefinitionNotFound)
}

package workflow_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func TestDebugStepByStepSequentialAndResolvedPreview(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	reg.MustRegister("http.request", func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		step, _ := workflow.StepFromContext(ctx)
		url := workflow.ResolvePlaceholders(ctx, input, step.HttpConfig.Endpoint)
		body := workflow.ResolvePlaceholders(ctx, input, step.HttpConfig.Body)
		return json.Marshal(map[string]any{
			"url":  url,
			"body": body,
			"tier": "vip",
		})
	})
	reg.MustRegister("finalize", func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		env, _ := workflow.GetWorkflowConfig(ctx, "env")
		tier, _ := workflow.GetVarString(ctx, "lastTier")
		return json.Marshal(map[string]any{
			"env":  env,
			"tier": tier,
		})
	})

	def, err := workflow.NewBuilder("dbg-seq", "Debug Sequential").
		Config("env", "staging").
		Config("baseUrl", "https://api.example.com").
		Context("traceId", "tr-001").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("call-api", "http.request",
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     "POST",
				Endpoint: "{{config.baseUrl}}/orders/{{step.orderId}}",
				Headers: map[string]string{
					"Authorization": "Bearer secret-{{ctx.traceId}}",
					"X-Trace":       "{{ctx.traceId}}",
				},
				Body: `{"orderId":"{{step.orderId}}","amount":{{step.amount}}}`,
			}),
			workflow.WithConfig("stepTag", "orders"),
			workflow.WithSetContext("lastTier", "$.tier"),
		).
		AddTask("done", "finalize").
		AddFinal("end").
		Chain("start", "call-api", "done", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	ctx := context.Background()

	session, err := engine.StartDebug(ctx, def, json.RawMessage(`{"orderId":"ORD-99","amount":250}`))
	require.NoError(t, err)

	snap := session.Snapshot()
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snap.Status)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "start", snap.PausedStep.StepId)
	assert.Empty(t, snap.Instance.Steps)

	// Step 1: start (INITIAL) -> pauses at call-api
	snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snap.Status)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "call-api", snap.PausedStep.StepId)
	require.Len(t, snap.Instance.Steps, 1)
	assert.Equal(t, "call-api", snap.Instance.Steps[0].NextStepId)

	// Inspect resolved HTTP preview BEFORE call-api runs
	httpPreview, ok := snap.PausedStep.ResolvedPreview["http"].(entity.Json)
	require.True(t, ok)
	assert.Equal(t, "https://api.example.com/orders/ORD-99", httpPreview["endpoint"])
	assert.Equal(t, `{"orderId":"ORD-99","amount":250}`, httpPreview["body"])
	strMap, okStr := httpPreview["headers"].(map[string]string)
	require.True(t, okStr)
	assert.Equal(t, "tr-001", strMap["X-Trace"])
	assert.Equal(t, "••••••••", strMap["Authorization"])
	assert.Equal(t, "staging", snap.PausedStep.WorkflowConfig["env"])
	assert.Equal(t, "orders", snap.PausedStep.StepConfig["stepTag"])

	// Step 2: execute call-api -> pauses at done
	snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snap.Status)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "done", snap.PausedStep.StepId)
	require.Len(t, snap.Instance.Steps, 2)
	callStep := snap.Instance.Steps[1]
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, callStep.Status)
	assert.Equal(t, "done", callStep.NextStepId)
	assert.Equal(t, "tr-001", callStep.ContextBefore["traceId"])
	assert.Equal(t, "vip", callStep.Context["lastTier"])
	assert.NotNil(t, callStep.Variables["resolvedPreview"])

	// Step 3: done -> pauses at end
	snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snap.Status)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "end", snap.PausedStep.StepId)

	// Step 4: end -> completes workflow
	snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, snap.Status)
	assert.Nil(t, snap.PausedStep)
	assert.JSONEq(t, `{"env":"staging","tier":"vip"}`, string(snap.Instance.Output))
}

func TestDebugEditInputContextAndMockStep(t *testing.T) {
	var sideEffectCalled atomic.Bool

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("external.call", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
		sideEffectCalled.Store(true)
		return json.RawMessage(`{"amount":10}`), nil
	})
	reg.MustRegister("route.target", func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		note, _ := workflow.GetVarString(ctx, "debugNote")
		return json.Marshal(map[string]any{
			"received": json.RawMessage(input),
			"note":     note,
		})
	})

	def, err := workflow.NewBuilder("dbg-mock", "Debug Edit and Mock").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("ext", "external.call", workflow.WithSetContext("charge", "$.amount")).
		AddTask("high", "route.target").
		AddTask("low", "route.target").
		AddFinal("end").
		Connect("start", "ext").
		ConnectWhen("ext", "high", "$.amount >= 500").
		ConnectDefault("ext", "low").
		Connect("high", "end").
		Connect("low", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	ctx := context.Background()

	session, err := engine.StartDebug(ctx, def, json.RawMessage(`{"init":1}`))
	require.NoError(t, err)

	// Step start -> paused at ext
	_, err = session.StepNext(ctx, workflow.DebugStepInput{})
	require.NoError(t, err)

	// Mock ext output with amount=900 and inject debugNote into Context!
	snap, err := session.StepNext(ctx, workflow.DebugStepInput{
		Context:    entity.Json{"debugNote": "injected-in-debugger"},
		MockOutput: json.RawMessage(`{"amount":900,"source":"mock"}`),
		HasMock:    true,
	})
	require.NoError(t, err)
	assert.False(t, sideEffectCalled.Load(), "real external task must not run when mocked")
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "high", snap.PausedStep.StepId)
	assert.True(t, snap.Instance.Steps[1].Mocked)
	assert.Equal(t, float64(900), snap.Instance.Steps[1].Context["charge"])

	// Edit Input to 'high' before stepping
	snap, err = session.StepNext(ctx, workflow.DebugStepInput{
		Input: json.RawMessage(`{"amount":999,"edited":true}`),
	})
	require.NoError(t, err)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "end", snap.PausedStep.StepId)

	// Finish workflow
	snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, snap.Status)
	assert.JSONEq(t, `{"received":{"amount":999,"edited":true},"note":"injected-in-debugger"}`, string(snap.Instance.Output))
}

func TestDebugBreakpointsAndContinue(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	reg.MustRegister("pass", func(_ context.Context, input json.RawMessage) (json.RawMessage, error) {
		return input, nil
	})

	def, err := workflow.NewBuilder("dbg-bp", "Debug Breakpoints").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("s1", "pass").
		AddTask("s2", "pass").
		AddTask("s3", "pass").
		AddFinal("end").
		Chain("start", "s1", "s2", "s3", "end").
		Build()
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	ctx := context.Background()

	// Run immediately to first breakpoint at s2
	session, err := engine.StartDebug(
		ctx,
		def,
		json.RawMessage(`{"ok":true}`),
		workflow.WithPauseImmediately(false),
		workflow.WithBreakpoints("s2"),
	)
	require.NoError(t, err)

	snap := session.Snapshot()
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snap.Status)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "s2", snap.PausedStep.StepId)
	assert.Equal(t, []string{"s2"}, snap.Breakpoints)

	// Add breakpoint at end dynamically, then Continue -> should stop at end
	snap = session.SetBreakpoints([]string{"s2", "end"})
	assert.Equal(t, []string{"end", "s2"}, snap.Breakpoints)

	snap, err = session.Continue(ctx)
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snap.Status)
	require.NotNil(t, snap.PausedStep)
	assert.Equal(t, "end", snap.PausedStep.StepId)

	// Continue from end -> COMPLETED
	snap, err = session.Continue(ctx)
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, snap.Status)
	assert.Nil(t, snap.PausedStep)
}

func TestDebugForkJoinAllAndAnyAndStop(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	reg.MustRegister("echo", func(_ context.Context, input json.RawMessage) (json.RawMessage, error) {
		return input, nil
	})

	t.Run("parallel FORK/JOIN ALL step-by-step", func(t *testing.T) {
		def, err := workflow.NewBuilder("dbg-fork-all", "Debug Fork All").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddFork("fork").
			AddTask("b1", "echo").
			AddTask("b2", "echo").
			AddJoin("join").
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "b1").
			Connect("fork", "b2").
			Connect("b1", "join").
			Connect("b2", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		ctx := context.Background()
		session, err := engine.StartDebug(ctx, def, json.RawMessage(`{"x":1}`))
		require.NoError(t, err)

		// Step start -> fork -> b1/b2 -> ... -> COMPLETED
		var snap *model.DebugSnapshot
		for i := 0; i < 12; i++ {
			snap = session.Snapshot()
			if snap.Status == model.WorkflowStatusCodes.COMPLETED {
				break
			}
			snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
			require.NoError(t, err)
		}
		require.NotNil(t, snap)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, snap.Status)
		assert.JSONEq(t, `{"b1":{"x":1},"b2":{"x":1}}`, string(snap.Instance.Output))
	})

	t.Run("parallel FORK/JOIN ANY cancels paused slow branch cleanly", func(t *testing.T) {
		def, err := workflow.NewBuilder("dbg-fork-any", "Debug Fork Any").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddFork("fork").
			AddTask("fast", "echo").
			AddTask("slow1", "echo").
			AddTask("slow2", "echo").
			AddJoinAny("join").
			AddFinal("end").
			Connect("start", "fork").
			Connect("fork", "fast").
			Connect("fork", "slow1").
			Connect("slow1", "slow2").
			Connect("fast", "join").
			Connect("slow2", "join").
			Connect("join", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		ctx := context.Background()
		// Break at fast and join to force ANY join to win while slow branch is parked in debugger.
		session, err := engine.StartDebug(
			ctx,
			def,
			json.RawMessage(`{"y":2}`),
			workflow.WithPauseImmediately(false),
			workflow.WithBreakpoints("fast", "join"),
		)
		require.NoError(t, err)

		// At least fast or slow1 is paused; continue once or twice until join is reached.
		for i := 0; i < 4; i++ {
			snap := session.Snapshot()
			if snap.PausedStep != nil && snap.PausedStep.StepId == "join" {
				break
			}
			_, err = session.Continue(ctx)
			require.NoError(t, err)
		}
		snap := session.Snapshot()
		require.NotNil(t, snap.PausedStep)
		assert.Equal(t, "join", snap.PausedStep.StepId)

		snap, err = session.Continue(ctx)
		require.NoError(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, snap.Status)
	})

	t.Run("Stop cancels paused session cleanly", func(t *testing.T) {
		def, err := workflow.NewBuilder("dbg-stop", "Debug Stop").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("s1", "echo").
			AddFinal("end").
			Chain("start", "s1", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		session, err := engine.StartDebug(context.Background(), def, json.RawMessage(`{}`))
		require.NoError(t, err)

		snap, err := session.Stop()
		require.NoError(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.CANCELED, snap.Status)
		assert.Nil(t, snap.PausedStep)
	})
}

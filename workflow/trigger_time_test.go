package workflow_test

import (
	"context"
	"encoding/json"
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

func TestParseCronSchedule(t *testing.T) {
	s, err := workflow.ParseCronSchedule("0 9 * * 1-5")
	require.NoError(t, err)

	// Monday 09:00 matches; Sunday 09:00 and Monday 09:01 do not
	mon900 := time.Date(2026, time.December, 14, 9, 0, 0, 0, time.UTC) // Monday
	sun900 := time.Date(2026, time.December, 13, 9, 0, 0, 0, time.UTC) // Sunday
	mon901 := time.Date(2026, time.December, 14, 9, 1, 0, 0, time.UTC)
	assert.True(t, s.Matches(mon900))
	assert.False(t, s.Matches(sun900))
	assert.False(t, s.Matches(mon901))

	// Month/weekday names and step lists
	s2, err := workflow.ParseCronSchedule("*/15 8-10 1,15 DEC MON,SUN")
	require.NoError(t, err)
	assert.True(t, s2.Matches(time.Date(2026, time.December, 15, 8, 30, 0, 0, time.UTC)))  // DOM=15 matches
	assert.True(t, s2.Matches(time.Date(2026, time.December, 14, 10, 45, 0, 0, time.UTC))) // DOW=Mon matches
	assert.False(t, s2.Matches(time.Date(2026, time.December, 16, 8, 0, 0, 0, time.UTC)))  // neither DOM nor DOW

	// Descriptors & Next()
	daily, err := workflow.ParseCronSchedule("@daily")
	require.NoError(t, err)
	next := daily.Next(time.Date(2026, time.December, 16, 10, 15, 0, 0, time.UTC))
	assert.Equal(t, time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), next)

	// Invalid expressions
	_, err = workflow.ParseCronSchedule("0 9 * *")
	assert.Error(t, err)
	_, err = workflow.ParseCronSchedule("75 9 * * *")
	assert.Error(t, err)
	_, err = workflow.ParseCronSchedule("0 9 * * 1-5/0")
	assert.Error(t, err)
}

func TestValidateTimeTriggerDefinition(t *testing.T) {
	_, err := workflow.NewBuilder("bad-cron", "Bad Cron").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "invalid cron"),
		).
		AddFinal("end").
		Connect("start", "end").
		Build()
	assert.ErrorIs(t, err, workflow.ErrInvalidDefinition)

	_, err = workflow.NewBuilder("bad-tz", "Bad Timezone").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "0 9 * * *"),
			workflow.WithConfig("timezone", "Mars/Olympus_Mons"),
		).
		AddFinal("end").
		Connect("start", "end").
		Build()
	assert.ErrorIs(t, err, workflow.ErrInvalidDefinition)

	_, err = workflow.NewBuilder("bad-int", "Bad Interval").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "interval"),
			workflow.WithConfig("intervalSec", 0),
		).
		AddFinal("end").
		Connect("start", "end").
		Build()
	assert.ErrorIs(t, err, workflow.ErrInvalidDefinition)

	validDef, err := workflow.NewBuilder("ok-time", "Valid Time").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "0 9 * * 1-5"),
			workflow.WithConfig("timezone", "Asia/Jerusalem"),
		).
		AddFinal("end").
		Connect("start", "end").
		Build()
	require.NoError(t, err)
	assert.NoError(t, workflow.ValidateDefinition(validDef))
}

func TestEngineSchedulerCronTimezoneAndDisabled(t *testing.T) {
	ctx := context.Background()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	st, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, st.InitDDL())

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("echo-job", func(taskCtx context.Context, in json.RawMessage) (json.RawMessage, error) {
		var payload map[string]any
		_ = json.Unmarshal(in, &payload)
		tz, _ := workflow.GetVarString(taskCtx, "timezone")
		at, _ := workflow.GetVarString(taskCtx, "scheduledAt")
		return json.Marshal(map[string]any{
			"job":         payload["job"],
			"timezone":    tz,
			"scheduledAt": at,
		})
	})

	enabledDef, err := workflow.NewBuilder("wf-cron-il", "Israel 09:00 Digest").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "0 9 * * *"),
			workflow.WithConfig("timezone", "Asia/Jerusalem"),
			workflow.WithConfig("enabled", true),
			workflow.WithConfig("sampleInput", `{"job":"il-digest"}`),
		).
		AddTask("run", "echo-job").
		AddFinal("end").
		Chain("start", "run", "end").
		Build()
	require.NoError(t, err)
	require.NoError(t, st.SaveDefinition(ctx, enabledDef))

	disabledDef, err := workflow.NewBuilder("wf-cron-disabled", "Disabled Schedule").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "* * * * *"),
			workflow.WithConfig("timezone", "UTC"),
			workflow.WithConfig("enabled", false),
		).
		AddTask("run", "echo-job").
		AddFinal("end").
		Chain("start", "run", "end").
		Build()
	require.NoError(t, err)
	require.NoError(t, st.SaveDefinition(ctx, disabledDef))

	loc, err := time.LoadLocation("Asia/Jerusalem")
	require.NoError(t, err)

	var clockUnix atomic.Int64
	// Start at 08:59 Asia/Jerusalem (winter UTC+2 -> 06:59 UTC)
	clockUnix.Store(time.Date(2026, time.December, 16, 8, 59, 0, 0, loc).Unix())

	engine, err := workflow.NewEngine(
		reg,
		st,
		workflow.WithSchedulerTick(50*time.Millisecond),
		workflow.WithSchedulerClock(func() time.Time { return time.Unix(clockUnix.Load(), 0).UTC() }),
	)
	require.NoError(t, err)
	require.NoError(t, engine.StartScheduler(ctx))
	defer engine.StopScheduler()

	// Advance virtual clock to 09:00 Asia/Jerusalem and evaluate twice within the same minute
	clockUnix.Store(time.Date(2026, time.December, 16, 9, 0, 10, 0, loc).Unix())
	engine.EvaluateSchedulesNow(ctx)
	clockUnix.Store(time.Date(2026, time.December, 16, 9, 0, 40, 0, loc).Unix())
	engine.EvaluateSchedulesNow(ctx)

	require.Eventually(t, func() bool {
		list, _ := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-cron-il", Status: model.WorkflowStatusCodes.COMPLETED})
		return len(list) == 1
	}, 2*time.Second, 20*time.Millisecond)

	// Confirm only 1 instance ran for wf-cron-il and 0 for disabled workflow
	time.Sleep(80 * time.Millisecond)
	enabledList, err := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-cron-il"})
	require.NoError(t, err)
	require.Len(t, enabledList, 1)
	assert.Contains(t, string(enabledList[0].Output), `"job":"il-digest"`)
	assert.Contains(t, string(enabledList[0].Output), `"timezone":"Asia/Jerusalem"`)
	assert.Equal(t, "TIME", enabledList[0].Context["triggerType"])
	assert.Equal(t, "2026-12-16T09:00:00+02:00", enabledList[0].Context["scheduledAt"])

	disabledList, err := engine.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-cron-disabled"})
	require.NoError(t, err)
	assert.Empty(t, disabledList)
}

func TestEngineSchedulerIntervalAndMultiReplicaDedup(t *testing.T) {
	ctx := context.Background()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	st, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, st.InitDDL())

	cache, err := database.NewInMemoryDataCache()
	require.NoError(t, err)
	defer func() { _ = cache.Close() }()

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("tick", func(_ context.Context, in json.RawMessage) (json.RawMessage, error) {
		return in, nil
	})

	def, err := workflow.NewBuilder("wf-int-dedup", "Interval Dedup").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithConfig("scheduleMode", "interval"),
			workflow.WithConfig("intervalSec", 5),
			workflow.WithConfig("enabled", true),
			workflow.WithConfig("sampleInput", `{"tick":1}`),
		).
		AddTask("run", "tick").
		AddFinal("end").
		Chain("start", "run", "end").
		Build()
	require.NoError(t, err)
	require.NoError(t, st.SaveDefinition(ctx, def))

	var clockUnix atomic.Int64
	clockUnix.Store(time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC).Unix())

	eng1, err := workflow.NewEngine(
		reg,
		st,
		workflow.WithDataCache(cache),
		workflow.WithSchedulerTick(5*time.Second),
		workflow.WithSchedulerClock(func() time.Time { return time.Unix(clockUnix.Load(), 0).UTC() }),
	)
	require.NoError(t, err)
	eng2, err := workflow.NewEngine(
		reg,
		st,
		workflow.WithDataCache(cache),
		workflow.WithSchedulerTick(5*time.Second),
		workflow.WithSchedulerClock(func() time.Time { return time.Unix(clockUnix.Load(), 0).UTC() }),
	)
	require.NoError(t, err)

	require.NoError(t, eng1.StartScheduler(ctx))
	defer eng1.StopScheduler()
	require.NoError(t, eng2.StartScheduler(ctx))
	defer eng2.StopScheduler()

	// Advance +5s: both replicas evaluate the exact same interval slot -> SetRawNX ensures only 1 executes
	clockUnix.Store(time.Date(2026, time.December, 16, 12, 0, 5, 0, time.UTC).Unix())
	eng1.EvaluateSchedulesNow(ctx)
	eng2.EvaluateSchedulesNow(ctx)

	require.Eventually(t, func() bool {
		list, _ := st.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-int-dedup", Status: model.WorkflowStatusCodes.COMPLETED})
		return len(list) == 1
	}, 2*time.Second, 20*time.Millisecond)

	time.Sleep(50 * time.Millisecond)
	list, err := st.ListInstances(ctx, model.InstanceFilter{WorkflowId: "wf-int-dedup"})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "TIME", list[0].Context["triggerType"])
	assert.Equal(t, "interval", list[0].Context["scheduleMode"])
}

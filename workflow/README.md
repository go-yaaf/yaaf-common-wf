# Workflow Engine Guide (`workflow`)

`github.com/go-yaaf/yaaf-common-wf/workflow` is the core execution, validation, scheduling, trigger, persistence, and debugging engine for `yaaf-common-wf`.

> Looking to expose the engine over HTTP/Gin? See the [Workflow Server Guide](../server/README.md).  
> Back to the [main README](../README.md).

---

## Table of Contents

1. [Core Concepts](#1-core-concepts)
2. [Initializing the Engine (`NewEngine`)](#2-initializing-the-engine-newengine)
3. [Database Separation & Fallbacks](#3-database-separation--fallbacks)
4. [Message Bus & Cache Dependencies](#4-message-bus--cache-dependencies)
5. [Task Registry & Built-In Tasks](#5-task-registry--built-in-tasks)
6. [Building Workflows (`WorkflowBuilder`)](#6-building-workflows-workflowbuilder)
7. [Step Execution Options & Typed Task Configs](#7-step-execution-options--typed-task-configs)
8. [Config (`config.XXX`), Context (`ctx.XXX`), Placeholders & Conditions](#8-config-configxxx-context-ctxxxx-placeholders--conditions)
9. [Running, Tracking & Canceling Workflows](#9-running-tracking--canceling-workflows)
10. [Definitions, Templates & JSON Codec](#10-definitions-templates--json-codec)
11. [Triggers (`MANUAL`, `ENTITY_CHANGE`, `TIME`)](#11-triggers-manual-entity_change-time)
12. [Interactive Debugger (`DebugSession`)](#12-interactive-debugger-debugsession)
13. [Error Sentinels](#13-error-sentinels)

---

## 1. Core Concepts

* **Flat Step List + Workflow-Level Routing**: Every workflow (`model.WorkflowDefinition`) stores an independent slice of `StepDefinition`s that do not reference their neighbors. All routing lives in `WorkflowDefinition.Transitions`.
* **Step Types** (`model.StepTypeCodes`):
  * `INITIAL` — exactly one per workflow (`MANUAL`, `ENTITY_CHANGE`, or `TIME`).
  * `TASK` — invokes a registered `TaskFunc` by name.
  * `FORK` — fans out input concurrently across multiple outgoing branches.
  * `JOIN` — waits for parallel branches (`ALL` default, or `ANY`) and aggregates their outputs into a JSON object keyed by each arriving step ID (e.g. `{"charge": {...}, "reserve": {...}}`).
  * `FINAL` — at least one terminal step per workflow.
* **JSON In / JSON Out**: Every task receives `json.RawMessage` and returns `json.RawMessage`. Use `workflow.TypedTask[In, Out]` and `workflow.TypedCondition[In]` for strongly-typed Go functions.
* **Validation Rules** (`ValidateDefinition`, `ValidateDefinitionTasks`, `Engine.ValidateDefinition`):
  * Exactly one `INITIAL` step and at least one `FINAL` step.
  * Every non-`INITIAL` step must have an incoming transition; every non-`FINAL` step must have an outgoing transition.
  * No invalid cycles, unknown step references, or unavailable tasks.

---

## 2. Initializing the Engine (`NewEngine`)

```go
func NewEngine(registry *TaskRegistry, opts ...EngineOption) (*Engine, error)
```

`NewEngine` accepts a `*TaskRegistry` (creates an empty one if `nil`) and functional `EngineOption`s. It **requires** a main database supplied via `WithDatabase(db)` and automatically runs `InitDDL()` to create/index the workflow tables (`wf_def`, `wf_tmpl`, `wf_inst`) on the configured database(s).

```go
package main

import (
	"context"
	"encoding/json"
	"log"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/tasks"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func main() {
	db, err := database.NewInMemoryDatabase()
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	reg := workflow.NewTaskRegistry()
	tasks.MustRegisterAll(reg)

	engine, err := workflow.NewEngine(
		reg,
		workflow.WithDatabase(db),
	)
	if err != nil {
		log.Fatal(err)
	}

	def, err := workflow.NewBuilder("hello", "Hello Workflow").
		Version("1.0").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("greet", tasks.TaskTemplate,
			workflow.WithConfig("template", `{"msg":"Hello {{.Input.name}}"}`),
			workflow.WithConfig("parseJson", true),
		).
		AddFinal("end").
		Chain("start", "greet", "end").
		Build()
	if err != nil {
		log.Fatal(err)
	}

	if err := engine.SaveDefinition(context.Background(), def); err != nil {
		log.Fatal(err)
	}
	inst, err := engine.RunByID(context.Background(), "hello", json.RawMessage(`{"name":"World"}`))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("status=%s output=%s", model.WorkflowStatusCodes.String(inst.Status), string(inst.Output))
}
```

### Complete `EngineOption` Reference

| Option | Required | Description |
| --- | --- | --- |
| `WithDatabase(db database.IDatabase)` | **Yes** | Main database storing definitions (`wf_def`) and templates (`wf_tmpl`). Also serves as fallback for instances and tasks. |
| `WithInstanceDatabase(db database.IDatabase)` | No | Dedicated database for workflow instances (`wf_inst`). Falls back to `mainDB` when omitted or `nil`. |
| `WithTaskDatabase(db database.IDatabase)` | No | Dedicated database injected into `db.query` tasks. Falls back to `mainDB` when omitted or `nil`. |
| `WithShardKey(key string)` | No | Tenant/sharding key applied to `wf_def`, `wf_tmpl`, and `wf_inst` reads/writes. |
| `WithMessageBus(bus messaging.IMessageBus)` | No | Inbound bus subscribed to `ENTITY-{table}-{key}` events for `ENTITY_CHANGE` triggers. |
| `WithTriggerShardKey(shardKey string)` | No | Default shard key for exact-topic `ENTITY_CHANGE` subscriptions (used with in-memory buses without wildcard matching). |
| `WithTaskMessageBus(bus messaging.IMessageBus)` | No | Bus injected into `mq.publish` tasks. Required for `mq.publish` to appear in `AvailableTasks()`. |
| `WithDataCache(cache database.IDataCache)` | No | Cache used by the `TIME` scheduler for multi-replica slot deduplication (`SetRawNX`). |
| `WithTaskDataCache(cache database.IDataCache)` | No | Cache injected into `cache.op` tasks. Required for `cache.op` to appear in `AvailableTasks()`. |
| `WithSchedulerTick(interval time.Duration)` | No | Polling interval for the built-in `TIME` scheduler (default: `1s`). |
| `WithSchedulerClock(nowFn func() time.Time)` | No | Custom clock source for deterministic scheduler testing. |

---

## 3. Database Separation & Fallbacks

The engine accepts up to three `database.IDatabase` handles (all lifecycle-managed by the host application):

1. **`WithDatabase(mainDB)`** *(required)* — stores `wf_def` (definitions) and `wf_tmpl` (templates). Passing `nil` or a typed-nil interface returns an error.
2. **`WithInstanceDatabase(instDB)`** *(optional)* — isolates high-volume `wf_inst` execution records from definitions/templates. If omitted, `nil`, or typed-nil, `engine.InstanceDatabase()` returns `mainDB`.
3. **`WithTaskDatabase(taskDB)`** *(optional)* — isolates application data queried/mutated by `db.query` tasks. If omitted, `nil`, or typed-nil, `engine.TaskDatabase()` returns `mainDB`.

`InitDDL()` automatically creates tables on the right database:
* When `instanceDB == mainDB`: creates `wf_def`, `wf_tmpl`, and `wf_inst` on `mainDB`.
* When `instanceDB != mainDB`: creates `wf_def` and `wf_tmpl` on `mainDB`, and `wf_inst` on `instanceDB`.

Inspect active database bindings at runtime with `engine.Database()`, `engine.InstanceDatabase()`, `engine.TaskDatabase()`, and `engine.Store()`.

---

## 4. Message Bus & Cache Dependencies

Trigger infrastructure and task-level connectivity are configured separately:

* **Triggers / Scheduler**:
  * `WithMessageBus(bus)` powers `StartTriggerListener` (`ENTITY_CHANGE` triggers). It does **not** expose `mq.publish` to workflows.
  * `WithDataCache(cache)` powers multi-replica slot deduplication in `StartScheduler` (`TIME` triggers). It does **not** expose `cache.op` to workflows.
* **Task Connectivity & Visibility**:
  * `WithTaskMessageBus(bus)` enables `mq.publish` and exposes the bus to tasks via `workflow.TaskMessageBusFromContext(ctx)`.
  * `WithTaskDataCache(cache)` enables `cache.op` and exposes the cache to tasks via `workflow.TaskDataCacheFromContext(ctx)`.
  * `WithTaskDatabase(db)` overrides the database exposed to `db.query` tasks via `workflow.TaskDatabaseFromContext(ctx)` (falling back to `mainDB` when omitted).

Use `engine.AvailableTasks()` and `engine.IsTaskAvailable(name)` to check which registered tasks have all required concrete dependencies configured. `engine.ValidateDefinition(def)` rejects workflows referencing unavailable tasks with `ErrTaskNotFound`.

---

## 5. Task Registry & Built-In Tasks

Create a registry with `workflow.NewTaskRegistry()` and register either predefined tasks from `tasks` or custom Go functions:

```go
reg := workflow.NewTaskRegistry()

// Register all 11 built-in tasks:
tasks.MustRegisterAll(reg)

// Register a custom raw JSON task:
reg.MustRegister("custom.echo", func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
	return input, nil
})

// Register a strongly-typed Go task:
type Order struct {
	OrderID string  `json:"orderId"`
	Amount  float64 `json:"amount"`
}
reg.MustRegister("order.validate", workflow.TypedTask(func(ctx context.Context, in Order) (Order, error) {
	return in, nil
}))

// Register a named condition predicate (referenced on connectors):
reg.MustRegisterCondition("isHighValue", workflow.TypedCondition(func(ctx context.Context, in Order) (bool, error) {
	return in.Amount >= 1000, nil
}))
```

### Built-In Tasks (`tasks.RegisterAll`)

| Constant | Task Name | Dependency / Notes |
| --- | --- | --- |
| `tasks.TaskHTTP` | `http.request` | Configured via `WithHttpConfig(model.HttpTaskConfig{...})` or generic config |
| `tasks.TaskSMTP` | `smtp.send` | Configured via `WithSmtpConfig(model.SmtpTaskConfig{...})` |
| `tasks.TaskMessaging` | `mq.publish` | Requires `WithTaskMessageBus`; configured via `WithMessagingConfig` |
| `tasks.TaskDatabase` | `db.query` | Executes strictly against `WithTaskDatabase` (falls back to `mainDB`); configured via `WithDbConfig` |
| `tasks.TaskCache` | `cache.op` | Requires `WithTaskDataCache`; configured via `WithCacheConfig` |
| `tasks.TaskAI` | `ai.prompt` | Configured via `WithAiConfig(model.AiTaskConfig{...})` |
| `tasks.TaskJSONMap` | `json.map` | JSON reshaping / mapping (`mapping`, `includeUnmapped`) |
| `tasks.TaskTemplate` | `template.render` | Go `text/template` / `html/template` rendering (`template`, `parseJson`) |
| `tasks.TaskWebhook` | `notify.webhook` | Outbound JSON webhook POST |
| `tasks.TaskSlack` | `notify.slack` | Slack incoming webhook notification |
| `tasks.TaskTeams` | `notify.teams` | Microsoft Teams webhook notification |

---

## 6. Building Workflows (`WorkflowBuilder`)

`workflow.NewBuilder(id, name)` constructs a validated `*model.WorkflowDefinition`:

```go
def, err := workflow.NewBuilder("order-fulfillment", "Order Fulfillment").
	Version("1.0").
	Description("Validates orders, routes conditionally, and runs billing + shipping in parallel.").
	Config("warehouse", "US-EAST-1").     // read-only global config (config.warehouse)
	Context("environment", "production").  // initial mutable runtime context (ctx.environment)
	AddInitial("start", model.TriggerTypeCodes.MANUAL).
	AddTask("validate", "order.validate", workflow.WithSetContext("orderId", "$.orderId")).
	AddTask("review", "order.review").
	AddFork("fork").
	AddTask("charge", "payment.charge").
	AddTask("ship", "logistics.ship").
	AddJoin("join"). // waits for ALL branches; use AddJoinAny("join") for ANY branch
	AddTask("notify", tasks.TaskHTTP, workflow.WithHttpConfig(model.HttpTaskConfig{
		Verb:              model.HttpVerbs.POST,
		Endpoint:          "https://hooks.example.com/orders",
		Body:              `{"orderId":"{{ctx.orderId}}","warehouse":"{{config.warehouse}}"}`,
		FailOnErrorStatus: true,
	})).
	AddFinal("end").
	Connect("start", "validate").
	ConnectWhen("validate", "review", "amount > 1000").
	ConnectDefault("validate", "fork").
	Connect("review", "fork").
	Connect("fork", "charge").
	Connect("fork", "ship").
	Connect("charge", "join").
	Connect("ship", "join").
	Chain("join", "notify", "end").
	Build()
```

Additional builder helpers: `ConfigTuples(...)`, `Configs(map[string]string)`, `Contexts(entity.Json)`, `AddForkWaitAll(id, opts...)`, `AddJoinAny(id, opts...)`, `Start(stepID)`.

---

## 7. Step Execution Options & Typed Task Configs

Pass any `workflow.StepOption` when calling `AddInitial`, `AddTask`, `AddFork`, `AddJoin`, or `AddFinal`:

* `WithStepName(name)` — human-readable label.
* `WithConfig(key, value)` / `WithConfigs(entity.Json)` — step-level config overrides (take precedence over workflow-level `Config`).
* `WithSetContext(key, value)` / `WithSetContexts(entity.Json)` — mutates shared `GlobalContext` after the step completes (`"$"` = full output JSON, `"$.a.b"` = dot-path lookup in output JSON, anything else = literal value).
* `WithDelay(d)` — context-aware delay before step execution (`delayMs`).
* `WithTimeout(d)` — per-attempt timeout via `context.WithTimeout` (`timeoutMs`).
* `WithRetry(maxRetries, retryDelay)` — retries on failure unless the workflow context is canceled (`maxRetries`, `retryDelayMs`).
* `WithJoinMode(mode)` — `model.JoinModes.ALL` or `model.JoinModes.ANY` on `JOIN` steps.
* Typed task config options: `WithHttpConfig`, `WithSmtpConfig`, `WithMessagingConfig`, `WithDbConfig`, `WithCacheConfig`, `WithAiConfig`.

---

## 8. Config (`config.XXX`), Context (`ctx.XXX`), Placeholders & Conditions

### Read-Only Config vs. Shared Mutable Context

* **Config (`config.XXX`)**: Defined on the workflow (`WorkflowDefinition.Config` `[]entity.Tuple[string, string]`) and optionally overridden per step (`StepDefinition.Config`). Read inside tasks via `GetWorkflowConfig`, `GetConfig`, `GetConfigString`, `GetConfigInt`, `GetConfigFloat`, `GetConfigBool`, `ConfigFromContext`, `StepConfigFromContext`, or `WorkflowConfigFromContext`.
* **Global Context (`ctx.XXX`)**: Thread-safe runtime map shared across all steps (including parallel branches), seeded from `WorkflowDefinition.Context` and persisted on `WorkflowInstance.Context`. Read/write inside tasks via `SetVar`, `GetVar`, `GetVarString`, `GetVarInt`, `GetVarFloat`, `GetVarBool`, `DeleteVar`, or `GlobalContextFrom(ctx)`.

### Placeholder Substitution

Use `ResolvePlaceholders(ctx, input, text)` and `ResolveValuePlaceholders(ctx, input, val)` to expand:
* `{{step.field}}` / `{{step.nested.field}}` — values from the current step's input JSON.
* `{{ctx.key}}` — values from the shared mutable global context.
* `{{config.key}}` — values from merged config (step config overrides workflow config).

### Connector Conditions (`ConnectWhen`)

Outgoing transitions evaluate conditions in order, falling back to `ConnectDefault`:
* **Built-in expressions**: e.g. `amount > 1000`, `tier == 'vip'`, `status != 'failed'`, `ctx.approved == true`, `config.env == 'prod'`.
* **Registered Go predicates**: e.g. `ConnectWhen("check", "vip-route", "isVIP")` registered via `reg.MustRegisterCondition("isVIP", workflow.TypedCondition(...))`.
* Direct evaluation helper: `workflow.EvaluateCondition(ctx, reg, expr, input)`.

---

## 9. Running, Tracking & Canceling Workflows

```go
ctx := context.Background()

// Synchronous execution (blocks until FINAL or error):
inst, err := engine.Run(ctx, def, json.RawMessage(`{"orderId":"ORD-1","amount":120}`))

// Synchronous execution by persisted workflow ID:
inst, err = engine.RunByID(ctx, "order-fulfillment", json.RawMessage(`{"orderId":"ORD-2","amount":50}`))

// Asynchronous execution:
instID, err := engine.Start(ctx, def, json.RawMessage(`{"orderId":"ORD-3","amount":500}`))
err = engine.Cancel(instID) // cancel a single running instance
engine.CancelAll()          // cancel all active instances on shutdown

// Query & manage persisted instances:
inst, err = engine.GetInstance(ctx, instID)
list, err := engine.ListInstances(ctx, model.InstanceFilter{
	WorkflowId: "order-fulfillment",
	Status:     model.WorkflowStatusCodes.COMPLETED,
})
err = engine.DeleteInstance(ctx, instID)
```

Every `WorkflowInstance` tracks `Status`, `Input`, `Output`, `Error`, `Context` (final shared runtime context), and ordered `Steps` (`StepInstance` entries with `Input`, `Output`, `Variables`, `ContextBefore`, `Context`, `NextStepId`, `RetryCount`, `DurationMs`).

---

## 10. Definitions, Templates & JSON Codec

### Engine Persistence Helpers

* Definitions: `SaveDefinition`, `GetDefinition`, `ListDefinitions`, `DeleteDefinition`.
* Templates: `SaveTemplate`, `GetTemplate`, `ListTemplates`, `DeleteTemplate`.

### JSON Serialization & Embedded Templates

```go
raw, err := workflow.ToJSON(def)
def, err = workflow.FromJSON(raw)

err = workflow.SaveToFile(def, "order.json")
def, err = workflow.LoadFromFile("order.json")

rawTmpl, err := workflow.TemplateToJSON(tmpl)
tmpl, err = workflow.TemplateFromJSON(rawTmpl)

// Load embedded templates/*.json from an embed.FS or fs.FS:
tmpls, err := workflow.LoadTemplatesFromFS(embeddedFS, "templates/*.json")
```

---

## 11. Triggers (`MANUAL`, `ENTITY_CHANGE`, `TIME`)

### Entity Change Triggers (`ENTITY_CHANGE`)

Subscribe the engine to `yaaf-common` entity mutation messages (`ENTITY-{table}-{key}` published by e.g. `postgresql.NewPostgresDatabaseWithMessageBus`):

```go
engine, err := workflow.NewEngine(
	reg,
	workflow.WithDatabase(db),
	workflow.WithMessageBus(bus),
	workflow.WithTriggerShardKey("tenant-eu"), // optional default shard key for in-memory bus
)
if err := engine.StartTriggerListener(ctx); err != nil {
	log.Fatal(err)
}
defer engine.StopTriggerListener()
```

Configure on the `INITIAL` step:
* `entityName` — entity type name matched against `MsgAddressee` (optional).
* `table` — table name matched against `ENTITY-{table}-{key}` (optional).
* `shardKey` — optional shard/tenant filter.
* `events` — slice of `"create"`, `"update"`, `"delete"`.
* `filter` — optional condition expression evaluated against the entity payload.

Matched runs automatically inject `ctx.triggerAction`, `ctx.triggerEntity`, `ctx.triggerTable`, `ctx.triggerEntityId`, and `ctx.triggerShardKey`. Call `engine.SyncEntityChangeTriggers(ctx)` after bulk updates outside `SaveDefinition`/`DeleteDefinition`. To emit events manually, use `workflow.PublishEntityChange(bus, action, ent)`.

### Scheduled Time Triggers (`TIME`)

Start the built-in scheduler (cron with IANA timezones or fixed interval):

```go
engine, err := workflow.NewEngine(
	reg,
	workflow.WithDatabase(db),
	workflow.WithDataCache(cache), // optional: deduplicates ticks across replicas via SetRawNX
)
if err := engine.StartScheduler(ctx); err != nil {
	log.Fatal(err)
}
defer engine.StopScheduler()
```

Configure on the `INITIAL` step:
* `scheduleMode` — `"cron"` or `"interval"`.
* `cron` — 5-field cron expression or descriptor (`@daily`, `@hourly`, etc.). Validate directly with `workflow.ParseCronSchedule(expr)`.
* `timezone` — IANA timezone name (e.g. `"UTC"`, `"Asia/Jerusalem"`).
* `intervalSec` — interval in seconds when `scheduleMode == "interval"`.
* `enabled` — boolean flag to toggle the schedule.
* `sampleInput` — JSON input passed to each scheduled run.

Triggered runs inject `ctx.triggerType`, `ctx.scheduleMode`, `ctx.scheduledAt`, and `ctx.timezone`. Call `engine.EvaluateSchedulesNow(ctx)` to force an immediate tick in tests.

---

## 12. Interactive Debugger (`DebugSession`)

Run draft or saved workflows step-by-step with breakpoints, live input/context inspection, and mock step outputs:

```go
session, err := engine.StartDebug(
	ctx,
	def,
	json.RawMessage(`{"orderId":"DBG-1","amount":99}`),
	workflow.WithBreakpoints("charge"),
	workflow.WithPauseImmediately(true),
	workflow.WithDebugIdleTimeout(10*time.Minute),
)
// Or debug a saved workflow by ID:
// session, err := engine.StartDebugByID(ctx, "order-fulfillment", input, ...)

snap := session.Snapshot()
snap, err = session.StepNext(ctx, workflow.DebugStepInput{})
snap, err = session.SetBreakpoints([]string{"notify"})
snap, err = session.Continue(ctx)
snap, err = session.Stop()
```

Manage active sessions on the engine via `ListDebugSessions()`, `GetDebugSession(id)`, and `RemoveDebugSession(id)`.

---

## 13. Error Sentinels

* Definition / Template: `ErrInvalidDefinition`, `ErrDefinitionNotFound`, `ErrInvalidTemplate`, `ErrTemplateNotFound`
* Tasks / Conditions: `ErrTaskNotFound`, `ErrConditionNotFound`
* Instances: `ErrInstanceNotFound`, `ErrInstanceNotRunning`
* Stores: `ErrNoDefinitionStore`, `ErrNoTemplateStore`
* Debugger: `ErrDebugSessionNotFound`, `ErrDebugSessionFinished`, `ErrDebugSessionNotPaused`

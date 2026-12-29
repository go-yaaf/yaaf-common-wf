# CLAUDE.md — Guide for Claude & Coding Agents (`yaaf-common-wf`)

> Keep this file in sync with `AGENT.md`.

`github.com/go-yaaf/yaaf-common-wf` is a lightweight Go workflow engine library in the `go-yaaf` ecosystem. It executes DAG workflows composed of independent steps wired together at the workflow level, supporting sequential flows, parallel fork/join branches, conditional routes, JSON serialization, static configuration variables, shared runtime global context, instance tracking, and `yaaf-common` persistence/logging.

---

## 1. Repository Layout

```text
yaaf-common-wf/
├── model/                 # Persistent BaseEntityEx entities, @Data structs, and @Enum codes (1 type per file)
│   ├── WorkflowDefinition.go   # @Entity: wf_def  (StartStepId, Config []Tuple[string,string], Context Json, Steps, Transitions)
│   ├── WorkflowTemplate.go     # @Entity: wf_tmpl (Category, Vendor, SampleInput, Config []Tuple[string,string], Steps, Transitions)
│   ├── WorkflowInstance.go     # @Entity: wf_inst (Status, Input, Output, Context, Steps, timestamps)
│   ├── StepDefinition.go       # @Data (Id, Name, Type, Task, FailFast, DelayMs, TimeoutMs, MaxRetries, RetryDelayMs, Config, SetContext)
│   ├── StepInstance.go         # @Data (per-step trace: Input, Output, Variables, ContextBefore, Context, NextStepId, Mocked, Status)
│   ├── Transition.go           # @Data (From, To, Condition, IsDefault)
│   ├── InstanceFilter.go       # @Data (WorkflowId, Status, Limit, Offset)
│   ├── TemplateFilter.go       # @Data (Category, Vendor, Search, Limit, Offset)
│   ├── DebugPausedStep.go      # @Data (paused step payload, variables, resolvedPreview, editable Input & Context)
│   ├── DebugSnapshot.go        # @Data (interactive debug session state, breakpoints, pausedStep, Instance)
│   ├── StepTypeCode.go         # @Enum (UNDEFINED=0, TASK=1, FORK=2, JOIN=3, INITIAL=4, FINAL=5)
│   ├── TemplateCategory.go     # @Enum ("Event", "Alert", "Insight", "Action")
│   └── WorkflowStatusCode.go   # @Enum (UNDEFINED=0, PENDING=1, RUNNING=2, COMPLETED=3, FAILED=4, CANCELED=5, PAUSED=6)
├── workflow/              # Core engine, builder, JSON codec, validator, task registry, config & global context
│   ├── engine.go               # Controller executing DAGs (Run, RunByID, Start, Cancel, GetInstance, ListInstances)
│   ├── debug.go                # Interactive step-by-step debugger (StartDebug, DebugSession, StepNext, Continue, Stop)
│   ├── builder.go              # Fluent programmatic WorkflowBuilder + StepOptions
│   ├── task.go                 # TaskFunc, TypedTask[In, Out], TaskRegistry (tasks + conditions)
│   ├── condition.go            # ConditionFunc, TypedCondition[In], built-in JSON expression evaluator
│   ├── config.go               # Context helpers for read-only Config (config.XXX) & step config variables
│   ├── context.go              # Thread-safe shared mutable workflow Context (ctx.XXX: SetVar / GetVar* / DeleteVar)
│   ├── codec.go                # ToJSON, FromJSON, SaveToFile, LoadFromFile
│   ├── trigger_change.go       # IMessageBus ENTITY_CHANGE listener (ENTITY-{table}-{key}, PublishEntityChange)
│   ├── trigger_time.go         # Built-in TIME scheduler (cron + interval modes, IDataCache slot dedup)
│   ├── validate.go             # Structural & DAG cycle validation (ValidateDefinition, ValidateTemplate)
│   ├── store.go                # Store, InstanceStore, DefinitionStore, TemplateStore interfaces
│   └── errors.go               # Sentinel errors
├── store/yaafdb/          # Persistence adapter backed by yaaf-common/database.IDatabase
├── tasks/                 # Predefined, ready-to-use task packages (1 subfolder per task + README.md)
│   ├── tasks.go                # RegisterAll(reg) / MustRegisterAll(reg) + task name constants
│   ├── http/                   # "http.request" — HTTP/REST client task
│   ├── smtp/                   # "smtp.send" — SMTP email task
│   ├── messaging/              # "mq.publish" — Message bus publish/push task (IMessageBus)
│   ├── database/               # "db.query" — SQL query/exec task (IDatabase / Postgres / SQLite)
│   ├── cache/                  # "cache.op" — Key-value & hash cache task (IDataCache)
│   ├── ai/                     # "ai.prompt" — LLM prompt task (OpenAI, Gemini, Anthropic, Ollama)
│   ├── jsonmap/                # "json.map" — JSON field mapper/reshaper
│   ├── template/               # "template.render" — Go text/html template renderer
│   └── notify/                 # "notify.webhook", "notify.slack", "notify.teams"
└── examples/              # Runnable examples (sequential, parallel, complex)
```

---

## 2. Core Architectural Principles

1. **Decoupled Steps & Workflow-Level Wiring**:
   * `model.StepDefinition` has **no** `Next`, `Prev`, or `Branches` fields. Steps are unaware of other steps.
   * All routing is defined in `WorkflowDefinition.Transitions` (`From`, `To`, `Condition`, `IsDefault`) and orchestrated by `workflow.Engine`.
   * Workflows must be acyclic (DAG); `ValidateDefinition` rejects cycles, self-loops, unknown step IDs, and ambiguous unconditional transitions on non-`FORK` steps.
2. **Host-Managed Database Injection**:
   * There is **no** custom `MemoryStore`. Persistence is always through `store/yaafdb.Store` wrapping the host application's `yaaf-common/database.IDatabase`.
   * The host owns the `IDatabase` lifecycle (creation, connection pool, `Close()`). For unit tests, use `database.NewInMemoryDatabase()`.
3. **JSON In / JSON Out Pipeline**:
   * Every `TaskFunc` has signature `func(ctx context.Context, input json.RawMessage) (json.RawMessage, error)`.
   * Use `workflow.TypedTask[In, Out](fn)` to wrap strongly-typed Go functions without manual JSON boilerplate.
   * On `FORK` → `JOIN`, each branch runs concurrently with the fork's input JSON. At `JOIN`, outputs are aggregated into a JSON object keyed by the **arriving step ID** of each branch (e.g. `{"charge": {...}, "reserve": {...}}`).
4. **Read-Only `Config` (`config.XXX`) vs. Shared Mutable `Context` (`ctx.XXX`)**:
   * **Read-Only Global Config (`WorkflowDefinition.Config` `[]entity.Tuple[string, string]`) & Step Config (`StepDefinition.Config` `entity.Json`)**: Defined in the workflow blueprint. Global config is an ordered list of string key-value tuples only read by steps via `config.XXX` placeholders/expressions or `workflow.GetWorkflowConfig` / `workflow.GetConfig*` (`GetConfig`, `GetConfigString`, `GetConfigInt`, `GetConfigFloat`, `GetConfigBool`, `ConfigFromContext`). **Step-level config overrides global config** for the same key.
   * **Shared Mutable Workflow Context (`WorkflowDefinition.Context` → `GlobalContext`, persisted on `WorkflowInstance.Context`)**: Seeded from `WorkflowDefinition.Context` at run start; thread-safe mutable key/value map shared across all steps (including parallel branches) where tasks can read, modify, or add attributes via `workflow.SetVar`, `GetVar*`, `DeleteVar`, declaratively via `workflow.WithSetContext(key, "$.path.in.output")`, or via `ctx.XXX` placeholders/expressions.
5. **Entity Change Triggers (`ENTITY_CHANGE`)**:
   * Inject the same `messaging.IMessageBus` passed to `postgresql.NewPostgresDatabaseWithMessageBus(uri, bus)` into `workflow.NewEngine(reg, workflow.WithDatabase(db), workflow.WithMessageBus(bus))` and call `engine.StartTriggerListener(ctx)`.
   * Subscribes to `ENTITY-{table}-{key}` notifications (`MsgOpCode`: `1`=AddEntity/`"create"`, `2`=UpdateEntity/`"update"`, `3`=DeleteEntity/`"delete"`, `MsgAddressee`: entity type name, `MsgSessionId`: entity ID, `MsgPayload`: entity JSON), evaluates `entityName`, `table`, `shardKey`, `events`, and `filter`, and starts matching workflows with `ctx.triggerAction`, `ctx.triggerEntity`, `ctx.triggerTable`, `ctx.triggerEntityId`, and `ctx.triggerShardKey` injected.
6. **Time Triggers (`TIME` Built-In Scheduler)**:
   * Call `engine.StartScheduler(ctx)` (and `defer engine.StopScheduler()`) to evaluate `TIME`-triggered workflows in either `scheduleMode: "cron"` (5-field cron + `@daily`/`@hourly` descriptors + IANA `timezone`) or `scheduleMode: "interval"` (`intervalSec`), using `workflow.WithDataCache(cache)` for multi-replica slot deduplication (`SetRawNX`).
   * Passes `sampleInput`/`input` JSON as the workflow input and injects `ctx.triggerType`, `ctx.scheduleMode`, `ctx.scheduledAt`, and `ctx.timezone`. Use `workflow.ParseCronSchedule` to validate cron expressions directly.

---

## 3. Quick-Start Usage Pattern

```go
// 1. Wrap host's yaaf-common IDatabase (use database.NewInMemoryDatabase() for tests)
wfStore, err := yaafdb.NewStore(db)
if err != nil {
    return err
}
if err := wfStore.InitDDL(ctx); err != nil { // call once at startup
    return err
}

// 2. Register predefined and/or custom tasks & conditions
reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg)
reg.MustRegister("order.validate", workflow.TypedTask(validateOrder))
reg.MustRegisterCondition("isVIP", workflow.TypedCondition(func(_ context.Context, o Order) (bool, error) {
    return o.Tier == "vip", nil
}))

// 3. Build a workflow programmatically (or load from JSON via workflow.FromJSON / LoadFromFile)
def, err := workflow.NewBuilder("order-flow", "Order Flow").
    Version("1.0").
    Config("warehouse", "US-EAST-1").
    AddInitial("start", model.TriggerTypeCodes.MANUAL).
    AddTask("validate", "order.validate",
        workflow.WithTimeout(5*time.Second),
        workflow.WithRetry(2, 200*time.Millisecond),
        workflow.WithSetContext("orderId", "$.orderId"),
    ).
    AddFork("fulfillment-fork").
    AddTask("charge", tasks.TaskHTTP,
        workflow.WithHttpConfig(model.HttpTaskConfig{
            Verb:              model.HttpVerbs.POST,
            Endpoint:          "https://payments.example.com/charge",
            FailOnErrorStatus: true,
        }),
    ).
    AddTask("notify", tasks.TaskSlack,
        workflow.WithConfig(notify.ConfigURL, "https://hooks.slack.com/services/..."),
        workflow.WithConfig(notify.ConfigMessage, "Order received"),
    ).
    AddJoin("fulfillment-join").
    AddFinal("end").
    Connect("start", "validate").
    ConnectWhen("validate", "fulfillment-fork", "amount > 0").
    ConnectDefault("validate", "end").
    Connect("fulfillment-fork", "charge").
    Connect("fulfillment-fork", "notify").
    Connect("charge", "fulfillment-join").
    Connect("notify", "fulfillment-join").
    Connect("fulfillment-join", "end").
    Build()

// 4. Create engine with main database (optional WithInstanceDatabase / WithTaskDatabase fall back to db)
engine, err := workflow.NewEngine(reg, workflow.WithDatabase(db))
inst, err := engine.Run(ctx, def, json.RawMessage(`{"orderId":"ORD-1","amount":99.5,"tier":"vip"}`))
// Or async: id, err := engine.Start(ctx, def, input); engine.Cancel(id)
```

---

## 4. Step-Level Execution Options

Every step supports these options (in `model.StepDefinition` JSON and `workflow.StepOption` builders):

* `workflow.WithStepName(name)` — display name.
* `workflow.WithConfig(key, val)` / `workflow.WithConfigs(entity.Json)` — step-level config variables.
* `workflow.WithDelay(d)` (`delayMs`) — context-aware delay before executing the step.
* `workflow.WithTimeout(d)` (`timeoutMs`) — per-attempt timeout via `context.WithTimeout`.
* `workflow.WithRetry(maxRetries, retryDelay)` (`maxRetries`, `retryDelayMs`) — retries on error (skipped if parent workflow context is canceled); attempts recorded in `StepInstance.RetryCount`.
* `workflow.WithSetContext(key, val)` (`setContext`) — writes to `GlobalContext` after step success (`"$"` = full output, `"$.a.b"` = dot-path into output JSON, anything else = literal).

---

## 5. Conditional Routing Syntax

`Transition.Condition` is evaluated in this order:
1. If a `ConditionFunc` with that exact name is registered in `TaskRegistry`, it is invoked.
2. Otherwise, it is evaluated as a built-in JSON expression against the current step's output:
   * Comparisons: `<dot.path> <op> <literal>` where `<op>` is `==`, `!=`, `>`, `>=`, `<`, `<=` and `<literal>` is a number, `'string'` / `"string"`, `true`, `false`, or `null` (e.g. `amount > 1000`, `status == 'approved'`, `order.items.count >= 2`).
   * Bare booleans: `active`, `!blocked`.
3. If no conditional transition matches, the transition with `IsDefault: true` (`ConnectDefault`) is taken.

---

## 6. Predefined Tasks Reference

Register all built-in tasks via `tasks.MustRegisterAll(reg)`. See each subfolder's `README.md` for full configuration tables and schemas:

| Task Name | Package | Purpose | Guide |
| --- | --- | --- | --- |
| `http.request` | `tasks/http` (`httptask`) | Invoke HTTP/REST endpoints with method, endpoint, body, headers | `tasks/http/README.md` |
| `smtp.send` | `tasks/smtp` (`smtptask`) | Send plain-text/HTML emails via SMTP (TLS/STARTTLS, CC, BCC) | `tasks/smtp/README.md` |
| `json.map` | `tasks/jsonmap` (`jsonmap`) | Reshape/map JSON using `$.`, `ctx.`, `config.`, and literals | `tasks/jsonmap/README.md` |
| `template.render` | `tasks/template` (`templatetask`) | Render Go `text/template` or `html/template` from Input/Context/Config | `tasks/template/README.md` |
| `notify.webhook` | `tasks/notify` (`notify`) | POST JSON payloads to generic webhooks | `tasks/notify/README.md` |
| `notify.slack` | `tasks/notify` (`notify`) | Post messages/blocks to Slack Incoming Webhooks | `tasks/notify/README.md` |
| `notify.teams` | `tasks/notify` (`notify`) | Post MessageCards to Microsoft Teams Incoming Webhooks | `tasks/notify/README.md` |

---

## 7. Conventions When Contributing to This Repository

* **`model/` package**:
  * Place **one type per file** with PascalCase filenames (`WorkflowDefinition.go`, `StepInstance.go`).
  * Persistent entities must embed `entity.BaseEntityEx`, declare `// @Entity: <table_name>`, implement `TABLE()` and `NAME()`, and provide `New<Type>() Entity`.
  * Non-persistent structs must declare `// @Data`; enums must follow the `// @Enum` + `// @EnumValuesFor: <Type>` pattern.
  * Keep `// region ...` / `// endregion` markers and inline field comments (used for code generation and docs).
* **Logging**: Always use `github.com/go-yaaf/yaaf-common/logger` (`logger.Info`, `logger.Warn`, `logger.Error`, `logger.Debug`).
* **New Predefined Tasks**: Place each new task in its own subfolder `tasks/<name>/` with `<name>.go`, `<name>_test.go`, and `README.md`, and register it in `tasks/tasks.go`. Avoid adding third-party dependencies unless strictly necessary.
* **Verification**: Before finishing any change, always run:
  ```bash
  go test -race ./... && go vet ./... && go build ./examples/...
  ```

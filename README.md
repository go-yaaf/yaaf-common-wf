# yaaf-common-wf

Lightweight Go workflow engine and reusable Gin / `yaaf-common-net/web` workflow server library for the [go-yaaf](https://github.com/go-yaaf) ecosystem.

## Documentation

* **[Workflow Engine Guide (`workflow/README.md`)](workflow/README.md)** — `NewEngine` and the 3 `IDatabase` options (`WithDatabase`, `WithInstanceDatabase`, `WithTaskDatabase`), task registry & built-in tasks, `WorkflowBuilder`, `config.XXX` vs `ctx.XXX`, placeholders, conditions, `ENTITY_CHANGE` & `TIME` triggers, and interactive debugging.
* **[Workflow Server Guide (`server/README.md`)](server/README.md)** — `WorkflowServer`, `Config`, hosting inside a `yaaf-common-net/web` or Gin container with `NewListOfWorkflowRestEndPoints`, standalone `RestServer` + static UI hosting, template embedding/seeding, and the complete REST API reference.

### Examples & Designer

* [examples/server](examples/server/README.md) — Minimal standalone host server container wrapping `server/` with embedded `templates/`, Docker/Cloud Run build scripts, and Firebase Hosting config.
* [examples/ui](examples/ui/README.md) — Angular 21 + PrimeNG 21 + `@foblex/flow` visual workflow designer with a dedicated Node.js `http-proxy-middleware` backend.
* [examples/synopsis](examples/synopsis/README.md) — Interactive cybersecurity attack kill-chain visualization powered by a parallel fork/join workflow.
* [examples/sequential](examples/sequential/main.go), [examples/parallel](examples/parallel/main.go), [examples/complex](examples/complex/main.go) — Standalone Go engine demos.

## Package Layout

| Package | Description |
| --- | --- |
| `model/` | Domain entities & DTOs (`WorkflowDefinition`, `WorkflowInstance`, `WorkflowTemplate`, `StepDefinition`, `Transition`, task configs, debug snapshots). |
| `workflow/` | Core engine, internal DB store, fluent builder, validator, condition evaluator, placeholder resolver, JSON codecs, `ENTITY_CHANGE` listener, `TIME` scheduler, and debugger. |
| `tasks/` | 11 built-in tasks (`http.request`, `smtp.send`, `mq.publish`, `db.query`, `cache.op`, `ai.prompt`, `json.map`, `template.render`, `notify.webhook`, `notify.slack`, `notify.teams`). |
| `server/` | Reusable `WorkflowServer`, `WorkflowService`, seeding helpers, standalone Gin `RestServer`, and `yaaf-common-net/web` REST endpoints (`NewListOfWorkflowRestEndPoints`). |
| `store/yaafdb/` | Standalone `yaaf-common` `IDatabase`-backed `Store` adapter. |

## Installation

```bash
go get github.com/go-yaaf/yaaf-common-wf
```

## Quick Start — Workflow Engine

```go
db, err := database.NewInMemoryDatabase()
if err != nil {
	log.Fatal(err)
}
defer db.Close()

reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg)
reg.MustRegister("order.validate", workflow.TypedTask(validateOrder))

engine, err := workflow.NewEngine(
	reg,
	workflow.WithDatabase(db),
	// Optional dedicated databases (both fall back to db when omitted or nil):
	// workflow.WithInstanceDatabase(instDB),
	// workflow.WithTaskDatabase(taskDB),
)
if err != nil {
	log.Fatal(err)
}

def, err := workflow.NewBuilder("order-processing", "Order Processing").
	Version("1.0").
	AddInitial("start", model.TriggerTypeCodes.MANUAL).
	AddTask("validate", "order.validate").
	AddFinal("end").
	Chain("start", "validate", "end").
	Build()
if err != nil {
	log.Fatal(err)
}

inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order_id":"ORD-1","amount":49.99}`))
```

See [workflow/README.md](workflow/README.md) for full details on fork/join branches, conditions, triggers, and debugging.

## Quick Start — Hosting the Workflow Server (Gin / `yaaf-common-net/web`)

```go
wfSrv, err := wfserver.NewWorkflowServer(wfserver.Config{
	Database:              db,
	InstanceDatabase:      instDB, // optional; falls back to db
	TaskDatabase:          taskDB, // optional; falls back to db
	MessageBus:            bus,
	TemplateFS:            embeddedTemplateFS,
	SeedWorkflows:         true,
	SeedTemplates:         true,
	EnableScheduler:       true,
	EnableTriggerListener: true,
})
if err != nil {
	log.Fatal(err)
}
defer wfSrv.Close(context.Background())

// Mount directly into a yaaf-common-net/web container:
webServer := web.NewWebServer().
	AddRESTEndpoints(wfserver.NewListOfWorkflowRestEndPoints(wfSrv.Service())...)

// Or mount onto any raw *gin.Engine / *gin.RouterGroup:
// wfserver.RegisterEndpoints(ginRouter, wfserver.NewListOfWorkflowRestEndPoints(wfSrv.Service())...)
```

See [server/README.md](server/README.md) for all config fields, endpoint options, auth skip flags, and REST routes.

## Running Tests

```bash
go test -race -count=1 ./...
go vet ./...
```

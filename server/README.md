# Workflow Server Guide (`server`)

`github.com/go-yaaf/yaaf-common-wf/server` packages the complete workflow REST server, service layer, seeding utilities, and Gin / `yaaf-common-net/web` endpoints as a reusable library.

Host applications only need to supply configuration, database/bus/cache handles (or URIs), an optional embedded `templates/` folder, and mount the returned `web.RestEndpoint` slice into their existing web container.

> Looking for engine internals (builder, conditions, triggers, debugger)? See the [Workflow Engine Guide](../workflow/README.md).  
> Back to the [main README](../README.md).

---

## Table of Contents

1. [Architecture](#1-architecture)
2. [Configuration (`Config`) & Adapter Helpers](#2-configuration-config--adapter-helpers)
3. [Creating `WorkflowServer`](#3-creating-workflowserver)
4. [Hosting in a `yaaf-common-net/web` Container](#4-hosting-in-a-yaaf-common-netweb-container)
5. [Hosting in a Raw Gin Application](#5-hosting-in-a-raw-gin-application)
6. [Hosting Standalone (`RestServer` + Static UI)](#6-hosting-standalone-restserver--static-ui)
7. [Endpoint Options & Auth Flags](#7-endpoint-options--auth-flags)
8. [Templates Seeding & Logo Images](#8-templates-seeding--logo-images)
9. [Complete REST API Reference](#9-complete-rest-api-reference)
10. [`WorkflowService` Programmatic API](#10-workflowservice-programmatic-api)
11. [Minimal Host Example](#11-minimal-host-example)

---

## 1. Architecture

| File | Responsibility |
| --- | --- |
| `workflow_server.go` | `WorkflowServer` lifecycle wrapper (engine, registry, adapters, seeding, listeners, graceful `Close`). |
| `config.go` | `Config`, `InitDatabase`, `InitDataCache`, `InitMessageBus`, and `RedactURI`. |
| `service.go` | `WorkflowService` business logic (CRUD, validation, run/start/cancel, debug sessions, task catalog, template images). |
| `seed.go` | `SeedSampleWorkflows`, `SeedTemplatesFromFS`, and `LoadTemplateImageFromFS`. |
| `endpoints.go` | `NewListOfWorkflowRestEndPoints`, `RegisterEndpoints`, `EndpointOption`, `DefaultAPIBasePath` (`/api/v1`). |
| `endpoint_*.go` | `web.RestEndpoint` implementations for `tasks`, `workflows`, `templates`, `instances`, `debug`, and `health`. |
| `rest_server.go` | Standalone Gin `RestServer` with CORS, `no-store`, panic recovery, and `MountStaticUI`. |

---

## 2. Configuration (`Config`) & Adapter Helpers

For each infrastructure dependency, you can pass **either** a concrete `yaaf-common` instance (caller owns lifecycle and `Close()`) **or** a URI string (`NewWorkflowServer` opens and closes it automatically).

| Field | Type | Description |
| --- | --- | --- |
| `Database` | `database.IDatabase` | Main workflow DB (definitions & templates; fallback for instances & tasks). |
| `DatabaseURI` | `string` | `postgresql://...`, `postgres://...`, `memory`, or `""` (in-memory). |
| `InstanceDatabase` | `database.IDatabase` | Optional dedicated DB for workflow instances (`wf_inst`). Falls back to main DB. |
| `InstanceDatabaseURI` | `string` | Optional URI for `InstanceDatabase`. |
| `TaskDatabase` | `database.IDatabase` | Optional dedicated DB for `db.query` tasks. Falls back to main DB. |
| `TaskDatabaseURI` | `string` | Optional URI for `TaskDatabase`. |
| `MessageBus` | `messaging.IMessageBus` | Optional inbound bus for `ENTITY_CHANGE` triggers. Defaults to `TaskMessageBus`, or an in-memory bus when `EnableTriggerListener` is `true`. |
| `TaskMessageBus` | `messaging.IMessageBus` | Optional bus for `mq.publish` tasks (enables `mq.publish` in catalog). |
| `MessagingURI` | `string` | `redis://...`, `rediss://...`, or `memory`. |
| `TaskDataCache` | `database.IDataCache` | Optional cache for `cache.op` tasks (enables `cache.op` in catalog) and `TIME` scheduler dedup. |
| `DataCacheURI` | `string` | `redis://...`, `rediss://...`, or `memory`. |
| `ShardKey` | `string` | Optional shard/tenant key passed to `workflow.WithShardKey` and `workflow.WithTriggerShardKey`. |
| `SeedWorkflows` | `bool` | Idempotently seeds starter sample workflows (`sample-greeting`, `sample-order`). |
| `SeedTemplates` | `bool` | Idempotently seeds `TemplateFS` JSON files matching `<TemplateDir>/*.json`. |
| `TemplateFS` | `fs.FS` | Optional embedded/virtual filesystem holding template JSON and logo images. |
| `TemplateDir` | `string` | Subdirectory inside `TemplateFS` (default: `"templates"`). |
| `EnableScheduler` | `bool` | Starts the built-in `TIME` trigger scheduler. |
| `EnableTriggerListener` | `bool` | Starts the `ENTITY_CHANGE` message bus listener. |
| `ExtraTasks` | `func(*workflow.TaskRegistry) error` | Optional hook to register host-specific tasks/conditions before seeding & starting. |

### Helper Functions

* `InitDatabase(uri string, bus messaging.IMessageBus) (database.IDatabase, error)` — opens in-memory or PostgreSQL DB (uses `postgresql.NewPostgresDatabaseWithMessageBus` when `bus != nil`).
* `InitDataCache(uri string) (database.IDataCache, error)` — opens in-memory or Redis `IDataCache`.
* `InitMessageBus(uri string) (messaging.IMessageBus, error)` — opens in-memory or Redis `IMessageBus`.
* `RedactURI(raw string) string` — masks credentials before logging connection URIs.

---

## 3. Creating `WorkflowServer`

```go
wfSrv, err := wfserver.NewWorkflowServer(wfserver.Config{
	Database:              mainDB,
	InstanceDatabase:      instDB, // optional; falls back to mainDB
	TaskDatabase:          taskDB, // optional; falls back to mainDB
	MessageBus:            bus,
	TaskMessageBus:        taskBus,
	TaskDataCache:         cache,
	ShardKey:              "tenant-a",
	TemplateFS:            embeddedTemplateFS,
	TemplateDir:           "templates",
	SeedWorkflows:         true,
	SeedTemplates:         true,
	EnableScheduler:       true,
	EnableTriggerListener: true,
	ExtraTasks: func(reg *workflow.TaskRegistry) error {
		reg.MustRegister("billing.invoice", myInvoiceTask)
		return nil
	},
})
if err != nil {
	return err
}
defer func() { _ = wfSrv.Close(context.Background()) }()
```

Accessors on `*WorkflowServer`:
* `wfSrv.Service() *WorkflowService`
* `wfSrv.Engine() *workflow.Engine`
* `wfSrv.Registry() *workflow.TaskRegistry`
* `wfSrv.Database() database.IDatabase`
* `wfSrv.MessageBus() messaging.IMessageBus`
* `wfSrv.Endpoints(opts ...EndpointOption) []web.RestEndpoint`
* `wfSrv.Close(ctx context.Context) error` — stops scheduler & trigger listeners, cancels running workflows/debuggers, and closes **only** adapters created internally by `NewWorkflowServer` (externally injected instances stay owned by the caller).

---

## 4. Hosting in a `yaaf-common-net/web` Container

`NewListOfWorkflowRestEndPoints` returns `[]web.RestEndpoint` containing the 5 workflow resource groups (`tasks`, `workflows`, `templates`, `instances`, `debug`). `/health` is intentionally excluded so it never collides with your container's own health endpoint.

```go
package main

import (
	"context"
	"embed"

	"github.com/go-yaaf/yaaf-common-net/web"
	wfserver "github.com/go-yaaf/yaaf-common-wf/server"
)

//go:embed templates/*.json templates/*.png
var templatesFS embed.FS

func main() {
	wfSrv, err := wfserver.NewWorkflowServer(wfserver.Config{
		DatabaseURI:           "postgresql://user:pass@localhost:5432/app",
		InstanceDatabaseURI:   "postgresql://user:pass@localhost:5432/wf_instances",
		TemplateFS:            templatesFS,
		SeedTemplates:         true,
		EnableScheduler:       true,
		EnableTriggerListener: true,
	})
	if err != nil {
		panic(err)
	}
	defer func() { _ = wfSrv.Close(context.Background()) }()

	webServer := web.NewWebServer().
		WithAppName("my-app").
		AddRESTEndpoints(
			wfserver.NewListOfWorkflowRestEndPoints(wfSrv.Service())...,
		)
	// Add your own host endpoints alongside workflow endpoints:
	// webServer.AddRESTEndpoints(myOtherEndpoints...)

	if err := webServer.Start(8080); err != nil {
		panic(err)
	}
}
```

---

## 5. Hosting in a Raw Gin Application

Use `RegisterEndpoints` to mount the endpoints onto any `*gin.Engine` or `*gin.RouterGroup`:

```go
router := gin.Default()

wfserver.RegisterEndpoints(
	router,
	wfserver.NewListOfWorkflowRestEndPoints(
		wfSrv.Service(),
		wfserver.WithBasePath("/api/v1"),
	)...,
)
```

---

## 6. Hosting Standalone (`RestServer` + Static UI)

`NewRestServer()` creates a standalone Gin server with CORS (`Access-Control-Allow-Origin: *`), `Cache-Control: no-store`, JSON panic recovery, and optional SPA hosting:

```go
restSrv := wfserver.NewRestServer().
	AddRESTEndpoints(wfserver.NewHealthEndpoint()).
	AddRESTEndpoints(wfserver.NewListOfWorkflowRestEndPoints(wfSrv.Service())...).
	MountStaticUI("examples/ui/dist/yaaf-wf-ui/browser")

if err := restSrv.Start(8080); err != nil {
	log.Fatal(err)
}
```

`MountStaticUI` serves static files at `/` and falls back unknown non-API `GET`/`HEAD` paths to `index.html`. Unknown routes under `/api/v1` and `/health` return `404`.

---

## 7. Endpoint Options & Auth Flags

Pass `EndpointOption`s to `NewListOfWorkflowRestEndPoints`, `wfSrv.Endpoints`, or any individual `New*Endpoint` constructor:

| Option | Default | Effect |
| --- | --- | --- |
| `WithBasePath(path)` | `"/api/v1"` | Overrides the URL prefix for all workflow endpoint groups. |
| `WithSkipValidation(skip)` | `0` | Sets `web.RestEntry.Skip` flags (e.g. `web.APIKEY \| web.TOKEN`) for `yaaf-common-net/web` auth middleware. |
| `WithRole(role)` | `0` | Sets `web.RestEntry.Role` guard flags for `yaaf-common-net/web`. |

Notes:
* `NewHealthEndpoint()` defaults `Skip` to `web.APIKEY | web.TOKEN` when `WithSkipValidation` is not provided.
* `GET /api/v1/templates/:id/image` defaults `Skip` to `web.APIKEY | web.TOKEN` when `WithSkipValidation` is not provided so browser `<img>` tags load cleanly in authenticated `web.Server` containers.

---

## 8. Templates Seeding & Logo Images

Host containers keep their own `templates/` directory containing paired `<template-id>.json` and logo files (`.png`, `.svg`, `.jpg`, `.jpeg`, `.webp`):

```go
//go:embed templates/*.json templates/*.png
var embeddedTemplateFS embed.FS
```

Pass `TemplateFS: embeddedTemplateFS` (and optional `TemplateDir: "templates"`) into `wfserver.Config` or directly to `NewWorkflowService(..., wfserver.WithTemplateFS(embeddedTemplateFS, "templates"))`:
* `SeedTemplatesFromFS(ctx, svc, fsys, "templates/*.json")` loads templates idempotently (skips IDs that already exist).
* `svc.LoadTemplateImage(id)` / `GET /api/v1/templates/:id/image` serves the matching image with the proper `Content-Type`.

---

## 9. Complete REST API Reference

All workflow endpoints return `yaaf-common/rest` response envelopes (`EntityResponse`, `EntitiesResponse`, `ActionResponse`, or `BaseRestResponse` on errors).

### Health (`NewHealthEndpoint`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/health` | Service health and version (`ActionResponse`) |

### Task Catalog (`NewTasksEndpoint`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/tasks` | Returns `TaskCatalog` (available tasks filtered by injected dependencies + enum codes) |

### Workflows (`NewWorkflowsEndpoint`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/workflows` | List definitions (`?search=&page=1&size=100`) |
| `POST` | `/api/v1/workflows` | Create and validate a workflow definition (`201`) |
| `POST` | `/api/v1/workflows/validate` | Validate a draft definition without saving |
| `GET` | `/api/v1/workflows/:id` | Get a workflow definition by ID |
| `PUT` | `/api/v1/workflows/:id` | Update a workflow definition |
| `DELETE` | `/api/v1/workflows/:id` | Delete a workflow definition |
| `POST` | `/api/v1/workflows/:id/run` | Run synchronously and return `WorkflowInstance` |
| `POST` | `/api/v1/workflows/:id/start` | Start asynchronously (`202`, returns instance ID) |
| `POST` | `/api/v1/workflows/:id/debug` | Start a step-by-step debug session (accepts raw input JSON or `StartDebugRequest`) |

### Templates (`NewTemplatesEndpoint`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/templates` | List templates (`?category=&vendor=&search=&page=1&size=100`) |
| `POST` | `/api/v1/templates` | Create a workflow template (`201`) |
| `GET` | `/api/v1/templates/:id` | Get a workflow template by ID |
| `GET` | `/api/v1/templates/:id/image` | Serve the matching image from `TemplateFS` |
| `PUT` | `/api/v1/templates/:id` | Update a workflow template |
| `DELETE` | `/api/v1/templates/:id` | Delete a workflow template |

### Instances (`NewInstancesEndpoint`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/instances` | List instances (`?workflowId=&status=&page=1&size=100`) |
| `GET` | `/api/v1/instances/:id` | Get instance details with step history and context |
| `POST` | `/api/v1/instances/:id/cancel` | Cancel a running workflow instance (`409` if not running) |
| `DELETE` | `/api/v1/instances/:id` | Delete a workflow instance record |

### Interactive Debugger (`NewDebugEndpoint`)

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/v1/debug` | Start debug session for a `workflowId` or unsaved draft `definition` |
| `GET` | `/api/v1/debug` | List active/recent debug sessions (`?page=1&size=100`) |
| `GET` | `/api/v1/debug/:id` | Get current `DebugSnapshot` |
| `POST` | `/api/v1/debug/:id/step` | Execute next paused step (optional `workflow.DebugStepInput` body) |
| `POST` | `/api/v1/debug/:id/continue` | Resume until next breakpoint or completion |
| `PUT` | `/api/v1/debug/:id/breakpoints` | Replace breakpoints (`{"breakpoints":["step1"]}`) |
| `DELETE` | `/api/v1/debug/:id` | Abort and remove a debug session |

---

## 10. `WorkflowService` Programmatic API

* **Definitions**: `ListDefinitions`, `GetDefinition`, `CreateDefinition`, `UpdateDefinition`, `DeleteDefinition`, `ValidateDefinition`
* **Templates**: `ListTemplates`, `GetTemplate`, `CreateTemplate`, `UpdateTemplate`, `DeleteTemplate`, `LoadTemplateImage`
* **Execution & Instances**: `RunWorkflow`, `StartWorkflow`, `ListInstances`, `GetInstance`, `CancelInstance`, `DeleteInstance`
* **Debugging**: `StartDebug`, `ListDebugSessions`, `GetDebugSession`, `StepDebugSession`, `ContinueDebugSession`, `UpdateDebugBreakpoints`, `StopDebugSession`
* **Catalog**: `GetCatalog`

---

## 11. Minimal Host Example

See [examples/server](../examples/server/README.md) for a complete runnable server container containing only:
* `main.go` — CLI flags & graceful shutdown
* `config.go` — environment variable loading (`DATABASE_URI`, `INSTANCE_DATABASE_URI`, `TASK_DATABASE_URI`, `DATACACHE_URI`, `MESSAGING_URI`, `PORT`, `UI_DIR`)
* `application.go` — embeds `templates/` and wires `server.NewWorkflowServer` + `server.NewRestServer`
* `templates/` — workflow template JSON files and vendor logo images

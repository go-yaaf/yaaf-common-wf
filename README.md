# yaaf-common-wf

Lightweight Go workflow engine library for the [go-yaaf](https://github.com/go-yaaf) ecosystem.

## Features

* **Decoupled Steps & Workflow-Level Wiring**: Steps are a flat list of independent `StepDefinition`s unaware of predecessors or successors. All routing (sequential, fork/join, and conditional transitions) is managed at the workflow level via `Transition`s and orchestrated by the workflow engine controller.
* **Sequential, Parallel (Fork/Join) & Conditional Routes**: Supports `INITIAL`, `TASK`, `FORK`, `JOIN`, and `FINAL` steps. Conditional transitions on any connector support both built-in JSON field expressions (e.g. `amount > 1000`, `tier == 'vip'`) and registered Go `ConditionFunc` predicates.
* **JSON Input / Output Pipeline**: Each step receives JSON input and produces JSON output. Includes `TypedTask[In, Out]` and `TypedCondition[In]` for strongly-typed Go functions.
* **Programmatic Workflow Builder & JSON Codec**: Fluent `NewBuilder` API (`AddInitial`, `AddTask`, `AddFork`, `AddJoin`, `AddFinal`, `Connect`, `ConnectWhen`, `ConnectDefault`, `Chain`) plus `ToJSON`, `FromJSON`, `SaveToFile`, and `LoadFromFile` with DAG cycle validation.
* **Instance Tracking & Logging**: Tracks every `WorkflowInstance` and per-step `StepInstance` (`BaseEntityEx` entities in `model/`) and logs lifecycle events via `github.com/go-yaaf/yaaf-common/logger`.
* **yaaf-common Persistence**: Uses `store/yaafdb` backed directly by the host's `yaaf-common/database.IDatabase`.

## Installation

```bash
go get github.com/go-yaaf/yaaf-common-wf
```

## Quick Start

```go
// 1. Host creates and manages the yaaf-common IDatabase.
db, err := database.NewInMemoryDatabase()
if err != nil {
	log.Fatal(err)
}
defer db.Close()

store, err := yaafdb.NewStore(db)
_ = store.InitDDL()

// 2. Register Go task functions (and optional Go condition predicates).
reg := workflow.NewTaskRegistry()
reg.MustRegister("order.validate", workflow.TypedTask(validateOrder))
reg.MustRegister("order.review", workflow.TypedTask(reviewOrder))
reg.MustRegister("payment.charge", workflow.TypedTask(chargePayment))
reg.MustRegister("inventory.reserve", workflow.TypedTask(reserveInventory))
reg.MustRegister("order.notify", workflow.TypedTask(notifyCustomer))

// 3. Define independent steps and wire them at the workflow level.
def, err := workflow.NewBuilder("order-processing", "Order Processing").
	Version("1.0").
	AddInitial("start", model.TriggerTypeCodes.MANUAL).
	AddTask("validate", "order.validate").
	AddTask("review", "order.review").
	AddFork("fulfillment-fork").
	AddTask("charge", "payment.charge").
	AddTask("reserve", "inventory.reserve").
	AddJoin("fulfillment-join").
	AddTask("notify", "order.notify").
	AddFinal("end").
	Connect("start", "validate").
	ConnectWhen("validate", "review", "amount > 1000").
	ConnectDefault("validate", "fulfillment-fork").
	Connect("review", "fulfillment-fork").
	Connect("fulfillment-fork", "charge").
	Connect("fulfillment-fork", "reserve").
	Connect("charge", "fulfillment-join").
	Connect("reserve", "fulfillment-join").
	Chain("fulfillment-join", "notify", "end").
	Build()

// 4. Inject the store into the engine and run.
engine, err := workflow.NewEngine(reg, store)
inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order_id":"ORD-1","amount":49.99}`))
```

## Running Tests

```bash
go test -v -race ./...
```

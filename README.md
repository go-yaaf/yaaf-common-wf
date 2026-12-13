# yaaf-common-wf

Lightweight Go workflow engine library for the [go-yaaf](https://github.com/go-yaaf) ecosystem.

## Features

* **Sequential & Parallel (Fork/Join) Execution**: Run steps sequentially or fan out across concurrent branches and join their JSON outputs for the next step.
* **JSON Input / Output Pipeline**: Each step receives JSON input from the previous step and returns JSON output. Includes `TypedTask[In, Out]` for strongly-typed Go functions and methods.
* **Programmatic Workflow Builder**: Fluent `NewBuilder` / `Branch` API with built-in structural validation.
* **JSON Save / Load**: Serialize and deserialize workflow definitions via `ToJSON`, `FromJSON`, `SaveToFile`, and `LoadFromFile`.
* **Instance Tracking & Structured Logging**: Tracks every `WorkflowInstance` and per-step `StepInstance` (status, input, output, error, timestamps, duration) and logs lifecycle events via `github.com/go-yaaf/yaaf-common/logger`.
* **yaaf-common Persistence**: Uses `store/yaafdb` backed directly by the host's `yaaf-common/database.IDatabase`.

## Installation

```bash
go get github.com/go-yaaf/yaaf-common-wf
```

## Quick Start

```go
// 1. Host creates and manages the yaaf-common IDatabase (e.g. Postgres or InMemoryDatabase for tests).
db, err := database.NewInMemoryDatabase()
if err != nil {
	log.Fatal(err)
}
defer db.Close()

// 2. Wrap the host's IDatabase in yaafdb.Store and initialize DDL (once at startup).
store, err := yaafdb.NewStore(db)
if err != nil {
	log.Fatal(err)
}
_ = store.InitDDL()

// 3. Register Go task functions.
reg := workflow.NewTaskRegistry()
reg.MustRegister("order.validate", workflow.TypedTask(validateOrder))
reg.MustRegister("payment.charge", workflow.TypedTask(chargePayment))
reg.MustRegister("inventory.reserve", workflow.TypedTask(reserveInventory))
reg.MustRegister("order.notify", workflow.TypedTask(notifyCustomer))

// 4. Build a workflow definition (or load one from JSON).
def, err := workflow.NewBuilder("order-processing", "Order Processing").
	Version("1.0").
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

// 5. Inject the store into the engine and run.
engine, err := workflow.NewEngine(reg, store)
inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order_id":"ORD-1","amount":49.99}`))
```

## Running Tests

```bash
go test -v -race ./...
```

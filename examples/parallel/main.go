package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

type Order struct {
	OrderID string  `json:"order_id"`
	Amount  float64 `json:"amount"`
}

type PaymentResult struct {
	ReceiptID string `json:"receipt_id"`
}

type InventoryResult struct {
	Reserved bool `json:"reserved"`
}

type FulfillmentJoin struct {
	Charge  PaymentResult   `json:"charge"`
	Reserve InventoryResult `json:"reserve"`
}

func main() {
	db, err := database.NewInMemoryDatabase()
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	store, err := yaafdb.NewStore(db)
	if err != nil {
		log.Fatal(err)
	}
	if err := store.InitDDL(); err != nil {
		log.Fatal(err)
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("order.validate", workflow.TypedTask(func(_ context.Context, in Order) (Order, error) {
		return in, nil
	}))
	reg.MustRegister("order.review", workflow.TypedTask(func(_ context.Context, in Order) (Order, error) {
		return in, nil
	}))
	reg.MustRegister("payment.charge", workflow.TypedTask(func(_ context.Context, in Order) (PaymentResult, error) {
		return PaymentResult{ReceiptID: "rcpt-" + in.OrderID}, nil
	}))
	reg.MustRegister("inventory.reserve", workflow.TypedTask(func(_ context.Context, _ Order) (InventoryResult, error) {
		return InventoryResult{Reserved: true}, nil
	}))
	reg.MustRegister("order.notify", workflow.TypedTask(func(_ context.Context, in FulfillmentJoin) (map[string]any, error) {
		return map[string]any{
			"notified":   true,
			"receipt_id": in.Charge.ReceiptID,
			"reserved":   in.Reserve.Reserved,
		}, nil
	}))

	def, err := workflow.NewBuilder("order-processing", "Order Processing").
		Version("1.0").
		// Flat list of independent steps
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("validate", "order.validate").
		AddCondition("check-amount").
		AddTask("review", "order.review").
		AddFork("fulfillment-fork").
		AddTask("charge", "payment.charge").
		AddTask("reserve", "inventory.reserve").
		AddJoin("fulfillment-join").
		AddTask("notify", "order.notify").
		AddFinal("end").
		// Workflow-level wiring
		Chain("start", "validate", "check-amount").
		ConnectWhen("check-amount", "review", "amount > 1000").
		ConnectDefault("check-amount", "fulfillment-fork").
		Connect("review", "fulfillment-fork").
		Connect("fulfillment-fork", "charge").
		Connect("fulfillment-fork", "reserve").
		Connect("charge", "fulfillment-join").
		Connect("reserve", "fulfillment-join").
		Chain("fulfillment-join", "notify", "end").
		Build()
	if err != nil {
		log.Fatal(err)
	}

	rawJSON, _ := workflow.ToJSON(def)
	fmt.Printf("Workflow definition JSON:\n%s\n\n", string(rawJSON))

	engine, err := workflow.NewEngine(reg, store)
	if err != nil {
		log.Fatal(err)
	}

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"order_id":"ORD-101","amount":49.99}`))
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Instance %s (%s) output: %s\n", inst.Id, model.WorkflowStatusCodes.String(inst.Status), string(inst.Output))
}

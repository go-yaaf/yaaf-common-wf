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

// Domain payloads passed as JSON between steps.

type Order struct {
	OrderID   string  `json:"orderId"`
	Customer  string  `json:"customer"`
	Tier      string  `json:"tier"`
	Amount    float64 `json:"amount"`
	RiskScore int     `json:"riskScore"`
	Discount  float64 `json:"discount,omitempty"`
}

type PaymentDoc struct {
	DocType string  `json:"docType"`
	DocID   string  `json:"docId"`
	Charged float64 `json:"charged"`
}

type Shipment struct {
	Warehouse  string `json:"warehouse"`
	TrackingID string `json:"trackingId"`
}

type FulfillmentSummary struct {
	Status     string      `json:"status"`
	Billing    *PaymentDoc `json:"billing,omitempty"`
	Shipment   *Shipment   `json:"shipment,omitempty"`
	Notified   bool        `json:"notified"`
	AuditEntry string      `json:"auditEntry,omitempty"`
}

func main() {
	// 1. Host creates and manages the yaaf-common IDatabase.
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

	// 2. Register Go tasks and Go condition predicates.
	reg := registerTasksAndConditions()

	// 3. Build the complex workflow definition:
	//
	//   parse-order -> fraud-check -> risk-router (CONDITION)
	//     ├─ [riskScore >= 80] ──> reject-order (END)
	//     ├─ [isVIP]           ──> apply-vip-discount ──┐
	//     └─ [default]         ─────────────────────────┴─> fulfillment-fork (FORK)
	//         ├─ Branch 1: charge-card -> billing-router (CONDITION)
	//         │     ├─ [amount > 500] -> issue-tax-invoice ──┐
	//         │     └─ [default]      -> issue-receipt     ──┼─> fulfillment-join (JOIN)
	//         └─ Branch 2: reserve-stock -> schedule-ship  ──┘         │
	//                                                                  ▼
	//                                                        send-confirmation -> audit-log (END)
	def, err := workflow.NewBuilder("ecommerce-fulfillment", "E-Commerce Order Fulfillment").
		Version("1.0").
		Description("Sequential validation, conditional risk/VIP routing, parallel billing & logistics fork/join, and post-join confirmation.").
		// Global workflow configuration shared across all steps
		Config("vipDiscountRate", 0.10).
		Config("warehouse", "US-EAST-1").
		// Independent steps
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("parse-order", "order.parse").
		AddTask("fraud-check", "order.fraudCheck").
		AddCondition("risk-router").
		AddTask("reject-order", "order.reject").
		AddTask("apply-vip-discount", "order.vipDiscount").
		AddFork("fulfillment-fork").
		AddTask("charge-card", "billing.charge").
		AddCondition("billing-router").
		AddTask("issue-tax-invoice", "billing.taxInvoice").
		AddTask("issue-receipt", "billing.receipt").
		AddTask("reserve-stock", "logistics.reserve").
		AddTask("schedule-shipment", "logistics.ship", workflow.WithConfig("warehouse", "EU-WEST-1")).
		AddJoin("fulfillment-join").
		AddTask("send-confirmation", "notify.confirm").
		AddTask("audit-log", "audit.record").
		AddFinal("rejected-end").
		AddFinal("fulfilled-end").
		// Workflow-level wiring
		Chain("start", "parse-order", "fraud-check", "risk-router").
		ConnectWhen("risk-router", "reject-order", "riskScore >= 80").
		Connect("reject-order", "rejected-end").
		ConnectWhen("risk-router", "apply-vip-discount", "isVIP").
		ConnectDefault("risk-router", "fulfillment-fork").
		Connect("apply-vip-discount", "fulfillment-fork").
		// Fork into 2 parallel branches
		Connect("fulfillment-fork", "charge-card").
		Connect("fulfillment-fork", "reserve-stock").
		// Branch 1 (billing with its own conditional route)
		Connect("charge-card", "billing-router").
		ConnectWhen("billing-router", "issue-tax-invoice", "amount > 500").
		ConnectDefault("billing-router", "issue-receipt").
		Connect("issue-tax-invoice", "fulfillment-join").
		Connect("issue-receipt", "fulfillment-join").
		// Branch 2 (logistics sequential steps)
		Chain("reserve-stock", "schedule-shipment", "fulfillment-join").
		// Post-join sequential steps
		Chain("fulfillment-join", "send-confirmation", "audit-log", "fulfilled-end").
		Build()
	if err != nil {
		log.Fatal(err)
	}

	// Demonstrate JSON round-trip of the workflow definition.
	rawDef, err := workflow.ToJSON(def)
	if err != nil {
		log.Fatal(err)
	}
	reloadedDef, err := workflow.FromJSON(rawDef)
	if err != nil {
		log.Fatal(err)
	}

	engine, err := workflow.NewEngine(reg, store)
	if err != nil {
		log.Fatal(err)
	}
	if err := engine.SaveDefinition(context.Background(), reloadedDef); err != nil {
		log.Fatal(err)
	}

	// 4. Execute three different scenarios through the same workflow.
	scenarios := []struct {
		label string
		input string
	}{
		{
			label: "VIP high-value order (VIP discount + tax invoice + shipment)",
			input: `{"orderId":"ORD-1001","customer":"alice","tier":"vip","amount":1200,"riskScore":10}`,
		},
		{
			label: "Standard low-value order (no discount + receipt + shipment)",
			input: `{"orderId":"ORD-1002","customer":"bob","tier":"standard","amount":80,"riskScore":15}`,
		},
		{
			label: "High-risk order (short-circuits to reject-order)",
			input: `{"orderId":"ORD-1003","customer":"mallory","tier":"standard","amount":500,"riskScore":95}`,
		},
	}

	for _, sc := range scenarios {
		fmt.Printf("\n=== Scenario: %s ===\n", sc.label)
		inst, err := engine.RunByID(context.Background(), "ecommerce-fulfillment", json.RawMessage(sc.input))
		if err != nil {
			log.Fatalf("scenario %q failed: %v", sc.label, err)
		}
		fmt.Printf("Instance: %s | Status: %s | Steps executed: %d\n",
			inst.Id, model.WorkflowStatusCodes.String(inst.Status), len(inst.Steps))
		for _, s := range inst.Steps {
			fmt.Printf("  - %-20s type=%-9s branch=%-18s status=%s\n",
				s.StepId, model.StepTypeCodes.String(s.StepType), s.Branch, model.WorkflowStatusCodes.String(s.Status))
		}
		fmt.Printf("Final Output: %s\n", string(inst.Output))
	}
}

func registerTasksAndConditions() *workflow.TaskRegistry {
	reg := workflow.NewTaskRegistry()

	// Registered Go condition predicate for VIP tier.
	reg.MustRegisterCondition("isVIP", workflow.TypedCondition(func(_ context.Context, in Order) (bool, error) {
		return in.Tier == "vip", nil
	}))

	reg.MustRegister("order.parse", workflow.TypedTask(func(_ context.Context, in Order) (Order, error) {
		return in, nil
	}))

	reg.MustRegister("order.fraudCheck", workflow.TypedTask(func(ctx context.Context, in Order) (Order, error) {
		workflow.SetVar(ctx, "fraudChecked", true)
		workflow.SetVar(ctx, "orderId", in.OrderID)
		return in, nil
	}))

	reg.MustRegister("order.reject", workflow.TypedTask(func(_ context.Context, in Order) (FulfillmentSummary, error) {
		return FulfillmentSummary{
			Status:     fmt.Sprintf("rejected (riskScore=%d)", in.RiskScore),
			Notified:   true,
			AuditEntry: "REJECTED:" + in.OrderID,
		}, nil
	}))

	reg.MustRegister("order.vipDiscount", workflow.TypedTask(func(ctx context.Context, in Order) (Order, error) {
		rate, ok := workflow.GetConfigFloat(ctx, "vipDiscountRate")
		if !ok {
			rate = 0.05
		}
		in.Discount = in.Amount * rate
		in.Amount = in.Amount - in.Discount
		workflow.SetVar(ctx, "discountApplied", in.Discount)
		return in, nil
	}))

	reg.MustRegister("billing.charge", workflow.TypedTask(func(_ context.Context, in Order) (Order, error) {
		return in, nil
	}))

	reg.MustRegister("billing.taxInvoice", workflow.TypedTask(func(_ context.Context, in Order) (PaymentDoc, error) {
		return PaymentDoc{DocType: "TAX_INVOICE", DocID: "INV-" + in.OrderID, Charged: in.Amount}, nil
	}))

	reg.MustRegister("billing.receipt", workflow.TypedTask(func(_ context.Context, in Order) (PaymentDoc, error) {
		return PaymentDoc{DocType: "RECEIPT", DocID: "RCPT-" + in.OrderID, Charged: in.Amount}, nil
	}))

	reg.MustRegister("logistics.reserve", workflow.TypedTask(func(_ context.Context, in Order) (Order, error) {
		return in, nil
	}))

	reg.MustRegister("logistics.ship", workflow.TypedTask(func(ctx context.Context, in Order) (Shipment, error) {
		warehouse, ok := workflow.GetConfigString(ctx, "warehouse")
		if !ok {
			warehouse = "DEFAULT"
		}
		return Shipment{Warehouse: warehouse, TrackingID: "TRK-" + in.OrderID}, nil
	}))

	// Join output is a JSON object keyed by the arriving step ID from each branch:
	// either "issue-tax-invoice" or "issue-receipt", plus "schedule-shipment".
	reg.MustRegister("notify.confirm", func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		var joined map[string]json.RawMessage
		if err := json.Unmarshal(raw, &joined); err != nil {
			return nil, err
		}

		var doc PaymentDoc
		if b, ok := joined["issue-tax-invoice"]; ok {
			_ = json.Unmarshal(b, &doc)
		} else if b, ok := joined["issue-receipt"]; ok {
			_ = json.Unmarshal(b, &doc)
		}

		var ship Shipment
		if s, ok := joined["schedule-shipment"]; ok {
			_ = json.Unmarshal(s, &ship)
		}

		return json.Marshal(FulfillmentSummary{
			Status:   "fulfilled",
			Billing:  &doc,
			Shipment: &ship,
			Notified: true,
		})
	})

	reg.MustRegister("audit.record", workflow.TypedTask(func(ctx context.Context, in FulfillmentSummary) (FulfillmentSummary, error) {
		discount, _ := workflow.GetVarFloat(ctx, "discountApplied")
		in.AuditEntry = fmt.Sprintf("AUDITED:%s:%s:discount=%.2f", in.Billing.DocID, in.Shipment.TrackingID, discount)
		return in, nil
	}))

	return reg
}

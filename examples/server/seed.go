package main

import (
	"context"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/tasks/jsonmap"
	templatetask "github.com/go-yaaf/yaaf-common-wf/tasks/template"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// seedSampleWorkflows populates the in-memory database with ready-to-run sample workflows
// built exclusively from predefined tasks.
func seedSampleWorkflows(ctx context.Context, svc *WorkflowService) error {
	// 1. Sequential JSON Map + Template Render pipeline
	greetDef, err := workflow.NewBuilder("sample-greeting", "Sample Greeting Pipeline").
		Version("1.0").
		Description("Maps input fields and renders a greeting message using predefined MAP and Template tasks.").
		Config("company", "YAAF").
		AddInitial("start", model.TriggerTypeCodes.MANUAL, workflow.WithStepName("Start")).
		AddTask("normalize", jsonmap.TaskName,
			workflow.WithStepName("Normalize Input"),
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"name":    "$.name",
				"company": "config.company",
			}),
		).
		AddTask("render", templatetask.TaskName,
			workflow.WithStepName("Render Greeting"),
			workflow.WithConfig(templatetask.ConfigTemplate, `{"message":"Hello {{.Input.name}}, welcome to {{.Input.company}}!"}`),
			workflow.WithConfig(templatetask.ConfigParseJSON, true),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "normalize", "render", "end").
		Build()
	if err != nil {
		return err
	}
	if _, err := svc.GetDefinition(ctx, greetDef.Id); err != nil {
		if _, err := svc.CreateDefinition(ctx, greetDef); err != nil {
			return err
		}
	}

	// 2. Conditional + Fork/Join + JSON Map + Template Render pipeline
	orderDef, err := workflow.NewBuilder("sample-order", "Sample Order Fulfillment").
		Version("1.0").
		Description("Routes orders conditionally, forks billing & logistics in parallel, joins results, and maps a summary.").
		Config("warehouse", "US-EAST-1").
		Context("environment", "demo").
		AddInitial("start", model.TriggerTypeCodes.ENTITY_CHANGE,
			workflow.WithStepName("Order Created"),
			workflow.WithConfig("entityName", "Order"),
			workflow.WithConfig("events", []string{"create"}),
		).
		AddTask("ingest", jsonmap.TaskName,
			workflow.WithStepName("Ingest Order"),
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"orderId": "$.orderId",
				"amount":  "$.amount",
			}),
			workflow.WithSetContext("orderId", "$.orderId"),
		).
		AddTask("reject", templatetask.TaskName,
			workflow.WithStepName("Reject Order"),
			workflow.WithConfig(templatetask.ConfigTemplate, `{"status":"rejected","reason":"invalid amount","orderId":"{{.Input.orderId}}"}`),
			workflow.WithConfig(templatetask.ConfigParseJSON, true),
		).
		AddFork("fulfillment-fork", workflow.WithStepName("Fulfillment Fork")).
		AddTask("charge", templatetask.TaskName,
			workflow.WithStepName("Generate Receipt"),
			workflow.WithConfig(templatetask.ConfigTemplate, `{"receiptId":"RCPT-{{.Input.orderId}}","charged":{{.Input.amount}}}`),
			workflow.WithConfig(templatetask.ConfigParseJSON, true),
		).
		AddTask("reserve", jsonmap.TaskName,
			workflow.WithStepName("Reserve Inventory"),
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"reserved":  true,
				"warehouse": "config.warehouse",
				"orderId":   "$.orderId",
			}),
		).
		AddJoin("fulfillment-join", workflow.WithStepName("Fulfillment Join")).
		AddTask("summary", jsonmap.TaskName,
			workflow.WithStepName("Build Summary"),
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"status":    "fulfilled",
				"orderId":   "ctx.orderId",
				"receiptId": "$.charge.receiptId",
				"warehouse": "$.reserve.warehouse",
			}),
		).
		AddFinal("end-fulfilled", workflow.WithStepName("Fulfilled")).
		AddFinal("end-rejected", workflow.WithStepName("Rejected")).
		Connect("start", "ingest").
		ConnectWhen("ingest", "fulfillment-fork", "amount > 0").
		ConnectDefault("ingest", "reject").
		Connect("reject", "end-rejected").
		Connect("fulfillment-fork", "charge").
		Connect("fulfillment-fork", "reserve").
		Connect("charge", "fulfillment-join").
		Connect("reserve", "fulfillment-join").
		Chain("fulfillment-join", "summary", "end-fulfilled").
		Build()
	if err != nil {
		return err
	}
	if _, err := svc.GetDefinition(ctx, orderDef.Id); err != nil {
		if _, err := svc.CreateDefinition(ctx, orderDef); err != nil {
			return err
		}
	}

	return nil
}

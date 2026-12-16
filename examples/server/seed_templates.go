package main

import (
	"context"
	"time"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
	aitask "github.com/go-yaaf/yaaf-common-wf/tasks/ai"
	cachetask "github.com/go-yaaf/yaaf-common-wf/tasks/cache"
	dbtask "github.com/go-yaaf/yaaf-common-wf/tasks/database"
	httptask "github.com/go-yaaf/yaaf-common-wf/tasks/http"
	"github.com/go-yaaf/yaaf-common-wf/tasks/jsonmap"
	messagingtask "github.com/go-yaaf/yaaf-common-wf/tasks/messaging"
	smtptask "github.com/go-yaaf/yaaf-common-wf/tasks/smtp"
	templatetask "github.com/go-yaaf/yaaf-common-wf/tasks/template"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// seedSampleTemplates populates the database with ready-to-use integration templates
// grouped across Event, Alert, Insight, and Action categories.
func seedSampleTemplates(ctx context.Context, svc *WorkflowService) error {
	templates, err := buildSampleTemplates()
	if err != nil {
		return err
	}
	for _, tmpl := range templates {
		if _, err := svc.GetTemplate(ctx, tmpl.Id); err == nil {
			continue
		}
		if _, err := svc.CreateTemplate(ctx, tmpl); err != nil {
			return err
		}
	}
	return nil
}

func buildSampleTemplates() ([]*model.WorkflowTemplate, error) {
	result := make([]*model.WorkflowTemplate, 0, 8)

	// 1. Event: Stripe Payment Captured -> HubSpot CRM & Order Bus
	stripeDef, err := workflow.NewBuilder("tpl-stripe-payment-event", "Stripe Payment Captured → HubSpot CRM & Order Bus").
		Version("1.0").
		Description("Verifies a Stripe PaymentIntent, forks in parallel to upsert a HubSpot CRM contact and publish an order event on the message bus, then joins results.").
		Config("stripeSecretKey", "sk_live_replace_me").
		Config("hubspotToken", "pat-na1-replace_me").
		Config("ordersTopic", "orders.paid").
		Context("source", "stripe-checkout").
		AddInitial("start", model.TriggerTypeCodes.MANUAL,
			workflow.WithStepName("Start"),
			workflow.WithConfig("description", "Triggered when a Stripe checkout payment completes"),
			workflow.WithConfig("sampleInput", `{"paymentIntentId":"pi_3Qx8Ab2eZvKYlo2C","customerEmail":"alice@acme.io","amount":299.00}`),
		).
		AddTask("verify-stripe", httptask.TaskName,
			workflow.WithStepName("Verify Stripe Payment"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.GET,
				Endpoint: "https://api.stripe.com/v1/payment_intents/{{step.paymentIntentId}}",
				Headers: map[string]string{
					"Authorization": "Bearer {{config.stripeSecretKey}}",
				},
				FailOnErrorStatus: true,
			}),
			workflow.WithRetry(2, 500*time.Millisecond),
			workflow.WithSetContext("paymentStatus", "$.body.status"),
			workflow.WithSetContext("paidAmount", "$.body.amount"),
		).
		AddFork("crm-bus-fork", workflow.WithStepName("CRM & Bus Fan-out")).
		AddTask("upsert-hubspot", httptask.TaskName,
			workflow.WithStepName("Create HubSpot Contact"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "https://api.hubapi.com/crm/v3/objects/contacts",
				Headers: map[string]string{
					"Authorization": "Bearer {{config.hubspotToken}}",
					"Content-Type":  "application/json",
				},
				Body:              `{"properties":{"email":"{{step.body.receipt_email}}","lifecyclestage":"customer","last_payment_source":"{{ctx.source}}"}}`,
				FailOnErrorStatus: true,
			}),
			workflow.WithRetry(2, 500*time.Millisecond),
		).
		AddTask("publish-order-event", messagingtask.TaskName,
			workflow.WithStepName("Publish Order Paid Event"),
			workflow.WithMessagingConfig(model.MessagingTaskConfig{
				Pattern: messagingtask.PatternPublish,
				Topic:   "{{config.ordersTopic}}",
				Payload: `{"event":"payment.captured","status":"{{ctx.paymentStatus}}","amount":{{ctx.paidAmount}}}`,
			}),
		).
		AddJoin("sync-join", workflow.WithStepName("Join Sync")).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "verify-stripe", "crm-bus-fork").
		Connect("crm-bus-fork", "upsert-hubspot").
		Connect("crm-bus-fork", "publish-order-event").
		Connect("upsert-hubspot", "sync-join").
		Connect("publish-order-event", "sync-join").
		Connect("sync-join", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		stripeDef,
		model.TemplateCategories.EVENT,
		"Stripe",
		`{"paymentIntentId":"pi_3Qx8Ab2eZvKYlo2C","customerEmail":"alice@acme.io","amount":299.00}`,
	))

	// 2. Event: Inbound Lead Signup -> Clearbit Enrichment & Salesforce CRM
	sfDef, err := workflow.NewBuilder("tpl-salesforce-lead-enrichment", "Inbound Lead Signup → Clearbit Enrichment & Salesforce CRM").
		Version("1.0").
		Description("Listens for new Lead records, enriches profile metadata via Clearbit, creates a Salesforce Lead sObject, and caches the enriched lead key.").
		Config("clearbitApiKey", "sk_clearbit_replace_me").
		Config("salesforceInstanceUrl", "https://your-org.my.salesforce.com").
		Config("salesforceBearerToken", "sf_access_token_replace_me").
		Context("leadSource", "inbound-signup").
		AddInitial("start", model.TriggerTypeCodes.ENTITY_CHANGE,
			workflow.WithStepName("On Lead Change"),
			workflow.WithConfig("entityName", "Lead"),
			workflow.WithConfig("events", []string{"create"}),
			workflow.WithConfig("filter", ""),
			workflow.WithSetContext("leadEmail", "$.email"),
			workflow.WithSetContext("lastName", "$.lastName"),
			workflow.WithSetContext("companyName", "$.company"),
		).
		AddTask("enrich-clearbit", httptask.TaskName,
			workflow.WithStepName("Clearbit Enrich"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.GET,
				Endpoint: "https://person.clearbit.com/v2/combined/find?email={{step.email}}",
				Headers: map[string]string{
					"Authorization": "Bearer {{config.clearbitApiKey}}",
				},
				FailOnErrorStatus: false,
			}),
			workflow.WithSetContext("enrichedRole", "$.body.person.employment.title"),
		).
		AddTask("create-sf-lead", httptask.TaskName,
			workflow.WithStepName("Create Salesforce Lead"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "{{config.salesforceInstanceUrl}}/services/data/v61.0/sobjects/Lead",
				Headers: map[string]string{
					"Authorization": "Bearer {{config.salesforceBearerToken}}",
					"Content-Type":  "application/json",
				},
				Body:              `{"Email":"{{ctx.leadEmail}}","LastName":"{{ctx.lastName}}","Company":"{{ctx.companyName}}","Title":"{{ctx.enrichedRole}}","LeadSource":"{{ctx.leadSource}}"}`,
				FailOnErrorStatus: true,
			}),
			workflow.WithSetContext("salesforceLeadId", "$.body.id"),
		).
		AddTask("cache-lead", cachetask.TaskName,
			workflow.WithStepName("Cache Enriched Lead"),
			workflow.WithCacheConfig(model.CacheTaskConfig{
				Operation: "SET",
				Key:       "lead:{{ctx.leadEmail}}",
				Value:     `{"salesforceLeadId":"{{ctx.salesforceLeadId}}","email":"{{ctx.leadEmail}}","role":"{{ctx.enrichedRole}}"}`,
				TTLSec:    3600,
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "enrich-clearbit", "create-sf-lead", "cache-lead", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		sfDef,
		model.TemplateCategories.EVENT,
		"Salesforce",
		`{"email":"maya@example.io","firstName":"Maya","lastName":"Lin","company":"Example Corp"}`,
	))

	// 3. Alert: Critical Service Alert -> PagerDuty & Twilio SMS On-Call
	pdDef, err := workflow.NewBuilder("tpl-pagerduty-twilio-oncall", "Critical Service Alert → PagerDuty & Twilio SMS On-Call").
		Version("1.0").
		Description("Dispatches a PagerDuty Events v2 incident and a Twilio SMS page in parallel, continuing as soon as either channel succeeds (Join ANY).").
		Config("pagerdutyRoutingKey", "pd_routing_key_replace_me").
		Config("twilioAccountSid", "ACxxxxxxxxxxxxxxxxxxxxxxxxxxxx").
		Config("twilioAuthBasic", "base64(ACsid:auth_token)").
		Config("twilioFromNumber", "+15550001111").
		Context("region", "us-east-1").
		AddInitial("start", model.TriggerTypeCodes.MANUAL,
			workflow.WithStepName("Start"),
			workflow.WithConfig("description", "Triggered on critical service health failure"),
			workflow.WithConfig("sampleInput", `{"service":"payments-gateway","summary":"High error rate > 5%","severity":"critical","onCallPhone":"+15550100999"}`),
		).
		AddForkWaitAll("page-fork", workflow.WithStepName("Multi-Channel Page")).
		AddTask("trigger-pagerduty", httptask.TaskName,
			workflow.WithStepName("Trigger PagerDuty"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "https://events.pagerduty.com/v2/enqueue",
				Headers: map[string]string{
					"Content-Type": "application/json",
				},
				Body:              `{"routing_key":"{{config.pagerdutyRoutingKey}}","event_action":"trigger","payload":{"summary":"[{{ctx.region}}] {{step.service}}: {{step.summary}}","source":"{{step.service}}","severity":"{{step.severity}}"}}`,
				FailOnErrorStatus: true,
			}),
		).
		AddTask("send-twilio-sms", httptask.TaskName,
			workflow.WithStepName("Send Twilio SMS"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "https://api.twilio.com/2010-04-01/Accounts/{{config.twilioAccountSid}}/Messages.json",
				Headers: map[string]string{
					"Authorization": "Basic {{config.twilioAuthBasic}}",
					"Content-Type":  "application/x-www-form-urlencoded",
				},
				Body:              "To={{step.onCallPhone}}&From={{config.twilioFromNumber}}&Body=[{{ctx.region}}] ALERT {{step.service}}: {{step.summary}}",
				FailOnErrorStatus: true,
			}),
		).
		AddJoinAny("first-ack-join", workflow.WithStepName("First Ack Join")).
		AddTask("format-result", jsonmap.TaskName,
			workflow.WithStepName("Format Page Result"),
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"paged":            true,
				"region":           "ctx.region",
				"channelResponses": "$",
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Connect("start", "page-fork").
		Connect("page-fork", "trigger-pagerduty").
		Connect("page-fork", "send-twilio-sms").
		Connect("trigger-pagerduty", "first-ack-join").
		Connect("send-twilio-sms", "first-ack-join").
		Chain("first-ack-join", "format-result", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		pdDef,
		model.TemplateCategories.ALERT,
		"PagerDuty",
		`{"service":"payments-gateway","summary":"High error rate > 5%","severity":"critical","onCallPhone":"+15550100999"}`,
	))

	// 4. Alert: Incident Severity Triage -> Jira Ticket & On-Call Email
	jiraDef, err := workflow.NewBuilder("tpl-incident-jira-escalation", "Incident Severity Triage → Jira Ticket & On-Call Email").
		Version("1.0").
		Description("Monitors Incident entity changes; critical severity creates a Jira issue and pages on-call via SMTP, while standard events push to a triage queue.").
		Config("jiraBaseUrl", "https://your-domain.atlassian.net").
		Config("jiraAuthBasic", "base64(email:api_token)").
		Config("jiraProjectKey", "OPS").
		Config("smtpHost", "smtp.example.com").
		Config("smtpFrom", "alerts@example.com").
		Config("onCallEmail", "oncall@example.com").
		Context("environment", "production").
		Context("escalated", false).
		AddInitial("start", model.TriggerTypeCodes.ENTITY_CHANGE,
			workflow.WithStepName("On Incident Change"),
			workflow.WithConfig("entityName", "Incident"),
			workflow.WithConfig("events", []string{"create", "update"}),
			workflow.WithConfig("filter", "severity != 'low'"),
		).
		AddTask("normalize-incident", jsonmap.TaskName,
			workflow.WithStepName("Normalize Incident"),
			workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
				"incidentId": "$.incidentId",
				"title":      "$.title",
				"severity":   "$.severity",
				"repo":       "$.repo",
				"env":        "ctx.environment",
				"project":    "config.jiraProjectKey",
			}),
			workflow.WithSetContext("incidentId", "$.incidentId"),
			workflow.WithSetContext("severity", "$.severity"),
		).
		AddTask("create-jira", httptask.TaskName,
			workflow.WithStepName("Create Jira Issue"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "{{config.jiraBaseUrl}}/rest/api/3/issue",
				Headers: map[string]string{
					"Authorization": "Basic {{config.jiraAuthBasic}}",
					"Content-Type":  "application/json",
				},
				Body:              `{"fields":{"project":{"key":"{{config.jiraProjectKey}}"},"summary":"[{{ctx.environment}}] {{step.title}} ({{step.incidentId}})","issuetype":{"name":"Bug"}}}`,
				FailOnErrorStatus: true,
			}),
			workflow.WithSetContext("escalated", true),
			workflow.WithSetContext("jiraKey", "$.body.key"),
		).
		AddTask("email-escalation", smtptask.TaskName,
			workflow.WithStepName("Email Critical Escalation"),
			workflow.WithSmtpConfig(model.SmtpTaskConfig{
				Host:        "{{config.smtpHost}}",
				Port:        587,
				From:        "{{config.smtpFrom}}",
				To:          []string{"{{config.onCallEmail}}"},
				Subject:     "[CRITICAL] Incident {{ctx.incidentId}} ({{ctx.jiraKey}})",
				Body:        "Critical incident escalated in {{ctx.environment}} (Jira: {{ctx.jiraKey}}).",
				ContentType: "text/plain",
			}),
		).
		AddTask("queue-standard", messagingtask.TaskName,
			workflow.WithStepName("Queue Standard Triage"),
			workflow.WithMessagingConfig(model.MessagingTaskConfig{
				Pattern: messagingtask.PatternPush,
				Topic:   "incidents.standard",
				Payload: `{"incidentId":"{{ctx.incidentId}}","severity":"{{ctx.severity}}","env":"{{ctx.environment}}"}`,
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Connect("start", "normalize-incident").
		ConnectWhen("normalize-incident", "create-jira", "severity == 'critical'").
		ConnectDefault("normalize-incident", "queue-standard").
		Connect("create-jira", "email-escalation").
		Connect("email-escalation", "end").
		Connect("queue-standard", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		jiraDef,
		model.TemplateCategories.ALERT,
		"Jira",
		`{"incidentId":"INC-4021","title":"Checkout API 503 spike","severity":"critical","repo":"org/checkout-api"}`,
	))

	// 5. Insight: AI Support Ticket Sentiment & Urgency Classification
	aiDef, err := workflow.NewBuilder("tpl-openai-ticket-triage", "AI Support Ticket Sentiment & Urgency Classification").
		Version("1.0").
		Description("Uses OpenAI to classify customer ticket sentiment, urgency, and category as structured JSON, then records the insight in a relational database.").
		Config("openaiApiKey", "sk-openai-replace_me").
		Config("openaiModel", "gpt-4o-mini").
		Config("dbUrl", "postgres://user:pass@localhost:5432/support?sslmode=disable").
		AddInitial("start", model.TriggerTypeCodes.MANUAL,
			workflow.WithStepName("Start"),
			workflow.WithConfig("description", "Triggered when a support ticket arrives for triage"),
			workflow.WithConfig("sampleInput", `{"ticketId":"TCK-9012","customer":"acme-corp","subject":"Unable to complete checkout after SSO update","body":"Users get HTTP 401 when signing in."}`),
		).
		AddTask("classify-ticket", aitask.TaskName,
			workflow.WithStepName("Classify Ticket with OpenAI"),
			workflow.WithAiConfig(model.AiTaskConfig{
				Provider:     "openai",
				ApiKey:       "{{config.openaiApiKey}}",
				Model:        "{{config.openaiModel}}",
				SystemPrompt: `You are a support triage assistant. Return strictly JSON with keys: "sentiment", "urgency", "team", "summary".`,
				UserPrompt:   "Ticket {{step.ticketId}} from {{step.customer}}\nSubject: {{step.subject}}\nBody: {{step.body}}",
				Temperature:  0.1,
				JsonResponse: true,
				TimeoutSec:   45,
			}),
			workflow.WithSetContext("sentiment", "$.data.sentiment"),
			workflow.WithSetContext("urgency", "$.data.urgency"),
			workflow.WithSetContext("team", "$.data.team"),
		).
		AddTask("save-insight", dbtask.TaskName,
			workflow.WithStepName("Store Ticket Insight"),
			workflow.WithDbConfig(model.DbTaskConfig{
				Driver:    "yaaf",
				DSN:       "{{config.dbUrl}}",
				Operation: "EXEC",
				Query:     "INSERT INTO ticket_insights (ticket_id, sentiment, urgency, assigned_team) VALUES (?, ?, ?, ?)",
				Params:    []string{"{{ctx.ticketId}}", "{{ctx.sentiment}}", "{{ctx.urgency}}", "{{ctx.team}}"},
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "classify-ticket", "save-insight", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		aiDef,
		model.TemplateCategories.INSIGHT,
		"OpenAI",
		`{"ticketId":"TCK-9012","customer":"acme-corp","subject":"Unable to complete checkout after SSO update","body":"Users get HTTP 401 when signing in."}`,
	))

	// 6. Insight: Scheduled Datadog SLO Digest & AI Executive Summary
	ddDef, err := workflow.NewBuilder("tpl-datadog-slo-digest", "Scheduled Datadog SLO Digest & AI Executive Summary").
		Version("1.0").
		Description("Runs on a weekday cron schedule, queries Datadog SLOs, summarizes health risks with Gemini, formats an HTML digest, and delivers it via SMTP.").
		Config("datadogSite", "api.datadoghq.com").
		Config("datadogApiKey", "dd_api_key_replace_me").
		Config("datadogAppKey", "dd_app_key_replace_me").
		Config("geminiApiKey", "AIza_replace_me").
		Config("smtpHost", "smtp.example.com").
		Config("smtpFrom", "sre-reports@example.com").
		Config("reportRecipients", "eng-leads@example.com").
		Context("reportWindow", "24h").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithStepName("Weekday 08:00 UTC"),
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "0 8 * * 1-5"),
			workflow.WithConfig("timezone", "UTC"),
			workflow.WithConfig("enabled", true),
		).
		AddTask("query-datadog", httptask.TaskName,
			workflow.WithStepName("Query Datadog SLOs"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.GET,
				Endpoint: "https://{{config.datadogSite}}/api/v1/slo?tags_query={{step.serviceTag}}",
				Headers: map[string]string{
					"DD-API-KEY":         "{{config.datadogApiKey}}",
					"DD-APPLICATION-KEY": "{{config.datadogAppKey}}",
				},
				FailOnErrorStatus: true,
			}),
			workflow.WithTimeout(10*time.Second),
		).
		AddTask("summarize-slo", aitask.TaskName,
			workflow.WithStepName("Summarize SLO Health (Gemini)"),
			workflow.WithAiConfig(model.AiTaskConfig{
				Provider:     "gemini",
				ApiKey:       "{{config.geminiApiKey}}",
				Model:        "gemini-2.5-flash",
				SystemPrompt: "Summarize service SLO compliance and highlight top risks concisely in plain text.",
				UserPrompt:   "Window: {{ctx.reportWindow}}\nDatadog HTTP Status: {{step.statusCode}}\nPayload: {{step.body}}",
				Temperature:  0.2,
			}),
			workflow.WithSetContext("executiveSummary", "$.text"),
		).
		AddTask("render-digest", templatetask.TaskName,
			workflow.WithStepName("Render HTML Digest"),
			workflow.WithConfig(templatetask.ConfigFormat, "html"),
			workflow.WithConfig(templatetask.ConfigOutputField, "htmlReport"),
			workflow.WithConfig(templatetask.ConfigTemplate, "<h2>Datadog SLO Digest ({{ctx.reportWindow}})</h2><p>{{.Input.text}}</p>"),
			workflow.WithSetContext("digestHtml", "$.htmlReport"),
		).
		AddTask("email-digest", smtptask.TaskName,
			workflow.WithStepName("Email SLO Digest"),
			workflow.WithSmtpConfig(model.SmtpTaskConfig{
				Host:        "{{config.smtpHost}}",
				Port:        587,
				From:        "{{config.smtpFrom}}",
				To:          []string{"{{config.reportRecipients}}"},
				Subject:     "Daily Datadog SLO Digest ({{ctx.reportWindow}})",
				Body:        "{{ctx.digestHtml}}",
				ContentType: "text/html",
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "query-datadog", "summarize-slo", "render-digest", "email-digest", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		ddDef,
		model.TemplateCategories.INSIGHT,
		"Datadog",
		`{"serviceTag":"service:checkout"}`,
	))

	// 7. Action: Shopify Order Fulfillment -> Shippo Label & Customer Receipt
	shopDef, err := workflow.NewBuilder("tpl-shopify-fulfillment", "Shopify Order Fulfillment → Shippo Label & Customer Receipt").
		Version("1.0").
		Description("Guards order processing with a Cache SETNX lock, fetches the Shopify order, buys a Shippo shipping label and emails an HTML receipt in parallel, then publishes a fulfillment event.").
		Config("shopifyDomain", "my-store.myshopify.com").
		Config("shopifyAccessToken", "shpat_replace_me").
		Config("shippoToken", "shippo_live_replace_me").
		Config("smtpHost", "smtp.sendgrid.net").
		Config("smtpUser", "apikey").
		Config("smtpPassword", "SG.replace_me").
		Config("senderEmail", "orders@my-store.com").
		Context("fulfillmentCenter", "US-EAST").
		AddInitial("start", model.TriggerTypeCodes.ENTITY_CHANGE,
			workflow.WithStepName("On Order Paid"),
			workflow.WithConfig("entityName", "Order"),
			workflow.WithConfig("events", []string{"create"}),
			workflow.WithSetContext("customerName", "$.customerName"),
			workflow.WithSetContext("customerEmail", "$.customerEmail"),
			workflow.WithSetContext("orderId", "$.orderId"),
		).
		AddTask("acquire-lock", cachetask.TaskName,
			workflow.WithStepName("Acquire Idempotency Lock"),
			workflow.WithCacheConfig(model.CacheTaskConfig{
				Operation: "SETNX",
				Key:       "lock:order:{{step.orderId}}",
				Value:     `{"locked":true,"orderId":"{{step.orderId}}"}`,
				TTLSec:    300,
			}),
		).
		AddTask("fetch-shopify", httptask.TaskName,
			workflow.WithStepName("Fetch Shopify Order"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.GET,
				Endpoint: "https://{{config.shopifyDomain}}/admin/api/2025-01/orders/{{ctx.orderId}}.json",
				Headers: map[string]string{
					"X-Shopify-Access-Token": "{{config.shopifyAccessToken}}",
				},
				FailOnErrorStatus: true,
			}),
		).
		AddFork("fulfill-fork", workflow.WithStepName("Shipping & Receipt Fork")).
		AddTask("create-shippo", httptask.TaskName,
			workflow.WithStepName("Create Shippo Shipment"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "https://api.goshippo.com/transactions/",
				Headers: map[string]string{
					"Authorization": "ShippoToken {{config.shippoToken}}",
					"Content-Type":  "application/json",
				},
				Body:              `{"rate":"{{step.body.order.shipping_rate_id}}","label_file_type":"PDF","async":false,"metadata":"Order {{ctx.orderId}} ({{ctx.fulfillmentCenter}})"}`,
				FailOnErrorStatus: true,
			}),
			workflow.WithSetContext("trackingNumber", "$.body.tracking_number"),
		).
		AddTask("send-receipt", smtptask.TaskName,
			workflow.WithStepName("Send SMTP Receipt"),
			workflow.WithSmtpConfig(model.SmtpTaskConfig{
				Host:        "{{config.smtpHost}}",
				Port:        587,
				User:        "{{config.smtpUser}}",
				Password:    "{{config.smtpPassword}}",
				From:        "{{config.senderEmail}}",
				To:          []string{"{{ctx.customerEmail}}"},
				Subject:     "Order {{ctx.orderId}} Confirmed",
				Body:        "<h1>Thanks {{ctx.customerName}}!</h1><p>Your order <strong>{{ctx.orderId}}</strong> is being prepared at {{ctx.fulfillmentCenter}}.</p>",
				ContentType: "text/html",
			}),
		).
		AddJoin("fulfill-join", workflow.WithStepName("Fulfillment Join")).
		AddTask("publish-fulfilled", messagingtask.TaskName,
			workflow.WithStepName("Publish Fulfilled Event"),
			workflow.WithMessagingConfig(model.MessagingTaskConfig{
				Pattern: messagingtask.PatternPublish,
				Topic:   "orders.fulfilled",
				Payload: `{"orderId":"{{ctx.orderId}}","trackingNumber":"{{ctx.trackingNumber}}","facility":"{{ctx.fulfillmentCenter}}"}`,
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "acquire-lock", "fetch-shopify", "fulfill-fork").
		Connect("fulfill-fork", "create-shippo").
		Connect("fulfill-fork", "send-receipt").
		Connect("create-shippo", "fulfill-join").
		Connect("send-receipt", "fulfill-join").
		Chain("fulfill-join", "publish-fulfilled", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		shopDef,
		model.TemplateCategories.ACTION,
		"Shopify",
		`{"orderId":"820982911946154508","customerName":"Jordan Lee","customerEmail":"jordan@example.com","total":"189.50"}`,
	))

	// 8. Action: Scheduled Stale Session Cleanup & Audit Archive
	dbCleanDef, err := workflow.NewBuilder("tpl-db-archival-cleanup", "Scheduled Stale Session Cleanup & Audit Archive").
		Version("1.0").
		Description("Queries expired database sessions on a nightly schedule, archives counts to an external audit API, and invalidates cached session counters.").
		Config("dbUrl", "postgres://user:pass@localhost:5432/appdb?sslmode=disable").
		Config("auditEndpointUrl", "https://audit.example.com/v1/archives").
		AddInitial("start", model.TriggerTypeCodes.TIME,
			workflow.WithStepName("Nightly 02:00 UTC"),
			workflow.WithConfig("scheduleMode", "cron"),
			workflow.WithConfig("cron", "0 2 * * *"),
			workflow.WithConfig("timezone", "UTC"),
			workflow.WithConfig("enabled", true),
		).
		AddTask("query-expired", dbtask.TaskName,
			workflow.WithStepName("Query Expired Sessions"),
			workflow.WithDbConfig(model.DbTaskConfig{
				Driver:    "postgres",
				DSN:       "{{config.dbUrl}}",
				Operation: "QUERY",
				Query:     "SELECT id, user_id, expires_at FROM user_sessions WHERE expires_at < NOW() LIMIT 500",
			}),
			workflow.WithSetContext("expiredCount", "$.rowCount"),
		).
		AddTask("post-audit", httptask.TaskName,
			workflow.WithStepName("Archive Summary to Audit API"),
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.POST,
				Endpoint: "{{config.auditEndpointUrl}}",
				Headers: map[string]string{
					"Content-Type": "application/json",
				},
				Body:              `{"job":"session-cleanup","expiredCount":{{ctx.expiredCount}}}`,
				FailOnErrorStatus: true,
			}),
		).
		AddTask("evict-cache", cachetask.TaskName,
			workflow.WithStepName("Invalidate Session Cache"),
			workflow.WithCacheConfig(model.CacheTaskConfig{
				Operation: "DELETE",
				Key:       "sessions:active:summary",
			}),
		).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "query-expired", "post-audit", "evict-cache", "end").
		Build()
	if err != nil {
		return nil, err
	}
	result = append(result, model.NewTemplateFromDefinition(
		dbCleanDef,
		model.TemplateCategories.ACTION,
		"PostgreSQL",
		`{}`,
	))

	return result, nil
}

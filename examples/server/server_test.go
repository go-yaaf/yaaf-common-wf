package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/messaging"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	wfserver "github.com/go-yaaf/yaaf-common-wf/server"
)

type TaskCatalog = wfserver.TaskCatalog

func doRequest(t *testing.T, handler http.Handler, method, target string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, target, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestServerHealthAndTaskCatalog(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// Health check (strict same-origin CORS default: no wildcard header)
	rec := doRequest(t, h, http.MethodGet, "/health", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))

	var healthResp yaafrest.ActionResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &healthResp))
	assert.Equal(t, "yaaf-wf-server", healthResp.Key)

	// Task catalog
	rec = doRequest(t, h, http.MethodGet, "/api/v1/tasks", "")
	assert.Equal(t, http.StatusOK, rec.Code)

	var catalog TaskCatalog
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &catalog))
	assert.Contains(t, catalog.Tasks, "http.request")
	assert.Contains(t, catalog.Tasks, "smtp.send")
	assert.NotContains(t, catalog.Tasks, "mq.publish")
	assert.Contains(t, catalog.Tasks, "db.query")
	assert.NotContains(t, catalog.Tasks, "cache.op")
	assert.Contains(t, catalog.Tasks, "ai.prompt")
	assert.Contains(t, catalog.Tasks, "json.map")
	assert.Contains(t, catalog.Tasks, "template.render")
	assert.Contains(t, catalog.Tasks, "notify.slack")
	assert.Equal(t, []string{"Event", "Alert", "Insight", "Action"}, catalog.TemplateCategories)
	assert.Equal(t, model.StepTypeCodes.FORK, catalog.StepTypes["FORK"])
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, catalog.StatusCodes["COMPLETED"])
}

func TestServerWorkflowCRUDAndRun(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// 1. List seeded workflows
	rec := doRequest(t, h, http.MethodGet, "/api/v1/workflows", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	var listResp yaafrest.EntitiesResponse[*model.WorkflowDefinition]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.Equal(t, 2, listResp.Total)

	// Verify sample-order has Config tuples and initial Context
	rec = doRequest(t, h, http.MethodGet, "/api/v1/workflows/sample-order", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	var defResp yaafrest.EntityResponse[*model.WorkflowDefinition]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &defResp))
	require.NotNil(t, defResp.Entity)
	assert.NotEmpty(t, defResp.Entity.Config)
	assert.Equal(t, "US-EAST-1", func() string {
		for _, t := range defResp.Entity.Config {
			if t.Key == "warehouse" {
				return t.Value
			}
		}
		return ""
	}())
	assert.Equal(t, "demo", defResp.Entity.Context["environment"])

	// 2. Run seeded sample-order workflow synchronously
	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows/sample-order/run", `{"orderId":"ORD-55","amount":120}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	var runResp yaafrest.EntityResponse[*model.WorkflowInstance]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runResp))
	require.NotNil(t, runResp.Entity)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, runResp.Entity.Status)
	assert.JSONEq(t, `{"status":"fulfilled","orderId":"ORD-55","receiptId":"RCPT-ORD-55","warehouse":"US-EAST-1"}`, string(runResp.Entity.Output))

	// 3. Query instance via monitoring API
	rec = doRequest(t, h, http.MethodGet, "/api/v1/instances/"+runResp.Entity.Id, "")
	assert.Equal(t, http.StatusOK, rec.Code)
	var instResp yaafrest.EntityResponse[*model.WorkflowInstance]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &instResp))
	assert.Equal(t, runResp.Entity.Id, instResp.Entity.Id)
	assert.Equal(t, "ORD-55", instResp.Entity.Context["orderId"])

	// 4. Filter instances by workflowId & status
	rec = doRequest(t, h, http.MethodGet, "/api/v1/instances?workflowId=sample-order&status=3", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	var instList yaafrest.EntitiesResponse[*model.WorkflowInstance]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &instList))
	assert.Equal(t, 1, instList.Total)

	// 5. Create, validate, update, and delete a custom workflow via REST
	newWF := `{
		"id": "custom-map",
		"name": "Custom Map",
		"version": "1.0",
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "s1", "type": 1, "task": "json.map", "config": {"mapping": {"ok": true}}},
			{"id": "end", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "s1"},
			{"from": "s1", "to": "end"}
		]
	}`
	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows/validate", newWF)
	assert.Equal(t, http.StatusOK, rec.Code)

	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows", newWF)
	assert.Equal(t, http.StatusCreated, rec.Code)

	updatedWF := `{
		"id": "custom-map",
		"name": "Custom Map v2",
		"version": "2.0",
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "s1", "type": 1, "task": "json.map", "config": {"mapping": {"ok": true}}},
			{"id": "end", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "s1"},
			{"from": "s1", "to": "end"}
		]
	}`
	rec = doRequest(t, h, http.MethodPut, "/api/v1/workflows/custom-map", updatedWF)
	assert.Equal(t, http.StatusOK, rec.Code)

	rec = doRequest(t, h, http.MethodDelete, "/api/v1/workflows/custom-map", "")
	assert.Equal(t, http.StatusOK, rec.Code)

	rec = doRequest(t, h, http.MethodGet, "/api/v1/workflows/custom-map", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestServerAsyncStartAndCancel(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// Create slow workflow using step-level delayMs
	slowWF := `{
		"id": "slow-wf",
		"name": "Slow Workflow",
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "wait", "type": 1, "task": "json.map", "delayMs": 5000, "config": {"mapping": {"ok": true}}},
			{"id": "end", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "wait"},
			{"from": "wait", "to": "end"}
		]
	}`
	rec := doRequest(t, h, http.MethodPost, "/api/v1/workflows", slowWF)
	require.Equal(t, http.StatusCreated, rec.Code)

	// Start asynchronously
	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows/slow-wf/start", `{}`)
	require.Equal(t, http.StatusAccepted, rec.Code)

	var startResp yaafrest.ActionResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &startResp))
	instanceID := startResp.Data
	require.NotEmpty(t, instanceID)

	// Cancel running instance
	rec = doRequest(t, h, http.MethodPost, "/api/v1/instances/"+instanceID+"/cancel", "")
	assert.Equal(t, http.StatusOK, rec.Code)

	// Poll until canceled
	require.Eventually(t, func() bool {
		r := doRequest(t, h, http.MethodGet, "/api/v1/instances/"+instanceID, "")
		if r.Code != http.StatusOK {
			return false
		}
		var ir yaafrest.EntityResponse[*model.WorkflowInstance]
		if err := json.Unmarshal(r.Body.Bytes(), &ir); err != nil || ir.Entity == nil {
			return false
		}
		return ir.Entity.Status == model.WorkflowStatusCodes.CANCELED
	}, 2*time.Second, 15*time.Millisecond)
}

func TestServerServesStaticUI(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><body>YAAF UI</body></html>"), 0o644))

	app, err := NewApplicationWithUI(dir)
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// Root serves index.html
	rec := doRequest(t, h, http.MethodGet, "/", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "YAAF UI")

	// Health and API routes still work
	rec = doRequest(t, h, http.MethodGet, "/health", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	rec = doRequest(t, h, http.MethodGet, "/api/v1/tasks", "")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestServerWorkflowDebugger(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// Verify PAUSED status code in catalog
	rec := doRequest(t, h, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var catalog TaskCatalog
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &catalog))
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, catalog.StatusCodes["PAUSED"])

	// 1. Start debug session on seeded sample-order workflow
	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows/sample-order/debug", `{"orderId":"ORD-DBG","amount":199.5}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var snapResp yaafrest.EntityResponse[*model.DebugSnapshot]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	require.NotNil(t, snapResp.Entity)
	sessionID := snapResp.Entity.SessionId
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snapResp.Entity.Status)
	require.NotNil(t, snapResp.Entity.PausedStep)
	assert.Equal(t, "start", snapResp.Entity.PausedStep.StepId)

	// Step past start
	rec = doRequest(t, h, http.MethodPost, "/api/v1/debug/"+sessionID+"/step", `{}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snapResp.Entity.Status)
	require.NotNil(t, snapResp.Entity.PausedStep)
	assert.Equal(t, "ingest", snapResp.Entity.PausedStep.StepId)

	// Update breakpoints to "summary", then Continue to reach summary
	rec = doRequest(t, h, http.MethodPut, "/api/v1/debug/"+sessionID+"/breakpoints", `{"breakpoints":["summary"]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	rec = doRequest(t, h, http.MethodPost, "/api/v1/debug/"+sessionID+"/continue", ``)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snapResp.Entity.Status)
	require.NotNil(t, snapResp.Entity.PausedStep)
	assert.Equal(t, "summary", snapResp.Entity.PausedStep.StepId)

	// Mock summary step output
	rec = doRequest(t, h, http.MethodPost, "/api/v1/debug/"+sessionID+"/step", `{"hasMock":true,"mockOutput":{"status":"mocked-ok"}}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	assert.Equal(t, model.WorkflowStatusCodes.PAUSED, snapResp.Entity.Status)
	require.NotNil(t, snapResp.Entity.PausedStep)
	assert.Equal(t, "end-fulfilled", snapResp.Entity.PausedStep.StepId)

	// Continue to finish and DELETE session cleanup
	rec = doRequest(t, h, http.MethodPost, "/api/v1/debug/"+sessionID+"/continue", ``)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, snapResp.Entity.Status)
	assert.JSONEq(t, `{"status":"mocked-ok"}`, string(snapResp.Entity.Instance.Output))

	rec = doRequest(t, h, http.MethodDelete, "/api/v1/debug/"+sessionID, ``)
	require.Equal(t, http.StatusOK, rec.Code)

	// 2. Debug an unsaved draft definition via POST /api/v1/debug and abort it mid-run
	draftReq := `{
		"definition": {
			"id": "draft-dbg",
			"name": "Draft Debug",
			"startStepId": "start",
			"steps": [
				{"id": "start", "type": 4, "trigger": 1},
				{"id": "m", "type": 1, "task": "json.map", "config": {"mapping": {"hello": "{{step.who}}"}}},
				{"id": "end", "type": 5}
			],
			"transitions": [
				{"from": "start", "to": "m"},
				{"from": "m", "to": "end"}
			]
		},
		"input": {"who": "world"},
		"breakpoints": ["m"],
		"runToBreakpoint": true
	}`
	rec = doRequest(t, h, http.MethodPost, "/api/v1/debug", draftReq)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	require.NotNil(t, snapResp.Entity.PausedStep)
	assert.Equal(t, "m", snapResp.Entity.PausedStep.StepId)

	rec = doRequest(t, h, http.MethodDelete, "/api/v1/debug/"+snapResp.Entity.SessionId, ``)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapResp))
	assert.Equal(t, model.WorkflowStatusCodes.CANCELED, snapResp.Entity.Status)
}

func TestServerTemplatesCRUDAndFilter(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// 1. List all 12 seeded templates across Action and Event
	rec := doRequest(t, h, http.MethodGet, "/api/v1/templates", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var listResp yaafrest.EntitiesResponse[*model.WorkflowTemplate]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.Equal(t, 12, listResp.Total)
	seenCats := map[string]int{}
	for _, tpl := range listResp.List {
		seenCats[tpl.Category]++
		assert.NotEmpty(t, tpl.Name)
		assert.NotEmpty(t, tpl.Description)
		assert.NotEmpty(t, tpl.Vendor)
		assert.NotEmpty(t, tpl.Config)
	}
	assert.Equal(t, map[string]int{"Action": 5, "Event": 7}, seenCats)

	// 1b. Fetch embedded PNG images for seeded templates and 404 for unknown template ID
	for _, tplID := range []string{"checkpoint-quantum", "microsoft-sentinel", "alienvault-usm", "singularity-ai-siem"} {
		rec = doRequest(t, h, http.MethodGet, "/api/v1/templates/"+tplID+"/image", "")
		require.Equal(t, http.StatusOK, rec.Code, "template %s image status", tplID)
		assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
		assert.True(t, len(rec.Body.Bytes()) > 8)
		assert.Equal(t, []byte{0x89, 'P', 'N', 'G'}, rec.Body.Bytes()[:4])
	}

	rec = doRequest(t, h, http.MethodGet, "/api/v1/templates/unknown-id/image", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// 2. Filter by category and vendor
	rec = doRequest(t, h, http.MethodGet, "/api/v1/templates?category=Event", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.Equal(t, 7, listResp.Total)
	for _, tpl := range listResp.List {
		assert.Equal(t, model.TemplateCategories.EVENT, tpl.Category)
	}

	rec = doRequest(t, h, http.MethodGet, "/api/v1/templates?vendor=checkpoint", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.Equal(t, 1, listResp.Total)
	assert.Equal(t, "checkpoint-quantum", listResp.List[0].Id)

	// 3. Reject invalid category on POST
	invalidPayload := `{
		"id": "tpl-bad-cat",
		"name": "Bad Category",
		"category": "Bogus",
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "end", "type": 5}
		],
		"transitions": [{"from": "start", "to": "end"}]
	}`
	rec = doRequest(t, h, http.MethodPost, "/api/v1/templates", invalidPayload)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// 4. Create, get, update, and delete template
	createPayload := `{
		"id": "tpl-custom-action",
		"name": "Custom Webhook Action",
		"description": "Triggers a custom HTTP webhook action",
		"category": "Action",
		"vendor": "CustomAPI",
		"config": [{"key": "endpointUrl", "value": "https://example.com/hook"}],
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "call", "type": 1, "task": "http.request", "httpConfig": {"verb": "POST", "endpoint": "{{config.endpointUrl}}"}},
			{"id": "end", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "call"},
			{"from": "call", "to": "end"}
		]
	}`
	rec = doRequest(t, h, http.MethodPost, "/api/v1/templates", createPayload)
	require.Equal(t, http.StatusCreated, rec.Code)
	var tplResp yaafrest.EntityResponse[*model.WorkflowTemplate]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tplResp))
	require.NotNil(t, tplResp.Entity)
	assert.Equal(t, "Action", tplResp.Entity.Category)
	assert.Equal(t, "CustomAPI", tplResp.Entity.Vendor)

	rec = doRequest(t, h, http.MethodGet, "/api/v1/templates/tpl-custom-action", "")
	require.Equal(t, http.StatusOK, rec.Code)

	updatePayload := `{
		"name": "Updated Custom Action",
		"description": "Updated description",
		"category": "Event",
		"vendor": "CustomAPI v2",
		"config": [{"key": "endpointUrl", "value": "https://example.com/v2/hook"}],
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "call", "type": 1, "task": "http.request", "httpConfig": {"verb": "POST", "endpoint": "{{config.endpointUrl}}"}},
			{"id": "end", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "call"},
			{"from": "call", "to": "end"}
		]
	}`
	rec = doRequest(t, h, http.MethodPut, "/api/v1/templates/tpl-custom-action", updatePayload)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tplResp))
	assert.Equal(t, "Event", tplResp.Entity.Category)
	assert.Equal(t, "CustomAPI v2", tplResp.Entity.Vendor)

	rec = doRequest(t, h, http.MethodDelete, "/api/v1/templates/tpl-custom-action", "")
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doRequest(t, h, http.MethodGet, "/api/v1/templates/tpl-custom-action", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestServerConfigAndIdempotentSeeding(t *testing.T) {
	t.Setenv("PORT", "9095")
	t.Setenv("UI_DIR", "/app/ui")
	t.Setenv("DATABASE_URI", "postgresql://wfuser:s3cr3t@10.0.0.5:5432/workflow?sslmode=disable")
	t.Setenv("WF_SHARD_KEY", "tenant-a")
	t.Setenv("SEED_DATA", "false")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_JSON_FORMAT", "true")

	cfg := LoadServerConfigFromEnv()
	assert.Equal(t, 9095, cfg.Port)
	assert.Equal(t, "/app/ui", cfg.UIDir)
	assert.Equal(t, "postgresql://wfuser:s3cr3t@10.0.0.5:5432/workflow?sslmode=disable", cfg.DatabaseURI)
	assert.Equal(t, "tenant-a", cfg.ShardKey)
	assert.False(t, cfg.SeedData)
	assert.Equal(t, "DEBUG", cfg.LogLevel)
	assert.True(t, cfg.LogJSONFormat)

	assert.Equal(t,
		"postgresql://wfuser:xxxxx@10.0.0.5:5432/workflow?sslmode=disable",
		redactURI("postgresql://wfuser:s3cr3t@10.0.0.5:5432/workflow?sslmode=disable"),
	)

	// SEED_DATA=false starts empty
	app, err := NewApplicationWithConfig(ServerConfig{SeedData: false})
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	defs, totalDefs, err := app.wfServer.Service().ListDefinitions(context.Background(), "", 1, 50)
	require.NoError(t, err)
	assert.Equal(t, 0, totalDefs)
	assert.Empty(t, defs)

	tmpls, totalTmpls, err := app.wfServer.Service().ListTemplates(context.Background(), "", "", "", 1, 50)
	require.NoError(t, err)
	assert.Equal(t, 0, totalTmpls)
	assert.Empty(t, tmpls)

	// Running seed functions twice against the same store is idempotent
	require.NoError(t, wfserver.SeedSampleWorkflows(context.Background(), app.wfServer.Service()))
	require.NoError(t, wfserver.SeedSampleWorkflows(context.Background(), app.wfServer.Service()))
	require.NoError(t, wfserver.SeedTemplatesFromFS(context.Background(), app.wfServer.Service(), embeddedTemplateFS, "templates/*.json"))
	require.NoError(t, wfserver.SeedTemplatesFromFS(context.Background(), app.wfServer.Service(), embeddedTemplateFS, "templates/*.json"))

	_, totalDefs, err = app.wfServer.Service().ListDefinitions(context.Background(), "", 1, 50)
	require.NoError(t, err)
	assert.Equal(t, 2, totalDefs)

	_, totalTmpls, err = app.wfServer.Service().ListTemplates(context.Background(), "", "", "", 1, 50)
	require.NoError(t, err)
	assert.Equal(t, 12, totalTmpls)

	// Invalid database URI scheme fails fast with a descriptive error
	_, err = NewApplicationWithConfig(ServerConfig{DatabaseURI: "mysql://user:pass@localhost:3306/wf"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported database URI scheme")
}

func TestServerEntityChangeTriggerEndToEnd(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// Publish an ENTITY-{table}-{key} creation message matching the seeded "sample-order" workflow
	// (INITIAL trigger: ENTITY_CHANGE, entityName: "Order", events: ["create"])
	err = app.wfServer.MessageBus().Publish(context.Background(), &messaging.EntityMessage{
		BaseMessage: messaging.BaseMessage{
			MsgTopic:     "ENTITY-orders-",
			MsgOpCode:    int(entity.AddEntity),
			MsgAddressee: "Order",
			MsgSessionId: "ORD-777",
		},
		MsgPayload: map[string]any{
			"id":      "ORD-777",
			"orderId": "ORD-777",
			"amount":  250.0,
		},
	})
	require.NoError(t, err)

	var listResp yaafrest.EntitiesResponse[*model.WorkflowInstance]
	require.Eventually(t, func() bool {
		rec := doRequest(t, h, http.MethodGet, "/api/v1/instances?workflowId=sample-order&status=3", "")
		if rec.Code != http.StatusOK {
			return false
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
			return false
		}
		return listResp.Total == 1
	}, 2*time.Second, 20*time.Millisecond)

	inst := listResp.List[0]
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"status":"fulfilled","orderId":"ORD-777","receiptId":"RCPT-ORD-777","warehouse":"US-EAST-1"}`, string(inst.Output))
	assert.Equal(t, "create", inst.Context["triggerAction"])
	assert.Equal(t, "Order", inst.Context["triggerEntity"])
	assert.Equal(t, "ORD-777", inst.Context["triggerEntityId"])
}

func TestServerTimeSchedulerTrigger(t *testing.T) {
	app, err := NewApplication()
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()

	// Create a TIME-triggered workflow running every 1 second via interval mode
	payload := `{
		"id": "scheduled-heartbeat",
		"name": "Scheduled Heartbeat",
		"startStepId": "start",
		"steps": [
			{
				"id": "start",
				"name": "Every 1s",
				"type": 4,
				"trigger": 3,
				"config": {
					"scheduleMode": "interval",
					"intervalSec": 1,
					"timezone": "UTC",
					"enabled": true,
					"sampleInput": "{\"job\":\"ping\"}"
				}
			},
			{
				"id": "echo",
				"name": "Echo Ping",
				"type": 1,
				"task": "json.map",
				"config": {
					"mapping": {
						"job": "$.job",
						"triggerType": "ctx.triggerType",
						"scheduleMode": "ctx.scheduleMode"
					}
				}
			},
			{"id": "end", "name": "Done", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "echo"},
			{"from": "echo", "to": "end"}
		]
	}`
	rec := doRequest(t, h, http.MethodPost, "/api/v1/workflows", payload)
	require.Equal(t, http.StatusCreated, rec.Code)

	var listResp yaafrest.EntitiesResponse[*model.WorkflowInstance]
	require.Eventually(t, func() bool {
		r := doRequest(t, h, http.MethodGet, "/api/v1/instances?workflowId=scheduled-heartbeat&status=3", "")
		if r.Code != http.StatusOK {
			return false
		}
		if err := json.Unmarshal(r.Body.Bytes(), &listResp); err != nil {
			return false
		}
		return listResp.Total >= 1
	}, 4*time.Second, 50*time.Millisecond)

	inst := listResp.List[0]
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"job":"ping","triggerType":"TIME","scheduleMode":"interval"}`, string(inst.Output))
	assert.Equal(t, "TIME", inst.Context["triggerType"])
	assert.Equal(t, "interval", inst.Context["scheduleMode"])
}

func TestServerTaskConnectivityVisibilityAndExecution(t *testing.T) {
	taskDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = taskDB.Close() }()

	taskBus, err := messaging.NewInMemoryMessageBus()
	require.NoError(t, err)
	defer func() { _ = taskBus.Close() }()

	taskCache, err := database.NewInMemoryDataCache()
	require.NoError(t, err)
	defer func() { _ = taskCache.Close() }()

	// 1. Selective injection: only TaskDataCache provided -> cache.op visible, db.query visible via main DB fallback, mq.publish hidden.
	cacheOnlyApp, err := NewApplicationWithConfig(ServerConfig{
		SeedData:      false,
		TaskDataCache: taskCache,
	})
	require.NoError(t, err)
	defer func() { _ = cacheOnlyApp.Close(context.Background()) }()

	rec := doRequest(t, cacheOnlyApp.server.Handler(), http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var cat TaskCatalog
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &cat))
	assert.Contains(t, cat.Tasks, "cache.op")
	assert.Contains(t, cat.Tasks, "db.query")
	assert.NotContains(t, cat.Tasks, "mq.publish")

	// 2. Full injection of TaskDatabase, TaskMessageBus, and TaskDataCache -> all three visible and runnable.
	fullApp, err := NewApplicationWithConfig(ServerConfig{
		SeedData:       false,
		TaskDatabase:   taskDB,
		TaskMessageBus: taskBus,
		TaskDataCache:  taskCache,
	})
	require.NoError(t, err)
	defer func() { _ = fullApp.Close(context.Background()) }()

	h := fullApp.server.Handler()
	rec = doRequest(t, h, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &cat))
	assert.Contains(t, cat.Tasks, "cache.op")
	assert.Contains(t, cat.Tasks, "db.query")
	assert.Contains(t, cat.Tasks, "mq.publish")

	// Run a cache.op workflow end-to-end through the server API using engine-injected TaskDataCache.
	cacheWF := `{
		"id": "cache-roundtrip",
		"name": "Cache Roundtrip",
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "set", "type": 1, "task": "cache.op", "cacheConfig": {"operation": "SET", "key": "greeting", "value": "hello"}},
			{"id": "get", "type": 1, "task": "cache.op", "cacheConfig": {"operation": "GET", "key": "greeting"}},
			{"id": "end", "type": 5}
		],
		"transitions": [
			{"from": "start", "to": "set"},
			{"from": "set", "to": "get"},
			{"from": "get", "to": "end"}
		]
	}`
	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows", cacheWF)
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = doRequest(t, h, http.MethodPost, "/api/v1/workflows/cache-roundtrip/run", `{}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var runResp yaafrest.EntityResponse[*model.WorkflowInstance]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runResp))
	require.NotNil(t, runResp.Entity)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, runResp.Entity.Status)
	assert.JSONEq(t, `{"operation":"GET","key":"greeting","found":true,"value":"hello"}`, string(runResp.Entity.Output))
}

func TestServerSeparateInstanceDatabase(t *testing.T) {
	instDB, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = instDB.Close() }()

	app, err := NewApplicationWithConfig(ServerConfig{
		SeedData:         true,
		InstanceDatabase: instDB,
	})
	require.NoError(t, err)
	defer func() { _ = app.Close(context.Background()) }()

	h := app.server.Handler()
	rec := doRequest(t, h, http.MethodPost, "/api/v1/workflows/sample-order/run", `{"orderId":"ORD-SEP","amount":50}`)
	require.Equal(t, http.StatusOK, rec.Code)

	var runResp yaafrest.EntityResponse[*model.WorkflowInstance]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runResp))
	require.NotNil(t, runResp.Entity)

	inMain, err := app.wfServer.Database().Exists(context.Background(), model.NewWorkflowInstance, runResp.Entity.Id)
	require.NoError(t, err)
	assert.False(t, inMain)

	inInst, err := instDB.Exists(context.Background(), model.NewWorkflowInstance, runResp.Entity.Id)
	require.NoError(t, err)
	assert.True(t, inInst)
}

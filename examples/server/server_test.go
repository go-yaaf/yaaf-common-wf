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

	yaafrest "github.com/go-yaaf/yaaf-common/rest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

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

	// Health check
	rec := doRequest(t, h, http.MethodGet, "/health", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))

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
	assert.Contains(t, catalog.Tasks, "json.map")
	assert.Contains(t, catalog.Tasks, "template.render")
	assert.Contains(t, catalog.Tasks, "notify.slack")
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

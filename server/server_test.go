package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

func doReq(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var buf *bytes.Buffer
	if body != "" {
		buf = bytes.NewBufferString(body)
	} else {
		buf = &bytes.Buffer{}
	}
	req := httptest.NewRequest(method, target, buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWorkflowEndpointsRegistrationAcrossHosts(t *testing.T) {
	tmplFS := fstest.MapFS{
		"templates/sample-logo.png": &fstest.MapFile{
			Data: []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a},
		},
	}

	ws, err := NewWorkflowServer(Config{
		SeedWorkflows:         true,
		EnableScheduler:       false,
		EnableTriggerListener: false,
		TemplateFS:            tmplFS,
	})
	require.NoError(t, err)
	defer func() { _ = ws.Close(context.Background()) }()

	// 1. Register on yaaf-common-net/web.Server without route conflicts.
	eps := NewListOfWorkflowRestEndPoints(ws.Service(), WithSkipValidation(web.APIKEY|web.TOKEN))
	require.Len(t, eps, 5)
	require.NotPanics(t, func() {
		web.NewWebServer().AddRESTEndpoints(eps...)
	})

	// 2. Register on a raw Gin engine via RegisterEndpoints.
	rawGin := gin.New()
	RegisterEndpoints(rawGin, NewListOfWorkflowRestEndPoints(ws.Service(), WithBasePath("/custom/v1"))...)
	rec := doReq(t, rawGin, http.MethodGet, "/custom/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var cat TaskCatalog
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &cat))
	assert.Contains(t, cat.Tasks, "http.request")
	assert.Contains(t, cat.Tasks, "db.query")

	// 3. Standalone RestServer with health, CRUD, validate, run, and template image serving.
	restSrv := NewRestServer().AddRESTEndpoints(
		append([]web.RestEndpoint{NewHealthEndpoint()}, NewListOfWorkflowRestEndPoints(ws.Service())...)...,
	)
	h := restSrv.Handler()

	rec = doReq(t, h, http.MethodGet, "/health", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))

	rec = doReq(t, h, http.MethodGet, "/api/v1/workflows", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var listResp yaafrest.EntitiesResponse[*model.WorkflowDefinition]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.GreaterOrEqual(t, len(listResp.List), 2)

	rec = doReq(t, h, http.MethodPost, "/api/v1/workflows/sample-order/run", `{"orderId":"ORD-SRV","amount":75}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var runResp yaafrest.EntityResponse[*model.WorkflowInstance]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runResp))
	require.NotNil(t, runResp.Entity)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, runResp.Entity.Status)

	rec = doReq(t, h, http.MethodGet, "/api/v1/templates/sample-logo/image", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, rec.Body.Bytes())
}

func TestRestServerBodyLimitTraversalAndPanicSanitization(t *testing.T) {
	ws, err := NewWorkflowServer(Config{SeedWorkflows: false})
	require.NoError(t, err)
	defer func() { _ = ws.Close(context.Background()) }()

	uiDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(uiDir, "index.html"), []byte("<html>spa</html>"), 0o600))
	secretOutside := filepath.Join(filepath.Dir(uiDir), "outside-secret.txt")
	require.NoError(t, os.WriteFile(secretOutside, []byte("DO-NOT-SERVE"), 0o600))
	t.Cleanup(func() { _ = os.Remove(secretOutside) })

	restSrv := NewRestServer().
		AddRESTEndpoints(NewListOfWorkflowRestEndPoints(ws.Service())...).
		MountStaticUI(uiDir)
	restSrv.Engine().GET("/panic-test", func(_ *gin.Context) {
		panic("sensitive internal secret trace")
	})
	h := restSrv.Handler()

	// 1. Oversized request body (> 10 MiB) returns 413 Request Entity Too Large.
	huge := `{"data":"` + strings.Repeat("a", (10<<20)+1024) + `"}`
	rec := doReq(t, h, http.MethodPost, "/api/v1/workflows", huge)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)

	// 2. Path traversal attempt is rejected (400) or falls back safely to index.html and never serves outside files.
	rec = doReq(t, h, http.MethodGet, "/../outside-secret.txt", "")
	assert.Contains(t, []int{http.StatusOK, http.StatusBadRequest, http.StatusNotFound}, rec.Code)
	assert.NotContains(t, rec.Body.String(), "DO-NOT-SERVE")

	// 3. Panic recovery returns generic error without leaking panic details.
	rec = doReq(t, h, http.MethodGet, "/panic-test", "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "sensitive internal secret trace")
	assert.Contains(t, rec.Body.String(), "internal server error")
}

func TestRestServerCORSPolicyConflictAndSecretRedaction(t *testing.T) {
	ws, err := NewWorkflowServer(Config{SeedWorkflows: false})
	require.NoError(t, err)
	defer func() { _ = ws.Close(context.Background()) }()

	// 1. Explicit allowlist echoes matching Origin with Vary: Origin and omits others.
	allowlistSrv := NewRestServer(WithAllowedOrigins("https://console.example.com")).
		AddRESTEndpoints(NewHealthEndpoint())
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://console.example.com")
	rec := httptest.NewRecorder()
	allowlistSrv.Handler().ServeHTTP(rec, req)
	assert.Equal(t, "https://console.example.com", rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, rec.Header().Values("Vary"), "Origin")

	reqBad := httptest.NewRequest(http.MethodGet, "/health", nil)
	reqBad.Header.Set("Origin", "https://evil.example.com")
	recBad := httptest.NewRecorder()
	allowlistSrv.Handler().ServeHTTP(recBad, reqBad)
	assert.Empty(t, recBad.Header().Get("Access-Control-Allow-Origin"))

	// 2. Wildcard opt-in sets Access-Control-Allow-Origin: *.
	wildSrv := NewRestServer(WithAllowedOrigins("*")).
		AddRESTEndpoints(NewHealthEndpoint())
	recWild := doReq(t, wildSrv.Handler(), http.MethodGet, "/health", "")
	assert.Equal(t, "*", recWild.Header().Get("Access-Control-Allow-Origin"))

	// 3. Duplicate workflow & template creation return 409 Conflict, and secrets are redacted/preserved.
	apiSrv := NewRestServer().AddRESTEndpoints(NewListOfWorkflowRestEndPoints(ws.Service())...)
	h := apiSrv.Handler()

	defBody := `{
		"id": "wf-secret-test",
		"name": "Secret Test",
		"startStepId": "start",
		"config": [{"key": "api_key", "value": "top-secret-key"}, {"key": "region", "value": "us-east-1"}],
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "call", "type": 1, "task": "http.request", "httpConfig": {"verb": "GET", "endpoint": "https://api.example.com", "headers": {"Authorization": "Bearer live-tok", "X-Trace": "t1"}}},
			{"id": "end", "type": 5}
		],
		"transitions": [{"from": "start", "to": "call"}, {"from": "call", "to": "end"}]
	}`
	rec = doReq(t, h, http.MethodPost, "/api/v1/workflows", defBody)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.NotContains(t, rec.Body.String(), "top-secret-key")
	assert.NotContains(t, rec.Body.String(), "live-tok")
	assert.Contains(t, rec.Body.String(), "••••••••")

	// Duplicate POST returns 409 Conflict.
	rec = doReq(t, h, http.MethodPost, "/api/v1/workflows", defBody)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// PUT with redacted placeholders preserves original stored secrets.
	updateBody := `{
		"id": "wf-secret-test",
		"name": "Secret Test Updated",
		"startStepId": "start",
		"config": [{"key": "api_key", "value": "••••••••"}, {"key": "region", "value": "eu-west-1"}],
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "call", "type": 1, "task": "http.request", "httpConfig": {"verb": "GET", "endpoint": "https://api.example.com", "headers": {"Authorization": "••••••••", "X-Trace": "t2"}}},
			{"id": "end", "type": 5}
		],
		"transitions": [{"from": "start", "to": "call"}, {"from": "call", "to": "end"}]
	}`
	rec = doReq(t, h, http.MethodPut, "/api/v1/workflows/wf-secret-test", updateBody)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "top-secret-key")
	assert.NotContains(t, rec.Body.String(), "live-tok")

	rawStored, err := ws.Engine().GetDefinition(context.Background(), "wf-secret-test")
	require.NoError(t, err)
	assert.Equal(t, "top-secret-key", rawStored.Config[0].Value)
	assert.Equal(t, "eu-west-1", rawStored.Config[1].Value)
	assert.Equal(t, "Bearer live-tok", rawStored.Steps[1].HttpConfig.Headers["Authorization"])
	assert.Equal(t, "t2", rawStored.Steps[1].HttpConfig.Headers["X-Trace"])

	// Duplicate template POST returns 409 Conflict.
	tmplBody := `{
		"id": "tpl-conflict",
		"name": "Conflict Template",
		"category": "Action",
		"startStepId": "start",
		"steps": [
			{"id": "start", "type": 4, "trigger": 1},
			{"id": "end", "type": 5}
		],
		"transitions": [{"from": "start", "to": "end"}]
	}`
	rec = doReq(t, h, http.MethodPost, "/api/v1/templates", tmplBody)
	require.Equal(t, http.StatusCreated, rec.Code)
	rec = doReq(t, h, http.MethodPost, "/api/v1/templates", tmplBody)
	assert.Equal(t, http.StatusConflict, rec.Code)
}

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))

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

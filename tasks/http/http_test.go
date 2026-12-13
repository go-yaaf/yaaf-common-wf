package httptask_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	httptask "github.com/go-yaaf/yaaf-common-wf/tasks/http"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL())

	engine, err := workflow.NewEngine(reg, store)
	require.NoError(t, err)
	return engine
}

func TestHTTPTaskPostJSONAndConditionalRoute(t *testing.T) {
	var capturedMethod, capturedURL, capturedAuth, capturedContentType, capturedBody string

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			capturedMethod = req.Method
			capturedURL = req.URL.String()
			capturedAuth = req.Header.Get("Authorization")
			capturedContentType = req.Header.Get("Content-Type")
			b, _ := io.ReadAll(req.Body)
			capturedBody = string(b)

			return &http.Response{
				StatusCode: http.StatusCreated,
				Status:     "201 Created",
				Header:     http.Header{"X-Request-Id": []string{"req-123"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"ord-77","ok":true}`)),
			}, nil
		}),
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(httptask.TaskName, httptask.New(client))
	reg.MustRegister("handle.created", func(_ context.Context, in json.RawMessage) (json.RawMessage, error) {
		var resp httptask.Response
		if err := json.Unmarshal(in, &resp); err != nil {
			return nil, err
		}
		return resp.Body, nil
	})

	def, err := workflow.NewBuilder("http-demo", "HTTP Demo").
		Config(httptask.ConfigHeaders, entity.Json{
			"Authorization": "Bearer secret-token",
		}).
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("create-order", httptask.TaskName,
			workflow.WithConfig(httptask.ConfigMethod, "POST"),
			workflow.WithConfig(httptask.ConfigEndpoint, "https://api.example.com/v1/orders"),
			workflow.WithConfig(httptask.ConfigBody, entity.Json{"item": "book", "qty": 2}),
		).
		AddCondition("check-status").
		AddTask("extract-body", "handle.created").
		AddFinal("end").
		Chain("start", "create-order", "check-status").
		ConnectWhen("check-status", "extract-body", "statusCode == 201").
		ConnectDefault("check-status", "end").
		Connect("extract-body", "end").
		Build()
	require.NoError(t, err)

	rawDef, err := workflow.ToJSON(def)
	require.NoError(t, err)
	reloaded, err := workflow.FromJSON(rawDef)
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), reloaded, json.RawMessage(`{}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.Equal(t, "POST", capturedMethod)
	assert.Equal(t, "https://api.example.com/v1/orders", capturedURL)
	assert.Equal(t, "Bearer secret-token", capturedAuth)
	assert.Equal(t, "application/json", capturedContentType)
	assert.JSONEq(t, `{"item":"book","qty":2}`, capturedBody)
	assert.JSONEq(t, `{"id":"ord-77","ok":true}`, string(inst.Output))
}

func TestHTTPTaskPlainTextResponseAndFailOnErrorStatus(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/fail") {
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Status:     "500 Internal Server Error",
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader("server error")),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{"Content-Type": []string{"text/plain"}},
				Body:       io.NopCloser(strings.NewReader("pong")),
			}, nil
		}),
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(httptask.TaskName, httptask.New(client))
	engine := newTestEngine(t, reg)

	getDef, err := workflow.NewBuilder("ping", "Ping").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("ping", httptask.TaskName,
			workflow.WithConfig(httptask.ConfigEndpoint, "https://api.example.com/ping"),
			workflow.WithConfig(httptask.ConfigHeaders, []string{"X-Custom: yes"}),
		).
		AddFinal("end").
		Chain("start", "ping", "end").
		Build()
	require.NoError(t, err)

	inst, err := engine.Run(context.Background(), getDef, nil)
	require.NoError(t, err)
	var resp httptask.Response
	require.NoError(t, json.Unmarshal(inst.Output, &resp))
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, `"pong"`, string(resp.Body))

	failDef, err := workflow.NewBuilder("fail-http", "Fail HTTP").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("call", httptask.TaskName,
			workflow.WithConfig(httptask.ConfigMethod, "GET"),
			workflow.WithConfig(httptask.ConfigEndpoint, "https://api.example.com/fail"),
			workflow.WithConfig(httptask.ConfigFailOnErrorStatus, true),
		).
		AddFinal("end").
		Chain("start", "call", "end").
		Build()
	require.NoError(t, err)

	inst, err = engine.Run(context.Background(), failDef, nil)
	require.Error(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
}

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
	httptask "github.com/go-yaaf/yaaf-common-wf/tasks/http"
	"github.com/go-yaaf/yaaf-common-wf/tasks/netguard"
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

	engine, err := workflow.NewEngine(reg, workflow.WithDatabase(db))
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
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("create-order", httptask.TaskName,
			workflow.WithConfig(httptask.ConfigHeaders, entity.Json{
				"Authorization": "Bearer secret-token",
			}),
			workflow.WithConfig(httptask.ConfigMethod, "POST"),
			workflow.WithConfig(httptask.ConfigEndpoint, "https://api.example.com/v1/orders"),
			workflow.WithConfig(httptask.ConfigBody, entity.Json{"item": "book", "qty": 2}),
		).
		AddTask("extract-body", "handle.created").
		AddFinal("end").
		Connect("start", "create-order").
		ConnectWhen("create-order", "extract-body", "statusCode == 201").
		ConnectDefault("create-order", "end").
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

func TestHTTPTaskTypedConfigWithRuntimePlaceholders(t *testing.T) {
	var capturedMethod, capturedURL, capturedAuth, capturedTenant, capturedBody string

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			capturedMethod = req.Method
			capturedURL = req.URL.String()
			capturedAuth = req.Header.Get("Authorization")
			capturedTenant = req.Header.Get("X-Tenant")
			b, _ := io.ReadAll(req.Body)
			capturedBody = string(b)

			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader(`{"updated":true}`)),
			}, nil
		}),
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(httptask.TaskName, httptask.New(client))
	reg.MustRegister("prepare", func(ctx context.Context, in json.RawMessage) (json.RawMessage, error) {
		workflow.SetVar(ctx, "authToken", "tok-999")
		workflow.SetVar(ctx, "tenant", "acme")
		workflow.SetVar(ctx, "approved", true)
		return in, nil
	})

	def, err := workflow.NewBuilder("http-typed", "Typed HTTP with Placeholders").
		Config("apiHost", "https://api.acme.io").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("prepare", "prepare").
		AddTask("update-order", httptask.TaskName,
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.PUT,
				Endpoint: "{{config.apiHost}}/v1/orders/{{step.orderId}}",
				Headers: map[string]string{
					"Authorization": "Bearer {{ctx.authToken}}",
					"X-Tenant":      "{{tenant}}",
				},
				Body:              `{"status":"{{status}}","orderId":"{{orderId}}","amount":{{step.amount}},"approved":{{ctx.approved}},"items":{{step.items}}}`,
				FailOnErrorStatus: true,
			}),
		).
		AddFinal("end").
		Chain("start", "prepare", "update-order", "end").
		Build()
	require.NoError(t, err)

	// Verify JSON serialization round-trip preserves typed HttpConfig
	raw, err := workflow.ToJSON(def)
	require.NoError(t, err)
	reloaded, err := workflow.FromJSON(raw)
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), reloaded, json.RawMessage(`{"orderId":"ORD-88","status":"shipped","amount":149.99,"items":["A","B"]}`))
	require.NoError(t, err)

	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.Equal(t, "PUT", capturedMethod)
	assert.Equal(t, "https://api.acme.io/v1/orders/ORD-88", capturedURL)
	assert.Equal(t, "Bearer tok-999", capturedAuth)
	assert.Equal(t, "acme", capturedTenant)
	assert.JSONEq(t, `{"status":"shipped","orderId":"ORD-88","amount":149.99,"approved":true,"items":["A","B"]}`, capturedBody)
}

func TestHTTPTaskDefaultClientBlocksGCPMetadataSSRF(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	reg.MustRegister(httptask.TaskName, httptask.Task)
	engine := newTestEngine(t, reg)

	def, err := workflow.NewBuilder("ssrf-attack", "SSRF Metadata Attack").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("steal", httptask.TaskName,
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     model.HttpVerbs.GET,
				Endpoint: "http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token",
				Headers: map[string]string{
					"Metadata-Flavor": "Google",
				},
			}),
		).
		AddFinal("end").
		Chain("start", "steal", "end").
		Build()
	require.NoError(t, err)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
	require.Error(t, err)
	require.ErrorIs(t, err, netguard.ErrBlockedRequest)
	assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
}

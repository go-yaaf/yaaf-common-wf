package aitask_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	aitask "github.com/go-yaaf/yaaf-common-wf/tasks/ai"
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

	st, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, st.InitDDL())

	eng, err := workflow.NewEngine(reg, st)
	require.NoError(t, err)
	return eng
}

func TestAIProvidersAndJSONOutput(t *testing.T) {
	t.Run("OpenAI JSON response with placeholder substitution", func(t *testing.T) {
		var authHdr string
		var gotBody map[string]any
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				authHdr = r.Header.Get("Authorization")
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &gotBody)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"sentiment\":\"positive\",\"priority\":1}"}}],"usage":{"total_tokens":25}}`)),
				}, nil
			}),
		}

		reg := workflow.NewTaskRegistry()
		reg.MustRegister(aitask.TaskName, aitask.New(client))

		def, err := workflow.NewBuilder("ai-openai", "OpenAI Test").
			Config("aiKey", "sk-test-123").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("classify", aitask.TaskName,
				workflow.WithAiConfig(model.AiTaskConfig{
					Provider:     "openai",
					Endpoint:     "https://mock.openai.local/v1/chat/completions",
					ApiKey:       "{{config.aiKey}}",
					Model:        "gpt-4o-mini",
					SystemPrompt: "Respond with JSON.",
					UserPrompt:   "Classify ticket: {{step.subject}}",
					JsonResponse: true,
				}),
				workflow.WithSetContext("sentiment", "$.data.sentiment"),
			).
			AddFinal("end").
			Chain("start", "classify", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"subject":"Love the fast shipping!"}`))
		require.NoError(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
		assert.Equal(t, "Bearer sk-test-123", authHdr)
		assert.Equal(t, "gpt-4o-mini", gotBody["model"])
		assert.Equal(t, "positive", inst.Context["sentiment"])
	})

	t.Run("Gemini and Anthropic providers", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Host {
				case "mock.gemini.local":
					assert.Equal(t, "gem-key", r.Header.Get("x-goog-api-key"))
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"parts":[{"text":"Gemini OK"}]}}]}`)),
					}, nil
				case "mock.anthropic.local":
					assert.Equal(t, "ant-key", r.Header.Get("x-api-key"))
					assert.Equal(t, "2023-06-01", r.Header.Get("anthropic-version"))
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"content":[{"type":"text","text":"Claude OK"}]}`)),
					}, nil
				default:
					return &http.Response{
						StatusCode: http.StatusNotFound,
						Body:       io.NopCloser(strings.NewReader(`{}`)),
					}, nil
				}
			}),
		}

		reg := workflow.NewTaskRegistry()
		reg.MustRegister(aitask.TaskName, aitask.New(client))

		def, err := workflow.NewBuilder("ai-multi", "Multi Provider").
			AddInitial("start", model.TriggerTypeCodes.MANUAL).
			AddTask("gem", aitask.TaskName, workflow.WithAiConfig(model.AiTaskConfig{
				Provider:   "gemini",
				Endpoint:   "https://mock.gemini.local/v1beta/models/gemini-2.5-flash:generateContent",
				ApiKey:     "gem-key",
				Model:      "gemini-2.5-flash",
				UserPrompt: "Ping",
			})).
			AddTask("cl", aitask.TaskName, workflow.WithAiConfig(model.AiTaskConfig{
				Provider:   "anthropic",
				Endpoint:   "https://mock.anthropic.local/v1/messages",
				ApiKey:     "ant-key",
				Model:      "claude-sonnet-4-5",
				UserPrompt: "Prev: {{step.text}}",
			})).
			AddFinal("end").
			Chain("start", "gem", "cl", "end").
			Build()
		require.NoError(t, err)

		engine := newTestEngine(t, reg)
		inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
		require.NoError(t, err)
		assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
		assert.Contains(t, string(inst.Output), `"text":"Claude OK"`)
	})
}

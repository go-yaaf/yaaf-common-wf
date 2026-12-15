package notify_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/tasks/notify"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestNotifyWebhookSlackAndTeams(t *testing.T) {
	var (
		mu       sync.Mutex
		captured = make(map[string]string)
	)

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			captured[req.URL.Path] = string(b)
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader("ok")),
			}, nil
		}),
	}

	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL())

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(notify.TaskWebhook, notify.NewWebhook(client))
	reg.MustRegister(notify.TaskSlack, notify.NewSlack(client))
	reg.MustRegister(notify.TaskTeams, notify.NewTeams(client))

	def, err := workflow.NewBuilder("notify-all", "Notify All Channels").
		Config("slackChannel", "#ops").
		Context("version", "v1.0").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddFork("fanout").
		AddTask("webhook", notify.TaskWebhook,
			workflow.WithConfig(notify.ConfigURL, "https://hooks.example.com/webhook"),
			workflow.WithConfig(notify.ConfigPayload, entity.Json{"event": "deployed"}),
		).
		AddTask("slack", notify.TaskSlack,
			workflow.WithConfig(notify.ConfigURL, "https://hooks.example.com/slack"),
			workflow.WithConfig(notify.ConfigTitle, "Deploy"),
			workflow.WithConfig(notify.ConfigMessage, "{{ctx.version}} is live"),
			workflow.WithConfig(notify.ConfigChannel, "{{config.slackChannel}}"),
		).
		AddTask("teams", notify.TaskTeams,
			workflow.WithConfig(notify.ConfigURL, "https://hooks.example.com/teams"),
			workflow.WithConfig(notify.ConfigTitle, "Deploy"),
			workflow.WithConfig(notify.ConfigMessage, "{{ctx.version}} is live"),
			workflow.WithConfig(notify.ConfigThemeColor, "2EB886"),
		).
		AddJoin("done").
		AddFinal("end").
		Connect("start", "fanout").
		Connect("fanout", "webhook").
		Connect("fanout", "slack").
		Connect("fanout", "teams").
		Connect("webhook", "done").
		Connect("slack", "done").
		Connect("teams", "done").
		Connect("done", "end").
		Build()
	require.NoError(t, err)

	engine, err := workflow.NewEngine(reg, store)
	require.NoError(t, err)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)

	assert.JSONEq(t, `{"event":"deployed"}`, captured["/webhook"])
	assert.Contains(t, captured["/slack"], `"channel":"#ops"`)
	assert.Contains(t, captured["/slack"], `*Deploy*\nv1.0 is live`)
	assert.Contains(t, captured["/teams"], `"@type":"MessageCard"`)
	assert.Contains(t, captured["/teams"], `"themeColor":"2EB886"`)
}

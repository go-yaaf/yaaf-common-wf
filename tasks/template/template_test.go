package templatetask_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	templatetask "github.com/go-yaaf/yaaf-common-wf/tasks/template"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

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

func TestTemplateTaskHTMLAndJSON(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	reg.MustRegister(templatetask.TaskName, templatetask.Task)
	engine := newTestEngine(t, reg)

	// 1. HTML template with escaping
	htmlDef, err := workflow.NewBuilder("tmpl-html", "HTML Template").
		Config("company", "Acme").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("render", templatetask.TaskName,
			workflow.WithConfig(templatetask.ConfigFormat, "html"),
			workflow.WithConfig(templatetask.ConfigTemplate, "<h1>{{.Config.company}}</h1><p>Hi {{.Input.name}}</p>"),
			workflow.WithConfig(templatetask.ConfigOutputField, "html"),
		).
		AddFinal("end").
		Chain("start", "render", "end").
		Build()
	require.NoError(t, err)

	inst, err := engine.Run(context.Background(), htmlDef, json.RawMessage(`{"name":"Alice <VIP>"}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.JSONEq(t, `{"html":"<h1>Acme</h1><p>Hi Alice &lt;VIP&gt;</p>"}`, string(inst.Output))

	// 2. JSON template with parseJson=true
	jsonDef, err := workflow.NewBuilder("tmpl-json", "JSON Template").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("render", templatetask.TaskName,
			workflow.WithConfig(templatetask.ConfigTemplate, `{"greeting":"Hello {{.Input.name}}","ok":true}`),
			workflow.WithConfig(templatetask.ConfigParseJSON, true),
		).
		AddFinal("end").
		Chain("start", "render", "end").
		Build()
	require.NoError(t, err)

	inst, err = engine.Run(context.Background(), jsonDef, json.RawMessage(`{"name":"Bob"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"greeting":"Hello Bob","ok":true}`, string(inst.Output))

	// 3. Explicit {{config.*}} and {{ctx.*}} placeholders mixed with Go template directives
	phDef, err := workflow.NewBuilder("tmpl-placeholders", "Template Placeholders").
		Config("company", "Acme & Co").
		Context("greetingPrefix", "Welcome").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("render", templatetask.TaskName,
			workflow.WithConfig(templatetask.ConfigFormat, "html"),
			workflow.WithConfig(templatetask.ConfigTemplate, `<p>{{ctx.greetingPrefix}} to {{config.company}}, {{.Input.name}}!</p>`),
		).
		AddFinal("end").
		Chain("start", "render", "end").
		Build()
	require.NoError(t, err)

	inst, err = engine.Run(context.Background(), phDef, json.RawMessage(`{"name":"Alice"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"rendered":"<p>Welcome to Acme &amp; Co, Alice!</p>"}`, string(inst.Output))
}

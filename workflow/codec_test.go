package workflow_test

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func TestTemplateJSONCodecAndLoadFromFS(t *testing.T) {
	def, err := workflow.NewBuilder("tpl-sample-v1", "Sample HTTP Template").
		Version("1.0").
		Description("Sample HTTP template description").
		Config("endpoint", "https://example.com").
		AddInitial("start", model.TriggerTypeCodes.MANUAL, workflow.WithStepName("Start")).
		AddTask("call", "http.request", workflow.WithHttpConfig(model.HttpTaskConfig{
			Verb:     model.HttpVerbs.POST,
			Endpoint: "{{config.endpoint}}/events",
			Body:     `{"ok":true}`,
		})).
		AddFinal("end", workflow.WithStepName("Done")).
		Chain("start", "call", "end").
		Build()
	require.NoError(t, err)

	orig := model.NewTemplateFromDefinition(def, model.TemplateCategories.ACTION, "acme", `{"id":1}`)

	raw, err := workflow.TemplateToJSON(orig)
	require.NoError(t, err)

	decoded, err := workflow.TemplateFromJSON(raw)
	require.NoError(t, err)
	assert.Equal(t, orig.Id, decoded.Id)
	assert.Equal(t, orig.Name, decoded.Name)
	assert.Equal(t, model.TemplateCategories.ACTION, decoded.Category)
	assert.Equal(t, "acme", decoded.Vendor)
	assert.Len(t, decoded.Steps, 3)

	// Invalid JSON and invalid template errors wrap ErrInvalidTemplate
	_, err = workflow.TemplateFromJSON([]byte(`{bad json`))
	require.ErrorIs(t, err, workflow.ErrInvalidTemplate)

	_, err = workflow.TemplateFromJSON([]byte(`{"id":"bad","name":"Bad","category":"Unknown","startStepId":"start","steps":[{"id":"start","type":4,"trigger":1},{"id":"end","type":5}],"transitions":[{"from":"start","to":"end"}]}`))
	require.ErrorIs(t, err, workflow.ErrInvalidTemplate)

	// LoadTemplatesFromFS loads deterministically sorted files matching glob pattern
	memFS := fstest.MapFS{
		"templates/b.json": &fstest.MapFile{Data: raw},
		"templates/a.json": &fstest.MapFile{Data: []byte(`{
			"id": "tpl-alpha-v1",
			"name": "Alpha Event Template",
			"category": "event",
			"vendor": "alpha",
			"startStepId": "start",
			"config": [{"key": "url", "value": ""}],
			"steps": [
				{"id": "start", "name": "Start", "type": 4, "trigger": 1},
				{"id": "send", "name": "Send", "type": 1, "task": "http.request", "httpConfig": {"verb": "POST", "endpoint": "{{config.url}}"}},
				{"id": "end", "name": "Done", "type": 5}
			],
			"transitions": [
				{"from": "start", "to": "send"},
				{"from": "send", "to": "end"}
			]
		}`)},
	}

	loaded, err := workflow.LoadTemplatesFromFS(memFS, "templates/*.json")
	require.NoError(t, err)
	require.Len(t, loaded, 2)
	assert.Equal(t, "tpl-alpha-v1", loaded[0].Id)
	assert.Equal(t, model.TemplateCategories.EVENT, loaded[0].Category)
	assert.Equal(t, "1.0", loaded[0].Version)
	assert.NotZero(t, loaded[0].CreatedOn)
	assert.Equal(t, "tpl-sample-v1", loaded[1].Id)
}

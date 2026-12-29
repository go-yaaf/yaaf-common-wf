package yaafdb_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestStore(t *testing.T) *yaafdb.Store {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL(context.Background()))
	return store
}

func TestStoreDefinitionCRUD(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	def, err := workflow.NewBuilder("wf-1", "Test Workflow").
		Version("1.0").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("s1", "task.one").
		AddFinal("end").
		Chain("start", "s1", "end").
		Build()
	require.NoError(t, err)

	// Save & Get
	require.NoError(t, store.SaveDefinition(ctx, def))
	got, err := store.GetDefinition(ctx, "wf-1")
	require.NoError(t, err)
	assert.Equal(t, def.Id, got.Id)
	assert.Equal(t, def.Name, got.Name)
	assert.Equal(t, def.Version, got.Version)
	assert.Equal(t, def.Steps, got.Steps)

	// Update (upsert)
	def.Version = "2.0"
	require.NoError(t, store.SaveDefinition(ctx, def))
	got, err = store.GetDefinition(ctx, "wf-1")
	require.NoError(t, err)
	assert.Equal(t, "2.0", got.Version)

	// List
	defs, err := store.ListDefinitions(ctx)
	require.NoError(t, err)
	assert.Len(t, defs, 1)

	// Delete & NotFound
	require.NoError(t, store.DeleteDefinition(ctx, "wf-1"))
	_, err = store.GetDefinition(ctx, "wf-1")
	assert.ErrorIs(t, err, workflow.ErrDefinitionNotFound)
}

func TestStoreWithEngineEndToEnd(t *testing.T) {
	ctx := context.Background()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL(ctx))

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("greet", func(_ context.Context, in json.RawMessage) (json.RawMessage, error) {
		var m map[string]string
		if err := json.Unmarshal(in, &m); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{"greeting": "hello " + m["name"]})
	})

	def, err := workflow.NewBuilder("greeter", "Greeter Workflow").
		Version("1.0").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("greet", "greet").
		AddFinal("end").
		Chain("start", "greet", "end").
		Build()
	require.NoError(t, err)

	engine, err := workflow.NewEngine(reg, workflow.WithDatabase(db))
	require.NoError(t, err)

	require.NoError(t, engine.SaveDefinition(ctx, def))

	inst1, err := engine.RunByID(ctx, "greeter", json.RawMessage(`{"name":"alice"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"greeting":"hello alice"}`, string(inst1.Output))

	inst2, err := engine.RunByID(ctx, "greeter", json.RawMessage(`{"name":"bob"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"greeting":"hello bob"}`, string(inst2.Output))

	// Reload from yaafdb store
	loaded, err := store.GetInstance(ctx, inst1.Id)
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, loaded.Status)
	assert.Len(t, loaded.Steps, 3)

	// Filter & list
	all, err := store.ListInstances(ctx, model.InstanceFilter{
		WorkflowId: "greeter",
		Status:     model.WorkflowStatusCodes.COMPLETED,
	})
	require.NoError(t, err)
	assert.Len(t, all, 2)

	// Pagination
	page, err := store.ListInstances(ctx, model.InstanceFilter{
		WorkflowId: "greeter",
		Limit:      1,
		Offset:     1,
	})
	require.NoError(t, err)
	assert.Len(t, page, 1)

	// Delete & NotFound
	require.NoError(t, store.DeleteInstance(ctx, inst1.Id))
	_, err = store.GetInstance(ctx, inst1.Id)
	assert.ErrorIs(t, err, workflow.ErrInstanceNotFound)
}

func TestStoreTemplateCRUD(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	def1, err := workflow.NewBuilder("tpl-stripe", "Stripe Event Template").
		Version("1.0").
		Description("Handles Stripe payment webhooks").
		Config("stripeSecretKey", "sk_replace").
		Config("ordersTopic", "orders.paid").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("step1", "http.request").
		AddFinal("end").
		Chain("start", "step1", "end").
		Build()
	require.NoError(t, err)

	def2, err := workflow.NewBuilder("tpl-openai", "OpenAI Triage Template").
		Version("1.0").
		Description("Classifies incoming tickets").
		Config("openaiApiKey", "sk_ai").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("step1", "ai.prompt").
		AddFinal("end").
		Chain("start", "step1", "end").
		Build()
	require.NoError(t, err)

	// Reject unsupported category
	invalidTmpl := model.NewTemplateFromDefinition(def1, "UnknownCat", "Stripe", `{}`)
	err = store.SaveTemplate(ctx, invalidTmpl)
	assert.ErrorIs(t, err, workflow.ErrInvalidTemplate)

	t1 := model.NewTemplateFromDefinition(def1, "event", "Stripe", `{"id":"pi_1"}`)
	t2 := model.NewTemplateFromDefinition(def2, model.TemplateCategories.INSIGHT, "OpenAI", `{"text":"hi"}`)
	require.NoError(t, store.SaveTemplate(ctx, t1))
	require.NoError(t, store.SaveTemplate(ctx, t2))

	// Get preserves normalized category, vendor, and config variables
	got, err := store.GetTemplate(ctx, "tpl-stripe")
	require.NoError(t, err)
	assert.Equal(t, model.TemplateCategories.EVENT, got.Category)
	assert.Equal(t, "Stripe", got.Vendor)
	assert.Len(t, got.Config, 2)
	assert.Equal(t, "stripeSecretKey", got.Config[0].Key)

	// Filter by category, vendor, and config variable key search
	insights, err := store.ListTemplates(ctx, model.TemplateFilter{Category: model.TemplateCategories.INSIGHT})
	require.NoError(t, err)
	require.Len(t, insights, 1)
	assert.Equal(t, "tpl-openai", insights[0].Id)

	byVendor, err := store.ListTemplates(ctx, model.TemplateFilter{Vendor: "stripe"})
	require.NoError(t, err)
	require.Len(t, byVendor, 1)
	assert.Equal(t, "tpl-stripe", byVendor[0].Id)

	byConfigKey, err := store.ListTemplates(ctx, model.TemplateFilter{Search: "ordersTopic"})
	require.NoError(t, err)
	require.Len(t, byConfigKey, 1)
	assert.Equal(t, "tpl-stripe", byConfigKey[0].Id)

	// Pagination
	paged, err := store.ListTemplates(ctx, model.TemplateFilter{Limit: 1, Offset: 1})
	require.NoError(t, err)
	require.Len(t, paged, 1)
	assert.Equal(t, "tpl-stripe", paged[0].Id)

	// Update upsert
	t1.Description = "Updated Stripe description"
	require.NoError(t, store.SaveTemplate(ctx, t1))
	got, err = store.GetTemplate(ctx, "tpl-stripe")
	require.NoError(t, err)
	assert.Equal(t, "Updated Stripe description", got.Description)

	// Delete & NotFound
	require.NoError(t, store.DeleteTemplate(ctx, "tpl-stripe"))
	_, err = store.GetTemplate(ctx, "tpl-stripe")
	assert.ErrorIs(t, err, workflow.ErrTemplateNotFound)
}

package workflow_test

import (
	"path/filepath"
	"testing"

	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func TestBuilderAndJSONRoundTrip(t *testing.T) {
	def, err := workflow.NewBuilder("order-processing", "Order Processing").
		Version("1.0").
		Description("Processes orders with parallel fulfillment").
		Step("validate", "order.validate", workflow.WithStepName("Validate Order")).
		Fork("fulfillment",
			workflow.Branch("payment", func(b *workflow.BranchBuilder) {
				b.Step("charge", "payment.charge").
					Step("receipt", "payment.receipt")
			}),
			workflow.Branch("inventory", func(b *workflow.BranchBuilder) {
				b.Step("reserve", "inventory.reserve")
			}),
		).
		Step("notify", "order.notify").
		Build()
	require.NoError(t, err)

	raw, err := workflow.ToJSON(def)
	require.NoError(t, err)

	loaded, err := workflow.FromJSON(raw)
	require.NoError(t, err)
	assert.Equal(t, def, loaded)

	// SaveToFile / LoadFromFile round-trip
	filePath := filepath.Join(t.TempDir(), "workflow.json")
	require.NoError(t, workflow.SaveToFile(def, filePath))

	fromFile, err := workflow.LoadFromFile(filePath)
	require.NoError(t, err)
	assert.Equal(t, def, fromFile)
}

func TestLoadTestdataFixture(t *testing.T) {
	def, err := workflow.LoadFromFile(filepath.Join("testdata", "order_workflow.json"))
	require.NoError(t, err)
	assert.Equal(t, "order-processing", def.Id)
	assert.Len(t, def.Steps, 3)
	assert.Equal(t, model.StepTypeCodes.PARALLEL, def.Steps[1].Type)
	assert.Len(t, def.Steps[1].Branches, 2)
}

func TestDefinitionValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		def  *model.WorkflowDefinition
	}{
		{
			name: "missing id",
			def: &model.WorkflowDefinition{
				Name:  "No ID",
				Steps: []model.StepDefinition{{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"}},
			},
		},
		{
			name: "no steps",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-1"},
				Name:         "Empty",
			},
		},
		{
			name: "duplicate step id across branches",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-dup"},
				Name:         "Duplicate IDs",
				Steps: []model.StepDefinition{
					{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{
						Id:   "fork1",
						Type: model.StepTypeCodes.PARALLEL,
						Branches: []model.BranchDefinition{
							{Name: "b1", Steps: []model.StepDefinition{{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t2"}}},
						},
					},
				},
			},
		},
		{
			name: "duplicate branch name",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-dup-branch"},
				Name:         "Duplicate Branch",
				Steps: []model.StepDefinition{
					{
						Id:   "fork1",
						Type: model.StepTypeCodes.PARALLEL,
						Branches: []model.BranchDefinition{
							{Name: "same", Steps: []model.StepDefinition{{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"}}},
							{Name: "same", Steps: []model.StepDefinition{{Id: "s2", Type: model.StepTypeCodes.TASK, Task: "t2"}}},
						},
					},
				},
			},
		},
		{
			name: "task step missing task name",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-no-task"},
				Name:         "Missing Task",
				Steps:        []model.StepDefinition{{Id: "s1", Type: model.StepTypeCodes.TASK}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := workflow.ValidateDefinition(tc.def)
			require.Error(t, err)
			assert.ErrorIs(t, err, workflow.ErrInvalidDefinition)
		})
	}
}

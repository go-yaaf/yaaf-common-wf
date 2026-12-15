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
		Description("Processes orders with conditional review and parallel fulfillment").
		Config("dbUrl", "postgres://localhost:5432/orders").
		Config("maxRetries", "3").
		Context("env", "staging").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("validate", "order.validate", workflow.WithStepName("Validate Order"), workflow.WithConfig("strict", true)).
		AddTask("review", "order.review").
		AddFork("fulfillment-fork").
		AddTask("charge", "payment.charge").
		AddTask("receipt", "payment.receipt").
		AddTask("reserve", "inventory.reserve").
		AddJoin("fulfillment-join").
		AddTask("notify", "order.notify").
		AddFinal("end").
		Connect("start", "validate").
		ConnectWhen("validate", "review", "amount > 1000").
		ConnectDefault("validate", "fulfillment-fork").
		Connect("review", "fulfillment-fork").
		Connect("fulfillment-fork", "charge").
		Connect("fulfillment-fork", "reserve").
		Chain("charge", "receipt", "fulfillment-join").
		Connect("reserve", "fulfillment-join").
		Chain("fulfillment-join", "notify", "end").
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
	assert.Equal(t, "start", def.StartStepId)
	assert.Len(t, def.Steps, 10)
	assert.Len(t, def.Transitions, 11)
}

func TestDefinitionValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		def  *model.WorkflowDefinition
	}{
		{
			name: "missing initial step",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-no-init"},
				Name:         "No Initial",
				StartStepId:  "s1",
				Steps: []model.StepDefinition{
					{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{{From: "s1", To: "end"}},
			},
		},
		{
			name: "multiple initial steps",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-two-init"},
				Name:         "Two Initials",
				StartStepId:  "i1",
				Steps: []model.StepDefinition{
					{Id: "i1", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "i2", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.TIME},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{
					{From: "i1", To: "end"},
					{From: "i2", To: "end"},
				},
			},
		},
		{
			name: "missing final step",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-no-final"},
				Name:         "No Final",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"},
				},
				Transitions: []model.Transition{{From: "start", To: "s1"}},
			},
		},
		{
			name: "task step without incoming transition",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-no-in"},
				Name:         "No Input",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "orphan", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{
					{From: "start", To: "end"},
					{From: "orphan", To: "end"},
				},
			},
		},
		{
			name: "task step without outgoing transition",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-no-out"},
				Name:         "No Output",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "deadend", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{
					{From: "start", To: "deadend"},
				},
			},
		},
		{
			name: "initial step with incoming transition",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-init-in"},
				Name:         "Init Has Input",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{
					{From: "start", To: "s1"},
					{From: "s1", To: "start"},
				},
			},
		},
		{
			name: "final step with outgoing transition",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-final-out"},
				Name:         "Final Has Output",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
					{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"},
				},
				Transitions: []model.Transition{
					{From: "start", To: "end"},
					{From: "end", To: "s1"},
				},
			},
		},
		{
			name: "cycle detected",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-cycle"},
				Name:         "Cycle",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "s1", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{Id: "s2", Type: model.StepTypeCodes.TASK, Task: "t2"},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{
					{From: "start", To: "s1"},
					{From: "s1", To: "s2"},
					{From: "s2", To: "s1", Condition: "retry == true"},
					{From: "s2", To: "end", IsDefault: true},
				},
			},
		},
		{
			name: "invalid join mode",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-bad-join"},
				Name:         "Invalid JoinMode",
				StartStepId:  "start",
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "fork", Type: model.StepTypeCodes.FORK},
					{Id: "b1", Type: model.StepTypeCodes.TASK, Task: "t1"},
					{Id: "b2", Type: model.StepTypeCodes.TASK, Task: "t2"},
					{Id: "join", Type: model.StepTypeCodes.JOIN, JoinMode: "INVALID"},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{
					{From: "start", To: "fork"},
					{From: "fork", To: "b1"},
					{From: "fork", To: "b2"},
					{From: "b1", To: "join"},
					{From: "b2", To: "join"},
					{From: "join", To: "end"},
				},
			},
		},
		{
			name: "empty global config key",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-empty-cfg"},
				Name:         "Empty Config Key",
				StartStepId:  "start",
				Config: []entity.Tuple[string, string]{
					{Key: "   ", Value: "val"},
				},
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{{From: "start", To: "end"}},
			},
		},
		{
			name: "duplicate global config key",
			def: &model.WorkflowDefinition{
				BaseEntityEx: entity.BaseEntityEx{Id: "wf-dup-cfg"},
				Name:         "Duplicate Config Key",
				StartStepId:  "start",
				Config: []entity.Tuple[string, string]{
					{Key: "env", Value: "prod"},
					{Key: "env", Value: "staging"},
				},
				Steps: []model.StepDefinition{
					{Id: "start", Type: model.StepTypeCodes.INITIAL, Trigger: model.TriggerTypeCodes.MANUAL},
					{Id: "end", Type: model.StepTypeCodes.FINAL},
				},
				Transitions: []model.Transition{{From: "start", To: "end"}},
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

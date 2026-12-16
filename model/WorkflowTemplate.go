package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Template --------------------------------------------------------------------------------------------

// WorkflowTemplate entity represents a reusable, categorized workflow template stored in the database
// with vendor metadata, configuration variables, and the step/transition blueprint
// @Entity: wf_tmpl
type WorkflowTemplate struct {
	BaseEntityEx
	Name        string                  `json:"name"`                  // Template display name
	Version     string                  `json:"version,omitempty"`     // Template version
	Description string                  `json:"description,omitempty"` // Template description
	Category    TemplateCategory        `json:"category"`              // Template category (Event, Alert, Insight, Action)
	Vendor      string                  `json:"vendor,omitempty"`      // Vendor or third-party system name
	SampleInput string                  `json:"sampleInput,omitempty"` // Optional sample JSON input payload for testing
	StartStepId string                  `json:"startStepId"`           // ID of the entry step where execution starts
	Config      []Tuple[string, string] `json:"config,omitempty"`      // Read-only global configuration variables (string key-value tuples) referenced as config.XXX
	Context     Json                    `json:"context,omitempty"`     // Initial shared workflow context variables accessible via ctx.XXX
	Steps       []StepDefinition        `json:"steps"`                 // Flat list of independent workflow steps
	Transitions []Transition            `json:"transitions,omitempty"` // Workflow-level wiring between steps
}

func (a *WorkflowTemplate) TABLE() string { return "wf_tmpl" }
func (a *WorkflowTemplate) NAME() string  { return a.Name }

// NewWorkflowTemplate is a factory method to create a new WorkflowTemplate entity instance
func NewWorkflowTemplate() Entity {
	return &WorkflowTemplate{
		BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)},
		Category:     TemplateCategories.ACTION,
		Config:       make([]Tuple[string, string], 0),
		Context:      make(Json),
		Steps:        make([]StepDefinition, 0),
		Transitions:  make([]Transition, 0),
	}
}

// ToDefinition converts the template blueprint into an independent WorkflowDefinition copy.
func (a *WorkflowTemplate) ToDefinition() *WorkflowDefinition {
	if a == nil {
		return nil
	}
	propsCopy := make(Json, len(a.Props))
	for k, v := range a.Props {
		propsCopy[k] = v
	}
	ctxCopy := make(Json, len(a.Context))
	for k, v := range a.Context {
		ctxCopy[k] = v
	}
	stepsCopy := make([]StepDefinition, len(a.Steps))
	copy(stepsCopy, a.Steps)
	transitionsCopy := make([]Transition, len(a.Transitions))
	copy(transitionsCopy, a.Transitions)

	return &WorkflowDefinition{
		BaseEntityEx: BaseEntityEx{
			Id:        a.Id,
			CreatedOn: a.CreatedOn,
			UpdatedOn: a.UpdatedOn,
			Props:     propsCopy,
		},
		Name:        a.Name,
		Version:     a.Version,
		Description: a.Description,
		StartStepId: a.StartStepId,
		Config:      append([]Tuple[string, string](nil), a.Config...),
		Context:     ctxCopy,
		Steps:       stepsCopy,
		Transitions: transitionsCopy,
	}
}

// NewTemplateFromDefinition constructs a WorkflowTemplate entity from an existing WorkflowDefinition blueprint.
func NewTemplateFromDefinition(def *WorkflowDefinition, category TemplateCategory, vendor, sampleInput string) *WorkflowTemplate {
	if def == nil {
		return NewWorkflowTemplate().(*WorkflowTemplate)
	}
	createdOn := def.CreatedOn
	if createdOn == 0 {
		createdOn = Now()
	}
	updatedOn := def.UpdatedOn
	if updatedOn == 0 {
		updatedOn = Now()
	}
	propsCopy := make(Json, len(def.Props))
	for k, v := range def.Props {
		propsCopy[k] = v
	}
	ctxCopy := make(Json, len(def.Context))
	for k, v := range def.Context {
		ctxCopy[k] = v
	}
	stepsCopy := make([]StepDefinition, len(def.Steps))
	copy(stepsCopy, def.Steps)
	transitionsCopy := make([]Transition, len(def.Transitions))
	copy(transitionsCopy, def.Transitions)

	return &WorkflowTemplate{
		BaseEntityEx: BaseEntityEx{
			Id:        def.Id,
			CreatedOn: createdOn,
			UpdatedOn: updatedOn,
			Props:     propsCopy,
		},
		Name:        def.Name,
		Version:     def.Version,
		Description: def.Description,
		Category:    category,
		Vendor:      vendor,
		SampleInput: sampleInput,
		StartStepId: def.StartStepId,
		Config:      append([]Tuple[string, string](nil), def.Config...),
		Context:     ctxCopy,
		Steps:       stepsCopy,
		Transitions: transitionsCopy,
	}
}

// endregion

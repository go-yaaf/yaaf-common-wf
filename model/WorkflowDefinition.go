package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Definition ------------------------------------------------------------------------------------------

// WorkflowDefinition entity is a representation of a reusable workflow blueprint
// @Entity: wf_def
type WorkflowDefinition struct {
	BaseEntityEx
	Name        string           `json:"name"`                  // Workflow definition display name
	Version     string           `json:"version,omitempty"`     // Workflow definition version
	Description string           `json:"description,omitempty"` // Workflow definition description
	Steps       []StepDefinition `json:"steps"`                 // Ordered sequence of workflow steps
}

func (a *WorkflowDefinition) TABLE() string { return "wf_def" }
func (a *WorkflowDefinition) NAME() string  { return a.Name }

// NewWorkflowDefinition is a factory method to create a new instance
func NewWorkflowDefinition() Entity {
	return &WorkflowDefinition{
		BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)},
		Steps:        make([]StepDefinition, 0),
	}
}

// endregion

package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Definition ------------------------------------------------------------------------------------------

// WorkflowDefinition entity is a representation of a reusable workflow blueprint containing
// a flat list of independent steps and workflow-level transitions that wire them together
// @Entity: wf_def
type WorkflowDefinition struct {
	BaseEntityEx
	Name        string                  `json:"name"`                  // Workflow definition display name
	Version     string                  `json:"version,omitempty"`     // Workflow definition version
	Description string                  `json:"description,omitempty"` // Workflow definition description
	StartStepId string                  `json:"startStepId"`           // ID of the entry step where execution starts
	Config      []Tuple[string, string] `json:"config,omitempty"`      // Read-only global configuration parameters (string key-value tuples) referenced as config.XXX
	Context     Json                    `json:"context,omitempty"`     // Initial shared workflow context variables accessible and mutable across tasks via ctx.XXX
	Steps       []StepDefinition        `json:"steps"`                 // Flat list of independent workflow steps
	Transitions []Transition            `json:"transitions,omitempty"` // Workflow-level wiring between steps (sequential, fork/join, conditional)
}

func (a *WorkflowDefinition) TABLE() string { return "wf_def" }
func (a *WorkflowDefinition) NAME() string  { return a.Name }

// NewWorkflowDefinition is a factory method to create a new instance
func NewWorkflowDefinition() Entity {
	return &WorkflowDefinition{
		BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)},
		Config:       make([]Tuple[string, string], 0),
		Context:      make(Json),
		Steps:        make([]StepDefinition, 0),
		Transitions:  make([]Transition, 0),
	}
}

// endregion

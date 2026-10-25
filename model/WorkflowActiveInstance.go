package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowActiveInstance entity is a representation of a workflow join state
// @Entity: wf_active_inst
type WorkflowActiveInstance struct {
	BaseEntityEx
	WorkflowId      string `json:"workflowId"`
	WorkflowName    string `json:"workflowName"`
	Status          string `json:"status"`
	CurrentStep     string `json:"currentStep"`
	TotalSteps      int    `json:"totalSteps"`
	CompletedSteps  int    `json:"completedSteps"`
	RolledBackSteps int    `json:"rolledBackSteps"`
}

func (a *WorkflowActiveInstance) TABLE() string { return "wf_active_inst" }
func (a *WorkflowActiveInstance) NAME() string  { return a.WorkflowName }

// NewWorkflowActiveInstance is a factory method to create a new instance
func NewWorkflowActiveInstance() Entity {
	return &WorkflowActiveInstance{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowInstance entity is a representation of a workflow instance
// @Entity: wf_inst
type WorkflowInstance struct {
	BaseEntityEx
	WorkflowId  string             `json:"workflowId"`  // Workflow ID
	Status      WorkflowStatusCode `json:"status"`      // Workflow status
	Input       Json               `json:"input"`       // Workflow input
	Output      Json               `json:"output"`      // Workflow output
	Error       string             `json:"error"`       // workflow error
	StartedOn   Timestamp          `json:"startedOn"`   // Workflow start time [Epoch milliseconds Timestamp]
	CompletedOn Timestamp          `json:"completedOn"` // Workflow end time [Epoch milliseconds Timestamp]
}

func (a *WorkflowInstance) TABLE() string { return "wf_inst" }
func (a *WorkflowInstance) NAME() string  { return a.WorkflowId }

// NewWorkflowInstance is a factory method to create a new instance
func NewWorkflowInstance() Entity {
	return &WorkflowInstance{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

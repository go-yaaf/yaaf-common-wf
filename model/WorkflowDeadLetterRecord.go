package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Dead Letter Queue Record ----------------------------------------------------------------------------

// WorkflowDeadLetterRecord entity represents a record stored in the Dead Letter Queue used to resume failed steps later.
// @Entity: wf_dlq
type WorkflowDeadLetterRecord struct {
	BaseEntityEx
	WorkflowId string `json:"workflowId"` // Workflow definition ID
	InstanceId string `json:"instanceId"` // Workflow instance ID
	StepId     string `json:"stepId"`     // Workflow step ID
	StepName   string `json:"stepName"`   // Workflow step name
	StepType   string `json:"stepType"`   // Workflow step type
	Input      Json   `json:"input"`      // Input data
	Error      string `json:"error"`      // Error
	Reason     string `json:"reason"`     // Reason
}

func (a *WorkflowDeadLetterRecord) TABLE() string { return "wf_dlq" }
func (a *WorkflowDeadLetterRecord) NAME() string  { return a.StepName }

// NewWorkflowDeadLetterRecord is a factory method to create a new instance
func NewWorkflowDeadLetterRecord() Entity {
	return &WorkflowDeadLetterRecord{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

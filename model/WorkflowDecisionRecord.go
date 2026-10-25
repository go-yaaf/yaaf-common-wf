package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Decision --------------------------------------------------------------------------------------------

// WorkflowDecisionRecord entity is a representation of a workflow decision
// @Entity: wf_decision
type WorkflowDecisionRecord struct {
	BaseEntityEx
	InstanceId string            `json:"instanceId"` // Workflow instance ID
	StepId     string            `json:"stepId"`     // Workflow step ID
	DecidedOn  Timestamp         `json:"decidedOn"`  // Decision time [Epoch milliseconds Timestamp]
	DecidedBy  string            `json:"decidedBy"`  // Decided by
	Decision   HumanDecisionCode `json:"decision"`   // Decision
	Comment    string            `json:"comment"`    // Comments
}

func (a *WorkflowDecisionRecord) TABLE() string { return "wf_decision" }
func (a *WorkflowDecisionRecord) NAME() string  { return a.Id }

// NewWorkflowDecisionRecord is a factory method to create a new instance
func NewWorkflowDecisionRecord() Entity {
	return &WorkflowDecisionRecord{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

// region Workflow Decision --------------------------------------------------------------------------------------------

// WorkflowDecisionWaitingEvent entity is a representation of a workflow decision waiting event
// @Entity: wf_decision_event
type WorkflowDecisionWaitingEvent struct {
	InstanceId string `json:"instanceId"` // Workflow instance ID
	OutputData Json   `json:"outputData"` // Output data
}

// endregion

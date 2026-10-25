package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowCancelRequest entity is a representation of a workflow cancel request
// @Entity: wf_cancel_request
type WorkflowCancelRequest struct {
	BaseEntityEx
	InstanceId  string         `json:"instanceId"` // Workflow instance ID
	RequestedBy string         `json:"requestedBy"`
	CancelType  CancelTypeCode `json:"cancelType"`
	Reason      string         `json:"reason"`
}

func (a *WorkflowCancelRequest) TABLE() string { return "wf_cancel_request" }
func (a *WorkflowCancelRequest) NAME() string  { return a.InstanceId }

// NewWorkflowCancelRequest is a factory method to create a new instance
func NewWorkflowCancelRequest() Entity {
	return &WorkflowCancelRequest{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

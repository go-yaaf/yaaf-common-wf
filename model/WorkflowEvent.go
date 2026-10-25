package model

import (
	"fmt"

	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowEvent entity is a representation of a workflow event
// @Entity: wf_event
type WorkflowEvent struct {
	BaseEntityEx
	InstanceId string `json:"instanceId"` // Workflow instance ID
	StepId     string `json:"stepId"`     // Workflow step ID
	EventType  string `json:"eventType"`  // Event type
	Payload    Json   `json:"payload"`    // Payload
}

func (a *WorkflowEvent) TABLE() string { return "wf_event" }
func (a *WorkflowEvent) NAME() string  { return fmt.Sprintf("%s@%s", a.StepId, a.InstanceId) }

// NewWorkflowEvent is a factory method to create a new instance
func NewWorkflowEvent() Entity {
	return &WorkflowEvent{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

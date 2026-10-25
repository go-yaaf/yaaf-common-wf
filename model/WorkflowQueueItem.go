package model

import (
	"fmt"

	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowQueueItem entity is a representation of a workflow queue item
// @Entity: wf_queue_item
type WorkflowQueueItem struct {
	BaseEntityEx
	InstanceId  string    `json:"instanceId"`  // Workflow instance ID
	StepId      string    `json:"stepId"`      // Workflow step ID
	ScheduledOn Timestamp `json:"scheduledOn"` // Workflow queue item scheduled time [Epoch milliseconds Timestamp]
	AttemptedOn Timestamp `json:"attemptedOn"` // Workflow queue item attempted time [Epoch milliseconds Timestamp]
	AttemptedBy string    `json:"attemptedBy"` // Workflow queue item attempted by
	Priority    int       `json:"priority"`    // Workflow queue priority
}

func (a *WorkflowQueueItem) TABLE() string { return "wf_queue_item" }
func (a *WorkflowQueueItem) NAME() string  { return fmt.Sprintf("%s@%s", a.StepId, a.InstanceId) }

// NewWorkflowQueueItem is a factory method to create a new instance
func NewWorkflowQueueItem() Entity {
	return &WorkflowQueueItem{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

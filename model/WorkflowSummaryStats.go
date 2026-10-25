package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowSummaryStats entity is a representation of a workflow join state
// @Entity: wf_summary_stats
type WorkflowSummaryStats struct {
	BaseEntityEx
	TotalWorkflows     uint `json:"total_workflows"`
	CompletedWorkflows uint `json:"completed_workflows"`
	FailedWorkflows    uint `json:"failed_workflows"`
	RunningWorkflows   uint `json:"running_workflows"`
	PendingWorkflows   uint `json:"pending_workflows"`
	ActiveWorkflows    uint `json:"active_workflows"`
}

func (a *WorkflowSummaryStats) TABLE() string { return "wf_summary_stats" }
func (a *WorkflowSummaryStats) NAME() string  { return a.Id }

// NewWorkflowSummaryStats is a factory method to create a new instance
func NewWorkflowSummaryStats() Entity {
	return &WorkflowSummaryStats{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

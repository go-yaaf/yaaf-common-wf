package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowJoinState entity is a representation of a workflow join state
// @Entity: wf_join_state
type WorkflowJoinState struct {
	BaseEntityEx
	InstanceId   string   `json:"instanceId"`   // Workflow instance ID
	JoinStepName string   `json:"joinStepName"` // Join step name
	WaitingFor   []string `json:"waitingFor"`   // Waiting for steps
	Completed    []string `json:"completed"`    // Completed steps
	Failed       []string `json:"failed"`       // Failed steps
	JoinAny      bool     `json:"joinAny"`      // Join strategy if ALL previous steps completed, otherwise join if at least one step is completed (ANY)
	Ready        bool     `json:"ready"`        // Flag to mark the join is ready
}

func (a *WorkflowJoinState) TABLE() string { return "wf_join_state" }
func (a *WorkflowJoinState) NAME() string  { return a.JoinStepName }

// NewWorkflowJoinState is a factory method to create a new instance
func NewWorkflowJoinState() Entity {
	return &WorkflowJoinState{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

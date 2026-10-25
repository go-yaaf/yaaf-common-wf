package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowStepInstance entity is a representation of a workflow step instance
// @Entity: wf_step_inst
type WorkflowStepInstance struct {
	BaseEntityEx
	WorkflowId             string         `json:"workflowId"` // Workflow definition ID
	InstanceId             string         `json:"instanceId"` // Workflow instance ID
	StepName               string         `json:"stepName"`   // Step name
	StepType               StepTypeCode   `json:"stepType"`   // Step type
	Status                 StepStatusCode `json:"status"`     // Step status
	Input                  Json           `json:"input"`      // Step input
	Output                 Json           `json:"output"`     // Step output
	Error                  string         `json:"error"`      // Step error
	RetryCount             int            `json:"retryCount"` // Retry count
	MaxRetries             int            `json:"maxRetries"` // Max retries
	CompensationRetryCount int            `json:"compensationRetryCount"`
	IdempotencyKey         string         `json:"idempotencyKey"`
	StartedOn              Timestamp      `json:"startedOn"`   // Workflow step start time [Epoch milliseconds Timestamp]
	CompletedOn            Timestamp      `json:"completedOn"` // Workflow step end time [Epoch milliseconds Timestamp]
}

func (a *WorkflowStepInstance) TABLE() string { return "wf_step_inst" }
func (a *WorkflowStepInstance) NAME() string  { return a.StepName }

// NewWorkflowStepInstance is a factory method to create a new instance
func NewWorkflowStepInstance() Entity {
	return &WorkflowStepInstance{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

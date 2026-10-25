package model

import (
	"time"

	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Definition ------------------------------------------------------------------------------------------

// WorkflowDefinition entity is a representation of a workflow template
// @Entity: wf_def
type WorkflowDefinition struct {
	BaseEntityEx
	Name      string                     `json:"name"`      // Workflow definition name
	Version   int                        `json:"version"`   // Workflow definition version
	Start     string                     `json:"start"`     // The starting step of the workflow
	EnableDLQ bool                       `json:"enableDlq"` // Is DLQ enabled
	Steps     map[string]*StepDefinition `json:"steps"`     // List of step definitions
}

func (a *WorkflowDefinition) TABLE() string { return "wf_def" }
func (a *WorkflowDefinition) NAME() string  { return a.Name }

// NewWorkflowDefinition is a factory method to create a new instance
func NewWorkflowDefinition() Entity {
	return &WorkflowDefinition{BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)}}
}

// endregion

// region Step Definition ----------------------------------------------------------------------------------------------

// StepDefinition model represents a workflow step
// @Data
type StepDefinition struct {
	Name          string            `json:"name"`          // Step name
	Type          StepTypeCode      `json:"type"`          // step type
	Handler       string            `json:"handler"`       // Step handler
	MaxRetries    int               `json:"maxRetries"`    // Max number of retries
	Next          []string          `json:"next"`          // Next steps in the chain
	Prev          string            `json:"prev"`          // Previous step in the chain
	Else          string            `json:"else"`          // Alternative step for condition steps for false branch
	OnFailure     string            `json:"onFailure"`     // Compensation step
	Condition     string            `json:"condition"`     // For conditional transitions
	Parallel      []string          `json:"parallel"`      // For parallel steps (fork)
	WaitFor       []string          `json:"waitFor"`       // For join, we are waiting for these steps to be completed
	JoinAny       bool              `json:"joinAny"`       // Join if ALL previous steps completed, otherwise join if at least one step is completed
	Metadata      Json              `json:"metadata"`      // Step metadata
	NoIdempotent  bool              `json:"noIdempotent"`  // No Idempotent flag
	Delay         time.Duration     `json:"delay"`         // Delay
	RetryDelay    time.Duration     `json:"retryDelay"`    // Delay before retry
	Timeout       time.Duration     `json:"timeout"`       // Time out
	RetryStrategy RetryStrategyCode `json:"retryStrategy"` // Retry Strategy
}

// endregion

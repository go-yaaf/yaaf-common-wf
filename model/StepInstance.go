package model

import (
	"encoding/json"
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Step Instance ------------------------------------------------------------------------------------------------

// StepInstance model records the execution details of a single step within a workflow instance
// @Data
type StepInstance struct {
	StepId      string             `json:"stepId"`                // Step definition ID
	StepType    StepTypeCode       `json:"stepType"`              // Step execution type
	Branch      string             `json:"branch,omitempty"`      // Parallel branch name (empty for top-level steps)
	Task        string             `json:"task,omitempty"`        // Registered task name (for task steps)
	Status      WorkflowStatusCode `json:"status"`                // Step execution status
	Input       json.RawMessage    `json:"input,omitempty"`       // Step input JSON
	Output      json.RawMessage    `json:"output,omitempty"`      // Step output JSON
	Error       string             `json:"error,omitempty"`       // Step error message if failed or canceled
	RetryCount  int                `json:"retryCount,omitempty"`  // Number of retry attempts performed
	StartedOn   Timestamp          `json:"startedOn"`             // Step start time [Epoch milliseconds Timestamp]
	CompletedOn Timestamp          `json:"completedOn,omitempty"` // Step end time [Epoch milliseconds Timestamp]
	DurationMs  int64              `json:"durationMs,omitempty"`  // Execution duration in milliseconds
}

// endregion

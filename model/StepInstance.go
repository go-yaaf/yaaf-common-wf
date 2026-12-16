package model

import (
	"encoding/json"
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Step Instance ------------------------------------------------------------------------------------------------

// StepInstance model records the execution details of a single step within a workflow instance
// @Data
type StepInstance struct {
	StepId        string             `json:"stepId"`                  // Step definition ID
	StepName      string             `json:"stepName,omitempty"`      // Human-readable step name
	StepType      StepTypeCode       `json:"stepType"`                // Step execution type
	Branch        string             `json:"branch,omitempty"`        // Parallel branch name (empty for top-level steps)
	Task          string             `json:"task,omitempty"`          // Registered task name (for task steps)
	Status        WorkflowStatusCode `json:"status"`                  // Step execution status
	Input         json.RawMessage    `json:"input,omitempty"`         // Step input JSON
	Output        json.RawMessage    `json:"output,omitempty"`        // Step output JSON
	Variables     Json               `json:"variables,omitempty"`     // Snapshot of workflowConfig, stepConfig, mergedConfig, and resolvedPreview
	ContextBefore Json               `json:"contextBefore,omitempty"` // Snapshot of shared global context (ctx.XXX) before step ran
	Context       Json               `json:"context,omitempty"`       // Snapshot of shared global context (ctx.XXX) after step finished
	NextStepId    string             `json:"nextStepId,omitempty"`    // Resolved outgoing transition target step ID
	Mocked        bool               `json:"mocked,omitempty"`        // True if task execution was bypassed using a debugger mock output
	Error         string             `json:"error,omitempty"`         // Step error message if failed or canceled
	RetryCount    int                `json:"retryCount,omitempty"`    // Number of retry attempts performed
	StartedOn     Timestamp          `json:"startedOn"`               // Step start time [Epoch milliseconds Timestamp]
	CompletedOn   Timestamp          `json:"completedOn,omitempty"`   // Step end time [Epoch milliseconds Timestamp]
	DurationMs    int64              `json:"durationMs,omitempty"`    // Execution duration in milliseconds
}

// endregion

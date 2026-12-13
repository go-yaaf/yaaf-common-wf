package model

// region Step Definition ----------------------------------------------------------------------------------------------

// StepDefinition model represents a single step node in a workflow sequence
// @Data
type StepDefinition struct {
	Id       string             `json:"id"`                 // Unique step identifier within the workflow
	Name     string             `json:"name,omitempty"`     // Optional human-readable step name
	Type     StepTypeCode       `json:"type"`               // Step execution type (TASK or PARALLEL)
	Task     string             `json:"task,omitempty"`     // Registered Go task name (when Type is TASK)
	Branches []BranchDefinition `json:"branches,omitempty"` // Concurrent execution branches (when Type is PARALLEL)
	FailFast bool               `json:"failFast,omitempty"` // Cancel sibling branches on first error (when Type is PARALLEL)
}

// endregion

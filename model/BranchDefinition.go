package model

// region Branch Definition --------------------------------------------------------------------------------------------

// BranchDefinition model represents one parallel execution branch inside a fork/join step
// @Data
type BranchDefinition struct {
	Name  string           `json:"name"`  // Unique branch name within the parallel step (used as key in joined JSON output)
	Steps []StepDefinition `json:"steps"` // Ordered sequence of steps executed within this branch
}

// endregion

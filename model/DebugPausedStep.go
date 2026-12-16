package model

import (
	"encoding/json"
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Debug Paused Step --------------------------------------------------------------------------------------------

// DebugPausedStep model describes the step currently paused at a debugger gate before execution
// @Data
type DebugPausedStep struct {
	StepId          string          `json:"stepId"`                    // Paused step definition ID
	StepName        string          `json:"stepName,omitempty"`        // Step display name
	StepType        StepTypeCode    `json:"stepType"`                  // Step execution type
	Branch          string          `json:"branch,omitempty"`          // Parallel branch label (empty for top-level steps)
	Task            string          `json:"task,omitempty"`            // Registered task name (for TASK steps)
	Input           json.RawMessage `json:"input,omitempty"`           // Incoming JSON payload (editable before execution)
	WorkflowConfig  Json            `json:"workflowConfig,omitempty"`  // Read-only workflow config parameters (config.XXX)
	StepConfig      Json            `json:"stepConfig,omitempty"`      // Raw step-level config variables
	MergedConfig    Json            `json:"mergedConfig,omitempty"`    // Effective config (step overrides workflow)
	ResolvedPreview Json            `json:"resolvedPreview,omitempty"` // Runtime preview after {{...}} placeholder substitution
	Context         Json            `json:"context,omitempty"`         // Current live GlobalContext (ctx.XXX, editable before execution)
}

// endregion

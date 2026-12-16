package model

// region Debug Snapshot -----------------------------------------------------------------------------------------------

// DebugSnapshot model represents the current state of an interactive workflow debug session
// @Data
type DebugSnapshot struct {
	SessionId    string             `json:"sessionId"`              // Unique debug session ID (matches Instance.Id)
	WorkflowId   string             `json:"workflowId"`             // Workflow definition ID
	Status       WorkflowStatusCode `json:"status"`                 // RUNNING, PAUSED, COMPLETED, FAILED, or CANCELED
	Breakpoints  []string           `json:"breakpoints,omitempty"`  // Step IDs configured with active breakpoints
	PausedStep   *DebugPausedStep   `json:"pausedStep,omitempty"`   // Currently paused step awaiting command (when Status == PAUSED)
	WaitingCount int                `json:"waitingCount,omitempty"` // Total parallel steps currently queued at the debug gate
	Instance     *WorkflowInstance  `json:"instance"`               // Live WorkflowInstance with step trace and context
}

func (d *DebugSnapshot) ID() string    { return d.SessionId }
func (d *DebugSnapshot) TABLE() string { return "wf_debug" }
func (d *DebugSnapshot) NAME() string  { return d.WorkflowId }
func (d *DebugSnapshot) KEY() string   { return d.SessionId }

// endregion

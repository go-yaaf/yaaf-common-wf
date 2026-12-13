package model

// region Instance Filter ----------------------------------------------------------------------------------------------

// InstanceFilter model specifies optional query criteria for listing workflow instances
// @Data
type InstanceFilter struct {
	WorkflowId string             `json:"workflowId,omitempty"` // Filter by workflow definition ID
	Status     WorkflowStatusCode `json:"status,omitempty"`     // Filter by workflow status code (0 = any)
	Limit      int                `json:"limit,omitempty"`      // Maximum number of results to return
	Offset     int                `json:"offset,omitempty"`     // Number of results to skip
}

// endregion

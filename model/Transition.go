package model

// region Transition ---------------------------------------------------------------------------------------------------

// Transition model defines a directed wiring edge between two steps managed at the workflow level
// @Data
type Transition struct {
	From      string `json:"from"`                // Source step ID
	To        string `json:"to"`                  // Target step ID
	Condition string `json:"condition,omitempty"` // Optional condition expression (e.g. "amount > 100") or registered condition name
	IsDefault bool   `json:"isDefault,omitempty"` // Fallback route taken when no conditional transition matches
}

// endregion

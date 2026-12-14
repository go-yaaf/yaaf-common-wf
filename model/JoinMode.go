package model

import "strings"

// JoinMode represents the synchronization policy for a JOIN step
// @Enum
type JoinMode = string

// List of workflow join synchronization modes
// @EnumValuesFor: JoinMode
type joinMode struct {
	// Wait for all incoming branches before continuing [ALL]
	ALL JoinMode `value:"ALL"`

	// Continue as soon as at least one incoming branch completes [ANY]
	ANY JoinMode `value:"ANY"`

	IsValid func(string) bool
}

var JoinModes = &joinMode{
	ALL:     "ALL", // Wait for all incoming branches before continuing
	ANY:     "ANY", // Continue as soon as at least one incoming branch completes
	IsValid: isValidJoinMode,
}

func isValidJoinMode(mode string) bool {
	switch strings.ToUpper(strings.TrimSpace(mode)) {
	case "ALL", "ANY":
		return true
	default:
		return false
	}
}

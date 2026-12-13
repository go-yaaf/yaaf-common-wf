package model

// StepTypeCode represents the workflow step type
// @Enum
type StepTypeCode = int

// List of workflow step type codes
// @EnumValuesFor: StepTypeCode
type stepTypeCode struct {
	// Undefined [0]
	UNDEFINED StepTypeCode `value:"0"`

	// Task [1]
	TASK StepTypeCode `value:"1"`

	// Fork [2]
	FORK StepTypeCode `value:"2"`

	// Join [3]
	JOIN StepTypeCode `value:"3"`

	// Condition [4]
	CONDITION StepTypeCode `value:"4"`

	// Initial [5]
	INITIAL StepTypeCode `value:"5"`

	// Final [6]
	FINAL StepTypeCode `value:"6"`

	IsValid func(int) bool
	String  func(int) string
}

var StepTypeCodes = &stepTypeCode{
	UNDEFINED: 0, // Undefined [0]
	TASK:      1, // Task [1]
	FORK:      2, // Fork [2]
	JOIN:      3, // Join [3]
	CONDITION: 4, // Condition [4]
	INITIAL:   5, // Initial [5]
	FINAL:     6, // Final [6]
	IsValid:   isValidStepTypeCodes,
	String:    stringStepTypeCodes,
}

func isValidStepTypeCodes(code int) bool {
	return code >= 0 && code <= 6
}

var stepTypeCodes = []string{
	"UNDEFINED",
	"TASK",
	"FORK",
	"JOIN",
	"CONDITION",
	"INITIAL",
	"FINAL",
}

func stringStepTypeCodes(code int) string {
	if isValidStepTypeCodes(code) {
		return stepTypeCodes[code]
	}
	return "UNKNOWN"
}

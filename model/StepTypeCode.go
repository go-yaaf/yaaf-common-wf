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

	// Parallel [2]
	PARALLEL StepTypeCode `value:"2"`

	// Condition [3]
	CONDITION StepTypeCode `value:"3"`

	// Fork [4]
	FORK StepTypeCode `value:"4"`

	// Join [5]
	JOIN StepTypeCode `value:"5"`

	// Save Point [6]
	SAVE_POINT StepTypeCode `value:"6"`

	// Human [7]
	HUMAN StepTypeCode `value:"7"`

	IsValid func(int) bool
	String  func(int) string
}

var StepTypeCodes = &stepTypeCode{
	UNDEFINED:  0, // Undefined [0]
	TASK:       1, // Task [1]
	PARALLEL:   2, // Parallel [2]
	CONDITION:  3, // Fork [3]
	FORK:       4, // Failed [4]
	JOIN:       5, // Join [5]
	SAVE_POINT: 6, // Save Point [6]
	HUMAN:      7, // Human [7]
	IsValid:    isValidStepTypeCodes,
	String:     stringStepTypeCodes,
}

func isValidStepTypeCodes(code int) bool {
	return code >= 0 && code <= 7
}

var stepTypeCodes = []string{
	"UNDEFINED",
	"TASK",
	"PARALLEL",
	"CONDITION",
	"FORK",
	"JOIN",
	"SAVE_POINT",
	"HUMAN",
}

func stringStepTypeCodes(code int) string {
	if isValidStepTypeCodes(code) {
		return stepTypeCodes[code]
	} else {
		return "UNKNOWN"
	}
}

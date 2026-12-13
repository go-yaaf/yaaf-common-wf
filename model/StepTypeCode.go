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

	IsValid func(int) bool
	String  func(int) string
}

var StepTypeCodes = &stepTypeCode{
	UNDEFINED: 0, // Undefined [0]
	TASK:      1, // Task [1]
	PARALLEL:  2, // Parallel [2]
	IsValid:   isValidStepTypeCodes,
	String:    stringStepTypeCodes,
}

func isValidStepTypeCodes(code int) bool {
	return code >= 0 && code <= 2
}

var stepTypeCodes = []string{
	"UNDEFINED",
	"TASK",
	"PARALLEL",
}

func stringStepTypeCodes(code int) string {
	if isValidStepTypeCodes(code) {
		return stepTypeCodes[code]
	}
	return "UNKNOWN"
}

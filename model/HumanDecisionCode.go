package model

// HumanDecisionCode represents the workflow human decision
// @Enum
type HumanDecisionCode = int

// List of workflow human decision
// @EnumValuesFor: HumanDecisionCode
type humanDecisionCode struct {
	// Undefined [0]
	UNDEFINED HumanDecisionCode `value:"0"`

	// Confirmed [1]
	CONFIRMED HumanDecisionCode `value:"1"`

	// Rejected [1]
	REJECTED HumanDecisionCode `value:"2"`

	IsValid func(int) bool
	String  func(int) string
}

var HumanDecisionCodes = &humanDecisionCode{
	UNDEFINED: 0, // Undefined [0]
	CONFIRMED: 1, // Confirmed [1]
	REJECTED:  2, // Rejected [2]
	IsValid:   isValidHumanDecisionCode,
	String:    stringHumanDecisionCode,
}

func isValidHumanDecisionCode(code int) bool {
	return code >= 0 && code <= 2
}

var humanDecisionCodes = []string{
	"UNDEFINED",
	"CONFIRMED",
	"REJECTED",
}

func stringHumanDecisionCode(code int) string {
	if isValidHumanDecisionCode(code) {
		return humanDecisionCodes[code]
	} else {
		return "UNKNOWN"
	}
}

package model

// PriorityCode represents the priority
// @Enum
type PriorityCode = int

// List of priorities
// @EnumValuesFor: PriorityCode
type priorityCode struct {
	// Undefined [0]
	UNDEFINED PriorityCode `value:"0"`

	// Low priority [1]
	LOW PriorityCode `value:"1"`

	// Medium Priority [2]
	MEDIUM PriorityCode `value:"2"`

	// High Priority [3]
	HIGH PriorityCode `value:"3"`

	IsValid func(int) bool
	String  func(int) string
}

var PriorityCodes = &priorityCode{
	UNDEFINED: 0, // Undefined [0]
	LOW:       1, // Low priority [1]
	MEDIUM:    2, // Medium Priority [2]
	HIGH:      3, // High Priority [3]
	IsValid:   isValidPriorityCode,
	String:    stringPriorityCode,
}

func isValidPriorityCode(code int) bool {
	return code >= 0 && code <= 3
}

var priorityCodes = []string{
	"UNDEFINED",
	"LOW",
	"MEDIUM",
	"HIGH",
}

func stringPriorityCode(code int) string {
	if isValidPriorityCode(code) {
		return priorityCodes[code]
	} else {
		return "UNKNOWN"
	}
}

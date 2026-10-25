package model

// CancelTypeCode represents the cancel type
// @Enum
type CancelTypeCode = int

// List of cancel type codes
// @EnumValuesFor: CancelTypeCode
type cancelTypeCode struct {
	// Undefined [0]
	UNDEFINED HumanDecisionCode `value:"0"`

	// Cancel [1]
	CANCEL CancelTypeCode `value:"1"`

	// Abort [2]
	ABORT CancelTypeCode `value:"2"`

	IsValid func(int) bool
	String  func(int) string
}

var CancelTypeCodes = &cancelTypeCode{
	UNDEFINED: 0, // Undefined [0]
	CANCEL:    1, // Cancel [1]
	ABORT:     2, // Abort [2]
	IsValid:   isValidCancelTypeCode,
	String:    stringCancelTypeCode,
}

func isValidCancelTypeCode(code int) bool {
	return code >= 0 && code <= 2
}

var cancelTypeCodes = []string{
	"UNDEFINED",
	"CANCEL",
	"ABORT",
}

func stringCancelTypeCode(code int) string {
	if isValidCancelTypeCode(code) {
		return cancelTypeCodes[code]
	} else {
		return "UNKNOWN"
	}
}

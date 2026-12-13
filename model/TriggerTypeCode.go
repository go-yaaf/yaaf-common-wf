package model

// TriggerTypeCode represents how an initial workflow step is triggered
// @Enum
type TriggerTypeCode = int

// List of workflow initial step trigger type codes
// @EnumValuesFor: TriggerTypeCode
type triggerTypeCode struct {
	// Undefined [0]
	UNDEFINED TriggerTypeCode `value:"0"`

	// Manual trigger [1]
	MANUAL TriggerTypeCode `value:"1"`

	// Entity change based trigger [2]
	ENTITY_CHANGE TriggerTypeCode `value:"2"`

	// Time / schedule trigger [3]
	TIME TriggerTypeCode `value:"3"`

	IsValid func(int) bool
	String  func(int) string
}

var TriggerTypeCodes = &triggerTypeCode{
	UNDEFINED:     0, // Undefined [0]
	MANUAL:        1, // Manual [1]
	ENTITY_CHANGE: 2, // Entity Change [2]
	TIME:          3, // Time [3]
	IsValid:       isValidTriggerTypeCodes,
	String:        stringTriggerTypeCodes,
}

func isValidTriggerTypeCodes(code int) bool {
	return code >= 0 && code <= 3
}

var triggerTypeCodes = []string{
	"UNDEFINED",
	"MANUAL",
	"ENTITY_CHANGE",
	"TIME",
}

func stringTriggerTypeCodes(code int) string {
	if isValidTriggerTypeCodes(code) {
		return triggerTypeCodes[code]
	}
	return "UNKNOWN"
}

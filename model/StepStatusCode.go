package model

// StepStatusCode represents the workflow step current status
// @Enum
type StepStatusCode = int

// List of workflow step status codes
// @EnumValuesFor: StepStatusCode
type stepStatusCode struct {
	// Undefined [0]
	UNDEFINED StepStatusCode `value:"0"`

	// Pending [1]
	PENDING StepStatusCode `value:"1"`

	// Running [2]
	RUNNING StepStatusCode `value:"2"`

	// Completed [3]
	COMPLETED StepStatusCode `value:"3"`

	// Failed [4]
	FAILED StepStatusCode `value:"4"`

	// Skipped [5]
	SKIPPED StepStatusCode `value:"5"`

	// Compensation [6]
	COMPENSATION StepStatusCode `value:"6"`

	// Rolled Back [7]
	ROLLED_BACK StepStatusCode `value:"7"`

	// Waiting Decision [8]
	WAITING StepStatusCode `value:"8"`

	// Confirmed [9]
	CONFIRMED StepStatusCode `value:"9"`

	// Rejected [10]
	REJECTED StepStatusCode `value:"10"`

	// Paused [11]
	PAUSED StepStatusCode `value:"11"`

	IsValid func(int) bool
	String  func(int) string
}

var StepStatusCodes = &stepStatusCode{
	UNDEFINED:    0,  // Undefined [0]
	PENDING:      1,  // Pending [1]
	RUNNING:      2,  // Running [2]
	COMPLETED:    3,  // Completed [3]
	FAILED:       4,  // Failed [4]
	SKIPPED:      5,  // Skipped [5]
	COMPENSATION: 6,  // Compensation [6]
	ROLLED_BACK:  7,  // Rolled Back [7]
	WAITING:      8,  // Waiting Decision [8]
	CONFIRMED:    9,  // Confirmed [9]
	REJECTED:     10, // Rejected [10]
	PAUSED:       11, // Paused [11]
	IsValid:      isValidStepStatusCodes,
	String:       stringStepStatusCodes,
}

func isValidStepStatusCodes(code int) bool {
	return code >= 0 && code <= 11
}

var stepStatusCodes = []string{
	"UNDEFINED",
	"PENDING",
	"RUNNING",
	"COMPLETED",
	"FAILED",
	"SKIPPED",
	"COMPENSATION",
	"ROLLED_BACK",
	"WAITING",
	"CONFIRMED",
	"REJECTED",
	"PAUSED",
}

func stringStepStatusCodes(code int) string {
	if isValidStepStatusCodes(code) {
		return stepStatusCodes[code]
	} else {
		return "UNKNOWN"
	}
}

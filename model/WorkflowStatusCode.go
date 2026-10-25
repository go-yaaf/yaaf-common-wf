package model

// WorkflowStatusCode represents the workflow current status
// @Enum
type WorkflowStatusCode = int

// List of workflow status codes
// @EnumValuesFor: WorkflowStatusCode
type workflowStatusCode struct {
	// Undefined [0]
	UNDEFINED WorkflowStatusCode `value:"0"`

	// Pending [1]
	PENDING WorkflowStatusCode `value:"1"`

	// Running [2]
	RUNNING WorkflowStatusCode `value:"2"`

	// Completed [3]
	COMPLETED WorkflowStatusCode `value:"3"`

	// Failed [4]
	FAILED WorkflowStatusCode `value:"4"`

	// Rolling back [5]
	ROLLING_BACK WorkflowStatusCode `value:"5"`

	// Cancelling [6]
	CANCELLING WorkflowStatusCode `value:"6"`

	// Cancelled [7]
	CANCELLED WorkflowStatusCode `value:"7"`

	// Aborted [8]
	ABORTED WorkflowStatusCode `value:"8"`

	// Dead Letter Queue [9]
	DLQ WorkflowStatusCode `value:"9"`

	IsValid func(int) bool
	String  func(int) string
}

var WorkflowStatusCodes = &workflowStatusCode{
	UNDEFINED:    0, // Undefined [0]
	PENDING:      1, // Pending [1]
	RUNNING:      2, // Running [2]
	COMPLETED:    3, // Completed [3]
	FAILED:       4, // Failed [4]
	ROLLING_BACK: 5, // Rolling Back [5]
	CANCELLING:   6, // Cancelling [6]
	CANCELLED:    7, // Cancelled [7]
	ABORTED:      8, // Aborted [8]
	DLQ:          9, // DLQ [9]
	IsValid:      isValidWorkflowStatusCodes,
	String:       stringWorkflowStatusCodes,
}

func isValidWorkflowStatusCodes(code int) bool {
	return code >= 0 && code <= 9
}

var workflowStatusCodes = []string{
	"UNDEFINED",
	"PENDING",
	"RUNNING",
	"COMPLETED",
	"FAILED",
	"ROLLING_BACK",
	"CANCELLING",
	"CANCELLED",
	"ABORTED",
	"DLQ",
}

func stringWorkflowStatusCodes(code int) string {
	if isValidWorkflowStatusCodes(code) {
		return workflowStatusCodes[code]
	} else {
		return "UNKNOWN"
	}
}

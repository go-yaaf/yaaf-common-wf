package model

// WorkflowStatusCode represents the current status of a workflow instance or step execution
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

	// Canceled [5]
	CANCELED WorkflowStatusCode `value:"5"`

	IsValid func(int) bool
	String  func(int) string
}

var WorkflowStatusCodes = &workflowStatusCode{
	UNDEFINED: 0, // Undefined [0]
	PENDING:   1, // Pending [1]
	RUNNING:   2, // Running [2]
	COMPLETED: 3, // Completed [3]
	FAILED:    4, // Failed [4]
	CANCELED:  5, // Canceled [5]
	IsValid:   isValidWorkflowStatusCodes,
	String:    stringWorkflowStatusCodes,
}

func isValidWorkflowStatusCodes(code int) bool {
	return code >= 0 && code <= 5
}

var workflowStatusCodes = []string{
	"UNDEFINED",
	"PENDING",
	"RUNNING",
	"COMPLETED",
	"FAILED",
	"CANCELED",
}

func stringWorkflowStatusCodes(code int) string {
	if isValidWorkflowStatusCodes(code) {
		return workflowStatusCodes[code]
	}
	return "UNKNOWN"
}

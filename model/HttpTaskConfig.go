package model

// region HTTP Task Configuration --------------------------------------------------------------------------------------

// HttpTaskConfig model represents the typed configuration for an HTTP task step.
// All string fields (Verb, Endpoint, Headers values, Body) support runtime {{...}} placeholders
// resolved against the step input, workflow GlobalContext, and workflow/step Config.
// @Data
type HttpTaskConfig struct {
	Verb              HttpVerb          `json:"verb"`                        // HTTP verb (GET, POST, PUT, DELETE)
	Endpoint          string            `json:"endpoint"`                    // Target HTTP/REST endpoint URL
	Headers           map[string]string `json:"headers,omitempty"`           // HTTP request headers (key -> value)
	Body              string            `json:"body,omitempty"`              // HTTP request body
	TimeoutSec        int               `json:"timeoutSec,omitempty"`        // Optional request timeout in seconds (default: 30)
	FailOnErrorStatus bool              `json:"failOnErrorStatus,omitempty"` // Fail the step when HTTP status >= 400
}

// endregion

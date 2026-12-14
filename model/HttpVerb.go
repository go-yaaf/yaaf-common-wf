package model

import "strings"

// HttpVerb represents the HTTP method for an HTTP task
// @Enum
type HttpVerb = string

// List of supported HTTP verbs
// @EnumValuesFor: HttpVerb
type httpVerb struct {
	// HTTP GET method
	GET HttpVerb `value:"GET"`

	// HTTP POST method
	POST HttpVerb `value:"POST"`

	// HTTP PUT method
	PUT HttpVerb `value:"PUT"`

	// HTTP DELETE method
	DELETE HttpVerb `value:"DELETE"`

	IsValid func(string) bool
}

var HttpVerbs = &httpVerb{
	GET:     "GET",
	POST:    "POST",
	PUT:     "PUT",
	DELETE:  "DELETE",
	IsValid: isValidHttpVerb,
}

func isValidHttpVerb(verb string) bool {
	switch strings.ToUpper(strings.TrimSpace(verb)) {
	case "GET", "POST", "PUT", "DELETE":
		return true
	default:
		return false
	}
}

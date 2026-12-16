package model

// region Messaging Task Configuration ---------------------------------------------------------------------------------

// MessagingTaskConfig model represents the typed configuration for a message-bus publish/push task step.
// All string fields support runtime {{...}} placeholders.
// @Data
type MessagingTaskConfig struct {
	Pattern   string            `json:"pattern,omitempty"`   // Delivery pattern: "PUBLISH" (pub/sub topic) or "PUSH" (work queue); default: "PUBLISH"
	Topic     string            `json:"topic"`               // Target topic, channel, or queue name
	OpCode    int               `json:"opCode,omitempty"`    // Optional operational code on IMessage
	Addressee string            `json:"addressee,omitempty"` // Optional addressee / routing key
	SessionId string            `json:"sessionId,omitempty"` // Optional session / correlation ID
	Headers   map[string]string `json:"headers,omitempty"`   // Optional message metadata headers
	Payload   string            `json:"payload,omitempty"`   // JSON or text payload (defaults to step input JSON when empty)
}

// endregion

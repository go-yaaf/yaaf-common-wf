package model

// region SMTP Task Configuration --------------------------------------------------------------------------------------

// SmtpTaskConfig model represents the typed configuration for an SMTP email task step.
// All string fields (Host, User, Password, From, To, Cc, Bcc, Subject, Body, ContentType) support
// runtime {{...}} placeholders resolved against the step input, workflow GlobalContext, and workflow/step Config.
// @Data
type SmtpTaskConfig struct {
	Host               string   `json:"host"`                         // SMTP server DNS name or IP address
	Port               int      `json:"port,omitempty"`               // SMTP server port number (default: 587)
	User               string   `json:"user,omitempty"`               // SMTP authentication username
	Password           string   `json:"password,omitempty"`           // SMTP authentication password
	UseTLS             bool     `json:"useTls,omitempty"`             // Use implicit TLS (default: true when port == 465)
	InsecureSkipVerify bool     `json:"insecureSkipVerify,omitempty"` // Skip TLS certificate verification (dev/test only)
	From               string   `json:"from"`                         // Sender email address
	To                 []string `json:"to"`                           // Recipient email addresses
	Cc                 []string `json:"cc,omitempty"`                 // CC recipient email addresses
	Bcc                []string `json:"bcc,omitempty"`                // BCC recipient email addresses
	Subject            string   `json:"subject"`                      // Email subject line (supports placeholders)
	Body               string   `json:"body,omitempty"`               // Email body text or HTML (supports placeholders)
	ContentType        string   `json:"contentType,omitempty"`        // MIME content type (e.g. text/plain or text/html; default: text/plain)
}

// endregion

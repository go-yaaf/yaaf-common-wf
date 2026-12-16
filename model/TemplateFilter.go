package model

// region Template Filter ----------------------------------------------------------------------------------------------

// TemplateFilter model specifies optional query criteria for listing workflow templates
// @Data
type TemplateFilter struct {
	Category TemplateCategory `json:"category,omitempty"` // Filter by template category (Event, Alert, Insight, Action)
	Vendor   string           `json:"vendor,omitempty"`   // Filter by vendor name
	Search   string           `json:"search,omitempty"`   // Case-insensitive search across name, description, vendor, and config keys
	Limit    int              `json:"limit,omitempty"`    // Maximum number of results to return
	Offset   int              `json:"offset,omitempty"`   // Number of results to skip
}

// endregion

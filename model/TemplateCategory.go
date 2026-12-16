package model

import "strings"

// TemplateCategory represents the functional category of a workflow template
// @Enum
type TemplateCategory = string

// List of supported workflow template categories
// @EnumValuesFor: TemplateCategory
type templateCategory struct {
	// Event-driven integration template [Event]
	EVENT TemplateCategory `value:"Event"`

	// Alerting and incident escalation template [Alert]
	ALERT TemplateCategory `value:"Alert"`

	// AI enrichment, digest, and analytical insight template [Insight]
	INSIGHT TemplateCategory `value:"Insight"`

	// Automated execution and operational action template [Action]
	ACTION TemplateCategory `value:"Action"`

	IsValid   func(string) bool
	Normalize func(string) (TemplateCategory, bool)
}

var TemplateCategories = &templateCategory{
	EVENT:     "Event",   // Event-driven integration template
	ALERT:     "Alert",   // Alerting and incident escalation template
	INSIGHT:   "Insight", // AI enrichment, digest, and analytical insight template
	ACTION:    "Action",  // Automated execution and operational action template
	IsValid:   isValidTemplateCategory,
	Normalize: normalizeTemplateCategory,
}

func isValidTemplateCategory(cat string) bool {
	_, ok := normalizeTemplateCategory(cat)
	return ok
}

func normalizeTemplateCategory(cat string) (TemplateCategory, bool) {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "event":
		return "Event", true
	case "alert":
		return "Alert", true
	case "insight":
		return "Insight", true
	case "action":
		return "Action", true
	default:
		return "", false
	}
}

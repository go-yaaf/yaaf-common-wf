package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Template --------------------------------------------------------------------------------------------

// WorkflowTemplate entity represents a reusable, categorized workflow template stored in the database
// with vendor metadata, configuration variables, and the step/transition blueprint
// @Entity: wf_tmpl
type WorkflowTemplate struct {
	BaseEntityEx
	Name        string                  `json:"name"`                  // Template display name
	Version     string                  `json:"version,omitempty"`     // Template version
	Description string                  `json:"description,omitempty"` // Template description
	Category    TemplateCategory        `json:"category"`              // Template category (Event, Alert, Insight, Action)
	Vendor      string                  `json:"vendor,omitempty"`      // Vendor or third-party system name
	SampleInput string                  `json:"sampleInput,omitempty"` // Optional sample JSON input payload for testing
	StartStepId string                  `json:"startStepId"`           // ID of the entry step where execution starts
	Config      []Tuple[string, string] `json:"config,omitempty"`      // Read-only global configuration variables (string key-value tuples) referenced as config.XXX
	Context     Json                    `json:"context,omitempty"`     // Initial shared workflow context variables accessible via ctx.XXX
	Steps       []StepDefinition        `json:"steps"`                 // Flat list of independent workflow steps
	Transitions []Transition            `json:"transitions,omitempty"` // Workflow-level wiring between steps
}

func (a *WorkflowTemplate) TABLE() string { return "wf_tmpl" }
func (a *WorkflowTemplate) NAME() string  { return a.Name }

// NewWorkflowTemplate is a factory method to create a new WorkflowTemplate entity instance
func NewWorkflowTemplate() Entity {
	return &WorkflowTemplate{
		BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)},
		Category:     TemplateCategories.ACTION,
		Config:       make([]Tuple[string, string], 0),
		Context:      make(Json),
		Steps:        make([]StepDefinition, 0),
		Transitions:  make([]Transition, 0),
	}
}

// ToDefinition converts the template blueprint into an independent WorkflowDefinition copy.
func (a *WorkflowTemplate) ToDefinition() *WorkflowDefinition {
	if a == nil {
		return nil
	}
	return &WorkflowDefinition{
		BaseEntityEx: BaseEntityEx{
			Id:        a.Id,
			CreatedOn: a.CreatedOn,
			UpdatedOn: a.UpdatedOn,
			Props:     cloneJsonDeep(a.Props),
		},
		Name:        a.Name,
		Version:     a.Version,
		Description: a.Description,
		StartStepId: a.StartStepId,
		Config:      append([]Tuple[string, string](nil), a.Config...),
		Context:     cloneJsonDeep(a.Context),
		Steps:       cloneStepDefinitions(a.Steps),
		Transitions: append([]Transition(nil), a.Transitions...),
	}
}

// NewTemplateFromDefinition constructs a WorkflowTemplate entity from an existing WorkflowDefinition blueprint.
func NewTemplateFromDefinition(def *WorkflowDefinition, category TemplateCategory, vendor, sampleInput string) *WorkflowTemplate {
	if def == nil {
		return NewWorkflowTemplate().(*WorkflowTemplate)
	}
	createdOn := def.CreatedOn
	if createdOn == 0 {
		createdOn = Now()
	}
	updatedOn := def.UpdatedOn
	if updatedOn == 0 {
		updatedOn = Now()
	}
	return &WorkflowTemplate{
		BaseEntityEx: BaseEntityEx{
			Id:        def.Id,
			CreatedOn: createdOn,
			UpdatedOn: updatedOn,
			Props:     cloneJsonDeep(def.Props),
		},
		Name:        def.Name,
		Version:     def.Version,
		Description: def.Description,
		Category:    category,
		Vendor:      vendor,
		SampleInput: sampleInput,
		StartStepId: def.StartStepId,
		Config:      append([]Tuple[string, string](nil), def.Config...),
		Context:     cloneJsonDeep(def.Context),
		Steps:       cloneStepDefinitions(def.Steps),
		Transitions: append([]Transition(nil), def.Transitions...),
	}
}

func cloneStepDefinitions(src []StepDefinition) []StepDefinition {
	if src == nil {
		return nil
	}
	out := make([]StepDefinition, len(src))
	for i, s := range src {
		cp := s
		cp.Config = cloneJsonDeep(s.Config)
		cp.SetContext = cloneJsonDeep(s.SetContext)
		if s.HttpConfig != nil {
			hc := *s.HttpConfig
			if s.HttpConfig.Headers != nil {
				hc.Headers = make(map[string]string, len(s.HttpConfig.Headers))
				for k, v := range s.HttpConfig.Headers {
					hc.Headers[k] = v
				}
			}
			cp.HttpConfig = &hc
		}
		if s.SmtpConfig != nil {
			sc := *s.SmtpConfig
			if s.SmtpConfig.To != nil {
				sc.To = append([]string(nil), s.SmtpConfig.To...)
			}
			if s.SmtpConfig.Cc != nil {
				sc.Cc = append([]string(nil), s.SmtpConfig.Cc...)
			}
			if s.SmtpConfig.Bcc != nil {
				sc.Bcc = append([]string(nil), s.SmtpConfig.Bcc...)
			}
			cp.SmtpConfig = &sc
		}
		if s.MessagingConfig != nil {
			mc := *s.MessagingConfig
			if s.MessagingConfig.Headers != nil {
				mc.Headers = make(map[string]string, len(s.MessagingConfig.Headers))
				for k, v := range s.MessagingConfig.Headers {
					mc.Headers[k] = v
				}
			}
			cp.MessagingConfig = &mc
		}
		if s.DbConfig != nil {
			dc := *s.DbConfig
			if s.DbConfig.Params != nil {
				dc.Params = append([]string(nil), s.DbConfig.Params...)
			}
			cp.DbConfig = &dc
		}
		if s.CacheConfig != nil {
			cc := *s.CacheConfig
			cp.CacheConfig = &cc
		}
		if s.AiConfig != nil {
			ac := *s.AiConfig
			cp.AiConfig = &ac
		}
		out[i] = cp
	}
	return out
}

// endregion

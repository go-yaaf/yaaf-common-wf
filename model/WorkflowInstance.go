package model

import (
	"encoding/json"

	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Workflow Instance --------------------------------------------------------------------------------------------

// WorkflowInstance entity tracks the runtime state, inputs, outputs, and step execution history of a workflow run
// @Entity: wf_inst
type WorkflowInstance struct {
	BaseEntityEx
	WorkflowId      string             `json:"workflowId"`                // Workflow definition ID
	WorkflowVersion string             `json:"workflowVersion,omitempty"` // Workflow definition version
	Status          WorkflowStatusCode `json:"status"`                    // Current workflow execution status
	Input           json.RawMessage    `json:"input,omitempty"`           // Initial workflow input JSON
	Output          json.RawMessage    `json:"output,omitempty"`          // Final workflow output JSON
	Error           string             `json:"error,omitempty"`           // Error message if failed or canceled
	Context         Json               `json:"context,omitempty"`         // Shared runtime global context variables set/read by steps
	Steps           []StepInstance     `json:"steps"`                     // Ordered log of step instances
	StartedOn       Timestamp          `json:"startedOn"`                 // Workflow start time [Epoch milliseconds Timestamp]
	CompletedOn     Timestamp          `json:"completedOn,omitempty"`     // Workflow end time [Epoch milliseconds Timestamp]
}

func (a *WorkflowInstance) TABLE() string { return "wf_inst" }
func (a *WorkflowInstance) NAME() string  { return a.WorkflowId }

// NewWorkflowInstance is a factory method to create a new instance
func NewWorkflowInstance() Entity {
	return &WorkflowInstance{
		BaseEntityEx: BaseEntityEx{CreatedOn: Now(), UpdatedOn: Now(), Id: GUID(), Props: make(Json)},
		Context:      make(Json),
		Steps:        make([]StepInstance, 0),
	}
}

// Clone returns a deep copy of the WorkflowInstance so callers and stores do not share mutable slices
func (a *WorkflowInstance) Clone() *WorkflowInstance {
	if a == nil {
		return nil
	}
	cp := *a
	if a.Props != nil {
		cp.Props = cloneJsonDeep(a.Props)
	}
	if a.Context != nil {
		cp.Context = cloneJsonDeep(a.Context)
	}
	cp.Input = cloneRawJSON(a.Input)
	cp.Output = cloneRawJSON(a.Output)
	if a.Steps != nil {
		cp.Steps = make([]StepInstance, len(a.Steps))
		for i, s := range a.Steps {
			sc := s
			sc.Input = cloneRawJSON(s.Input)
			sc.Output = cloneRawJSON(s.Output)
			if s.Variables != nil {
				sc.Variables = cloneJsonDeep(s.Variables)
			}
			if s.ContextBefore != nil {
				sc.ContextBefore = cloneJsonDeep(s.ContextBefore)
			}
			if s.Context != nil {
				sc.Context = cloneJsonDeep(s.Context)
			}
			cp.Steps[i] = sc
		}
	}
	return &cp
}

func cloneJsonDeep(src Json) Json {
	if src == nil {
		return nil
	}
	cp := make(Json, len(src))
	for k, v := range src {
		cp[k] = cloneValueDeep(v)
	}
	return cp
}

func cloneValueDeep(v any) any {
	switch val := v.(type) {
	case Json:
		return cloneJsonDeep(val)
	case map[string]any:
		cp := make(map[string]any, len(val))
		for k, item := range val {
			cp[k] = cloneValueDeep(item)
		}
		return cp
	case map[string]string:
		cp := make(map[string]string, len(val))
		for k, item := range val {
			cp[k] = item
		}
		return cp
	case []any:
		cp := make([]any, len(val))
		for i, item := range val {
			cp[i] = cloneValueDeep(item)
		}
		return cp
	case []string:
		return append([]string(nil), val...)
	default:
		return v
	}
}

func cloneRawJSON(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	return cp
}

// endregion

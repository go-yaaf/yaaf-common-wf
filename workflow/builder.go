package workflow

import (
	"time"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// StepOption configures optional attributes on a model.StepDefinition.
type StepOption func(*model.StepDefinition)

// WithStepName sets a human-readable display name on a step.
func WithStepName(name string) StepOption {
	return func(s *model.StepDefinition) {
		s.Name = name
	}
}

// WithConfig sets a single step-level configuration variable (overrides workflow-level config of the same key).
func WithConfig(key string, value any) StepOption {
	return func(s *model.StepDefinition) {
		if s.Config == nil {
			s.Config = make(entity.Json)
		}
		s.Config[key] = value
	}
}

// WithConfigs merges a map of step-level configuration variables onto a step.
func WithConfigs(vars entity.Json) StepOption {
	return func(s *model.StepDefinition) {
		if len(vars) == 0 {
			return
		}
		if s.Config == nil {
			s.Config = make(entity.Json, len(vars))
		}
		for k, v := range vars {
			s.Config[k] = v
		}
	}
}

// WithDelay configures a delay before the step executes.
func WithDelay(d time.Duration) StepOption {
	return func(s *model.StepDefinition) {
		if d > 0 {
			s.DelayMs = d.Milliseconds()
		}
	}
}

// WithTimeout configures a per-attempt execution timeout for the step.
func WithTimeout(d time.Duration) StepOption {
	return func(s *model.StepDefinition) {
		if d > 0 {
			s.TimeoutMs = d.Milliseconds()
		}
	}
}

// WithRetry configures the maximum retry count and delay between retries on step failure.
func WithRetry(maxRetries int, retryDelay time.Duration) StepOption {
	return func(s *model.StepDefinition) {
		if maxRetries > 0 {
			s.MaxRetries = maxRetries
		}
		if retryDelay > 0 {
			s.RetryDelayMs = retryDelay.Milliseconds()
		}
	}
}

// WithSetContext configures a variable to be written to the workflow's GlobalContext
// after the step succeeds. A string value starting with "$." (e.g. "$.body.id") or "$"
// extracts the corresponding value from the step's JSON output; all other values are stored literally.
func WithSetContext(key string, value any) StepOption {
	return func(s *model.StepDefinition) {
		if s.SetContext == nil {
			s.SetContext = make(entity.Json)
		}
		s.SetContext[key] = value
	}
}

// WithSetContexts merges a map of variables to be written to GlobalContext after step success.
func WithSetContexts(vars entity.Json) StepOption {
	return func(s *model.StepDefinition) {
		if len(vars) == 0 {
			return
		}
		if s.SetContext == nil {
			s.SetContext = make(entity.Json, len(vars))
		}
		for k, v := range vars {
			s.SetContext[k] = v
		}
	}
}

// WorkflowBuilder provides a fluent programmatic API for constructing a flat list of
// independent steps and wiring them together with workflow-level transitions.
type WorkflowBuilder struct {
	def model.WorkflowDefinition
}

// NewBuilder creates a new WorkflowBuilder with the given workflow ID and display name.
func NewBuilder(id, name string) *WorkflowBuilder {
	now := entity.Now()
	return &WorkflowBuilder{
		def: model.WorkflowDefinition{
			BaseEntityEx: entity.BaseEntityEx{
				Id:        id,
				CreatedOn: now,
				UpdatedOn: now,
				Props:     make(entity.Json),
			},
			Name:        name,
			Steps:       make([]model.StepDefinition, 0),
			Transitions: make([]model.Transition, 0),
		},
	}
}

// Version sets the workflow version string.
func (b *WorkflowBuilder) Version(version string) *WorkflowBuilder {
	b.def.Version = version
	return b
}

// Description sets the workflow description.
func (b *WorkflowBuilder) Description(description string) *WorkflowBuilder {
	b.def.Description = description
	return b
}

// Config sets a global workflow-level configuration variable shared across all steps.
func (b *WorkflowBuilder) Config(key string, value any) *WorkflowBuilder {
	if b.def.Config == nil {
		b.def.Config = make(entity.Json)
	}
	b.def.Config[key] = value
	return b
}

// Configs merges a map of global workflow-level configuration variables shared across all steps.
func (b *WorkflowBuilder) Configs(vars entity.Json) *WorkflowBuilder {
	if len(vars) == 0 {
		return b
	}
	if b.def.Config == nil {
		b.def.Config = make(entity.Json, len(vars))
	}
	for k, v := range vars {
		b.def.Config[k] = v
	}
	return b
}

// Start sets the entry step ID where workflow execution begins.
// If not called explicitly, Build defaults StartStepId to the INITIAL step.
func (b *WorkflowBuilder) Start(stepID string) *WorkflowBuilder {
	b.def.StartStepId = stepID
	return b
}

// AddInitial adds the workflow's initial (trigger) step and sets StartStepId to id.
// trigger defaults to model.TriggerTypeCodes.MANUAL if UNDEFINED.
func (b *WorkflowBuilder) AddInitial(id string, trigger model.TriggerTypeCode, opts ...StepOption) *WorkflowBuilder {
	if trigger == model.TriggerTypeCodes.UNDEFINED {
		trigger = model.TriggerTypeCodes.MANUAL
	}
	step := model.StepDefinition{
		Id:      id,
		Type:    model.StepTypeCodes.INITIAL,
		Trigger: trigger,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	b.def.StartStepId = id
	return b
}

// AddFinal adds a terminal (final) step to the workflow.
func (b *WorkflowBuilder) AddFinal(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:   id,
		Type: model.StepTypeCodes.FINAL,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// AddTask adds an independent task step to the workflow.
func (b *WorkflowBuilder) AddTask(id, task string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:   id,
		Type: model.StepTypeCodes.TASK,
		Task: task,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// AddFork adds a parallel fork control step (fail-fast: cancels sibling branches on first error).
func (b *WorkflowBuilder) AddFork(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.FORK,
		FailFast: true,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// AddForkWaitAll adds a parallel fork control step that waits for all branches to finish
// even if one or more branches fail.
func (b *WorkflowBuilder) AddForkWaitAll(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.FORK,
		FailFast: false,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// AddJoin adds a parallel join control step that aggregates incoming branch outputs into a JSON object.
func (b *WorkflowBuilder) AddJoin(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:   id,
		Type: model.StepTypeCodes.JOIN,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// AddCondition adds a conditional routing control step.
func (b *WorkflowBuilder) AddCondition(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:   id,
		Type: model.StepTypeCodes.CONDITION,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// Connect wires an unconditional transition from one step to another.
func (b *WorkflowBuilder) Connect(from, to string) *WorkflowBuilder {
	b.def.Transitions = append(b.def.Transitions, model.Transition{
		From: from,
		To:   to,
	})
	return b
}

// ConnectWhen wires a conditional transition from one step to another.
// condition may be a JSON expression (e.g. "amount > 100") or a registered ConditionFunc name.
func (b *WorkflowBuilder) ConnectWhen(from, to, condition string) *WorkflowBuilder {
	b.def.Transitions = append(b.def.Transitions, model.Transition{
		From:      from,
		To:        to,
		Condition: condition,
	})
	return b
}

// ConnectDefault wires the fallback transition taken when no conditional transition matches.
func (b *WorkflowBuilder) ConnectDefault(from, to string) *WorkflowBuilder {
	b.def.Transitions = append(b.def.Transitions, model.Transition{
		From:      from,
		To:        to,
		IsDefault: true,
	})
	return b
}

// Chain wires a sequence of step IDs unconditionally: stepIDs[0] -> stepIDs[1] -> ...
func (b *WorkflowBuilder) Chain(stepIDs ...string) *WorkflowBuilder {
	for i := 0; i < len(stepIDs)-1; i++ {
		b.Connect(stepIDs[i], stepIDs[i+1])
	}
	return b
}

// Build validates and returns the constructed model.WorkflowDefinition.
func (b *WorkflowBuilder) Build() (*model.WorkflowDefinition, error) {
	copyDef := b.def
	copyDef.Config = cloneJsonMap(b.def.Config)
	copyDef.Steps = make([]model.StepDefinition, len(b.def.Steps))
	for i, s := range b.def.Steps {
		s.Config = cloneJsonMap(s.Config)
		s.SetContext = cloneJsonMap(s.SetContext)
		copyDef.Steps[i] = s
	}
	copyDef.Transitions = append([]model.Transition(nil), b.def.Transitions...)
	if copyDef.StartStepId == "" {
		for _, s := range copyDef.Steps {
			if s.Type == model.StepTypeCodes.INITIAL {
				copyDef.StartStepId = s.Id
				break
			}
		}
	}
	if err := ValidateDefinition(&copyDef); err != nil {
		return nil, err
	}
	return &copyDef, nil
}

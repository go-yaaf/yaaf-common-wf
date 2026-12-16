package workflow

import (
	"sort"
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

// WithHttpConfig attaches a typed model.HttpTaskConfig to an HTTP task step.
func WithHttpConfig(cfg model.HttpTaskConfig) StepOption {
	return func(s *model.StepDefinition) {
		cp := cfg
		if cfg.Headers != nil {
			cp.Headers = make(map[string]string, len(cfg.Headers))
			for k, v := range cfg.Headers {
				cp.Headers[k] = v
			}
		}
		s.HttpConfig = &cp
	}
}

// WithSmtpConfig attaches a typed model.SmtpTaskConfig to an SMTP task step.
func WithSmtpConfig(cfg model.SmtpTaskConfig) StepOption {
	return func(s *model.StepDefinition) {
		cp := cloneSmtpConfig(cfg)
		s.SmtpConfig = &cp
	}
}

// WithMessagingConfig attaches a typed model.MessagingTaskConfig to a Messaging task step.
func WithMessagingConfig(cfg model.MessagingTaskConfig) StepOption {
	return func(s *model.StepDefinition) {
		cp := cloneMessagingConfig(cfg)
		s.MessagingConfig = &cp
	}
}

// WithDbConfig attaches a typed model.DbTaskConfig to a Database task step.
func WithDbConfig(cfg model.DbTaskConfig) StepOption {
	return func(s *model.StepDefinition) {
		cp := cloneDbConfig(cfg)
		s.DbConfig = &cp
	}
}

// WithCacheConfig attaches a typed model.CacheTaskConfig to a Cache task step.
func WithCacheConfig(cfg model.CacheTaskConfig) StepOption {
	return func(s *model.StepDefinition) {
		cp := cfg
		s.CacheConfig = &cp
	}
}

// WithAiConfig attaches a typed model.AiTaskConfig to an AI/LLM task step.
func WithAiConfig(cfg model.AiTaskConfig) StepOption {
	return func(s *model.StepDefinition) {
		cp := cfg
		s.AiConfig = &cp
	}
}

func cloneSmtpConfig(cfg model.SmtpTaskConfig) model.SmtpTaskConfig {
	cp := cfg
	if cfg.To != nil {
		cp.To = append([]string(nil), cfg.To...)
	}
	if cfg.Cc != nil {
		cp.Cc = append([]string(nil), cfg.Cc...)
	}
	if cfg.Bcc != nil {
		cp.Bcc = append([]string(nil), cfg.Bcc...)
	}
	return cp
}

func cloneMessagingConfig(cfg model.MessagingTaskConfig) model.MessagingTaskConfig {
	cp := cfg
	if cfg.Headers != nil {
		cp.Headers = make(map[string]string, len(cfg.Headers))
		for k, v := range cfg.Headers {
			cp.Headers[k] = v
		}
	}
	return cp
}

func cloneDbConfig(cfg model.DbTaskConfig) model.DbTaskConfig {
	cp := cfg
	if cfg.Params != nil {
		cp.Params = append([]string(nil), cfg.Params...)
	}
	return cp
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
			Config:      make([]entity.Tuple[string, string], 0),
			Context:     make(entity.Json),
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

// Config sets a read-only workflow-level global configuration parameter (string key-value tuple)
// referenced by steps via config.XXX. If key already exists, its value is updated in place.
func (b *WorkflowBuilder) Config(key, value string) *WorkflowBuilder {
	for i := range b.def.Config {
		if b.def.Config[i].Key == key {
			b.def.Config[i].Value = value
			return b
		}
	}
	b.def.Config = append(b.def.Config, entity.Tuple[string, string]{Key: key, Value: value})
	return b
}

// Configs merges a map of read-only workflow-level global configuration parameters (sorted by key).
func (b *WorkflowBuilder) Configs(vars map[string]string) *WorkflowBuilder {
	if len(vars) == 0 {
		return b
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.Config(k, vars[k])
	}
	return b
}

// ConfigTuples appends/updates read-only workflow-level global configuration tuples.
func (b *WorkflowBuilder) ConfigTuples(tuples ...entity.Tuple[string, string]) *WorkflowBuilder {
	for _, t := range tuples {
		b.Config(t.Key, t.Value)
	}
	return b
}

// Context sets an initial variable in the shared workflow context (ctx.XXX).
func (b *WorkflowBuilder) Context(key string, value any) *WorkflowBuilder {
	if b.def.Context == nil {
		b.def.Context = make(entity.Json)
	}
	b.def.Context[key] = value
	return b
}

// Contexts merges initial variables into the shared workflow context (ctx.XXX).
func (b *WorkflowBuilder) Contexts(vars entity.Json) *WorkflowBuilder {
	if len(vars) == 0 {
		return b
	}
	if b.def.Context == nil {
		b.def.Context = make(entity.Json, len(vars))
	}
	for k, v := range vars {
		b.def.Context[k] = v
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

// AddJoin adds a parallel join control step that aggregates incoming branch outputs into a JSON object
// (defaults to JoinModes.ALL, waiting for all incoming branches).
func (b *WorkflowBuilder) AddJoin(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.JOIN,
		JoinMode: model.JoinModes.ALL,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// AddJoinAny adds a parallel join control step that continues as soon as at least one incoming branch completes.
func (b *WorkflowBuilder) AddJoinAny(id string, opts ...StepOption) *WorkflowBuilder {
	step := model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.JOIN,
		JoinMode: model.JoinModes.ANY,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.def.Steps = append(b.def.Steps, step)
	return b
}

// WithJoinMode sets the synchronization mode (ALL or ANY) on a JOIN step.
func WithJoinMode(mode model.JoinMode) StepOption {
	return func(s *model.StepDefinition) {
		s.JoinMode = mode
	}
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
	copyDef.Config = cloneConfigTuples(b.def.Config)
	copyDef.Context = deepCloneJsonMap(b.def.Context)
	copyDef.Steps = make([]model.StepDefinition, len(b.def.Steps))
	for i, s := range b.def.Steps {
		s.Config = cloneJsonMap(s.Config)
		s.SetContext = cloneJsonMap(s.SetContext)
		if s.HttpConfig != nil {
			hc := *s.HttpConfig
			if s.HttpConfig.Headers != nil {
				hc.Headers = make(map[string]string, len(s.HttpConfig.Headers))
				for k, v := range s.HttpConfig.Headers {
					hc.Headers[k] = v
				}
			}
			s.HttpConfig = &hc
		}
		if s.SmtpConfig != nil {
			sc := cloneSmtpConfig(*s.SmtpConfig)
			s.SmtpConfig = &sc
		}
		if s.MessagingConfig != nil {
			mc := cloneMessagingConfig(*s.MessagingConfig)
			s.MessagingConfig = &mc
		}
		if s.DbConfig != nil {
			dc := cloneDbConfig(*s.DbConfig)
			s.DbConfig = &dc
		}
		if s.CacheConfig != nil {
			cc := *s.CacheConfig
			s.CacheConfig = &cc
		}
		if s.AiConfig != nil {
			ac := *s.AiConfig
			s.AiConfig = &ac
		}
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

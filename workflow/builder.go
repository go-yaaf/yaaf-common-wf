package workflow

import (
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

// WorkflowBuilder provides a fluent programmatic API for constructing model.WorkflowDefinition entities.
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
			Name:  name,
			Steps: make([]model.StepDefinition, 0),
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

// Step appends a sequential task step to the workflow.
func (b *WorkflowBuilder) Step(id, task string, opts ...StepOption) *WorkflowBuilder {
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

// Fork appends a parallel fork/join step that runs all branches concurrently and
// cancels sibling branches on the first error (fail-fast).
func (b *WorkflowBuilder) Fork(id string, branches ...model.BranchDefinition) *WorkflowBuilder {
	b.def.Steps = append(b.def.Steps, model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.PARALLEL,
		Branches: branches,
		FailFast: true,
	})
	return b
}

// ForkWaitAll appends a parallel fork/join step that waits for all branches to finish
// even if one or more branches fail.
func (b *WorkflowBuilder) ForkWaitAll(id string, branches ...model.BranchDefinition) *WorkflowBuilder {
	b.def.Steps = append(b.def.Steps, model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.PARALLEL,
		Branches: branches,
		FailFast: false,
	})
	return b
}

// Build validates and returns the constructed model.WorkflowDefinition.
func (b *WorkflowBuilder) Build() (*model.WorkflowDefinition, error) {
	copyDef := b.def
	copyDef.Steps = append([]model.StepDefinition(nil), b.def.Steps...)
	if err := ValidateDefinition(&copyDef); err != nil {
		return nil, err
	}
	return &copyDef, nil
}

// BranchBuilder builds the sequential steps inside a parallel branch.
type BranchBuilder struct {
	steps []model.StepDefinition
}

// Branch creates a named model.BranchDefinition using a callback with a BranchBuilder.
func Branch(name string, fn func(b *BranchBuilder)) model.BranchDefinition {
	bb := &BranchBuilder{steps: make([]model.StepDefinition, 0)}
	if fn != nil {
		fn(bb)
	}
	return model.BranchDefinition{
		Name:  name,
		Steps: bb.steps,
	}
}

// Step appends a sequential task step to the branch.
func (b *BranchBuilder) Step(id, task string, opts ...StepOption) *BranchBuilder {
	step := model.StepDefinition{
		Id:   id,
		Type: model.StepTypeCodes.TASK,
		Task: task,
	}
	for _, opt := range opts {
		opt(&step)
	}
	b.steps = append(b.steps, step)
	return b
}

// Fork appends a nested parallel fork/join step inside the branch (fail-fast).
func (b *BranchBuilder) Fork(id string, branches ...model.BranchDefinition) *BranchBuilder {
	b.steps = append(b.steps, model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.PARALLEL,
		Branches: branches,
		FailFast: true,
	})
	return b
}

// ForkWaitAll appends a nested parallel fork/join step inside the branch that waits for all branches.
func (b *BranchBuilder) ForkWaitAll(id string, branches ...model.BranchDefinition) *BranchBuilder {
	b.steps = append(b.steps, model.StepDefinition{
		Id:       id,
		Type:     model.StepTypeCodes.PARALLEL,
		Branches: branches,
		FailFast: false,
	})
	return b
}

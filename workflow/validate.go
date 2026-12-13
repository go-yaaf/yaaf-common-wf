package workflow

import (
	"fmt"
	"strings"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// ValidateDefinition checks the structural integrity of a WorkflowDefinition.
func ValidateDefinition(d *model.WorkflowDefinition) error {
	if d == nil {
		return fmt.Errorf("%w: definition is nil", ErrInvalidDefinition)
	}
	if strings.TrimSpace(d.Id) == "" {
		return fmt.Errorf("%w: workflow id is required", ErrInvalidDefinition)
	}
	if strings.TrimSpace(d.Name) == "" {
		return fmt.Errorf("%w: workflow name is required", ErrInvalidDefinition)
	}
	if len(d.Steps) == 0 {
		return fmt.Errorf("%w: workflow must contain at least one step", ErrInvalidDefinition)
	}

	seenIDs := make(map[string]struct{})
	return validateSteps(d.Steps, seenIDs)
}

// ValidateDefinitionTasks validates the workflow structure and verifies that every referenced
// task name is registered in the provided TaskRegistry.
func ValidateDefinitionTasks(d *model.WorkflowDefinition, reg *TaskRegistry) error {
	if err := ValidateDefinition(d); err != nil {
		return err
	}
	if reg == nil {
		return fmt.Errorf("%w: task registry is nil", ErrTaskNotFound)
	}
	return validateStepTasks(d.Steps, reg)
}

func validateSteps(steps []model.StepDefinition, seenIDs map[string]struct{}) error {
	for i, step := range steps {
		if strings.TrimSpace(step.Id) == "" {
			return fmt.Errorf("%w: step at index %d has empty id", ErrInvalidDefinition, i)
		}
		if _, exists := seenIDs[step.Id]; exists {
			return fmt.Errorf("%w: duplicate step id %q", ErrInvalidDefinition, step.Id)
		}
		seenIDs[step.Id] = struct{}{}

		switch step.Type {
		case model.StepTypeCodes.TASK:
			if strings.TrimSpace(step.Task) == "" {
				return fmt.Errorf("%w: task step %q must specify a task name", ErrInvalidDefinition, step.Id)
			}
			if len(step.Branches) > 0 {
				return fmt.Errorf("%w: task step %q cannot define branches", ErrInvalidDefinition, step.Id)
			}
		case model.StepTypeCodes.PARALLEL:
			if len(step.Branches) == 0 {
				return fmt.Errorf("%w: parallel step %q must define at least one branch", ErrInvalidDefinition, step.Id)
			}
			branchNames := make(map[string]struct{}, len(step.Branches))
			for j, br := range step.Branches {
				if strings.TrimSpace(br.Name) == "" {
					return fmt.Errorf("%w: parallel step %q has branch at index %d with empty name", ErrInvalidDefinition, step.Id, j)
				}
				if _, dup := branchNames[br.Name]; dup {
					return fmt.Errorf("%w: parallel step %q has duplicate branch name %q", ErrInvalidDefinition, step.Id, br.Name)
				}
				branchNames[br.Name] = struct{}{}
				if len(br.Steps) == 0 {
					return fmt.Errorf("%w: branch %q in parallel step %q must contain at least one step", ErrInvalidDefinition, br.Name, step.Id)
				}
				if err := validateSteps(br.Steps, seenIDs); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("%w: step %q has unsupported type %d (%s)", ErrInvalidDefinition, step.Id, step.Type, model.StepTypeCodes.String(step.Type))
		}
	}
	return nil
}

func validateStepTasks(steps []model.StepDefinition, reg *TaskRegistry) error {
	for _, step := range steps {
		switch step.Type {
		case model.StepTypeCodes.TASK:
			if !reg.Has(step.Task) {
				return fmt.Errorf("%w: step %q references unknown task %q", ErrTaskNotFound, step.Id, step.Task)
			}
		case model.StepTypeCodes.PARALLEL:
			for _, br := range step.Branches {
				if err := validateStepTasks(br.Steps, reg); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

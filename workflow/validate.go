package workflow

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// ValidateDefinition checks the structural integrity of a WorkflowDefinition:
//   - Exactly one INITIAL step and at least one FINAL step
//   - StartStepId must point to the INITIAL step
//   - Every step except INITIAL must have at least one incoming transition (INITIAL must have 0)
//   - Every step except FINAL must have at least one outgoing transition (FINAL must have 0)
//   - Unambiguous routing on non-FORK steps and acyclic DAG structure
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

	seenConfigKeys := make(map[string]struct{}, len(d.Config))
	for i, param := range d.Config {
		key := strings.TrimSpace(param.Key)
		if key == "" {
			return fmt.Errorf("%w: global config parameter at index %d has empty key", ErrInvalidDefinition, i)
		}
		if _, dup := seenConfigKeys[key]; dup {
			return fmt.Errorf("%w: duplicate global config parameter key %q", ErrInvalidDefinition, key)
		}
		seenConfigKeys[key] = struct{}{}
	}

	var (
		initialStepID string
		initialCount  int
		finalCount    int
	)

	stepsByID := make(map[string]model.StepDefinition, len(d.Steps))
	for i, step := range d.Steps {
		if strings.TrimSpace(step.Id) == "" {
			return fmt.Errorf("%w: step at index %d has empty id", ErrInvalidDefinition, i)
		}
		if _, dup := stepsByID[step.Id]; dup {
			return fmt.Errorf("%w: duplicate step id %q", ErrInvalidDefinition, step.Id)
		}
		switch step.Type {
		case model.StepTypeCodes.TASK:
			if strings.TrimSpace(step.Task) == "" {
				return fmt.Errorf("%w: task step %q must specify a task name", ErrInvalidDefinition, step.Id)
			}
		case model.StepTypeCodes.INITIAL:
			initialCount++
			initialStepID = step.Id
			if strings.TrimSpace(step.Task) != "" {
				return fmt.Errorf("%w: initial step %q must not specify a task name", ErrInvalidDefinition, step.Id)
			}
			if step.Trigger != model.TriggerTypeCodes.UNDEFINED && !model.TriggerTypeCodes.IsValid(step.Trigger) {
				return fmt.Errorf("%w: initial step %q has unsupported trigger type %d", ErrInvalidDefinition, step.Id, step.Trigger)
			}
			if step.Trigger == model.TriggerTypeCodes.TIME && step.Config != nil {
				if err := validateTimeTriggerStep(step); err != nil {
					return err
				}
			}
		case model.StepTypeCodes.FINAL:
			finalCount++
			if strings.TrimSpace(step.Task) != "" {
				return fmt.Errorf("%w: final step %q must not specify a task name", ErrInvalidDefinition, step.Id)
			}
		case model.StepTypeCodes.FORK:
			if strings.TrimSpace(step.Task) != "" {
				return fmt.Errorf("%w: control step %q (%s) must not specify a task name",
					ErrInvalidDefinition, step.Id, model.StepTypeCodes.String(step.Type))
			}
		case model.StepTypeCodes.JOIN:
			if strings.TrimSpace(step.Task) != "" {
				return fmt.Errorf("%w: control step %q (%s) must not specify a task name",
					ErrInvalidDefinition, step.Id, model.StepTypeCodes.String(step.Type))
			}
			if strings.TrimSpace(step.JoinMode) != "" && !model.JoinModes.IsValid(step.JoinMode) {
				return fmt.Errorf("%w: join step %q has unsupported joinMode %q",
					ErrInvalidDefinition, step.Id, step.JoinMode)
			}
		default:
			return fmt.Errorf("%w: step %q has unsupported type %d (%s)",
				ErrInvalidDefinition, step.Id, step.Type, model.StepTypeCodes.String(step.Type))
		}
		stepsByID[step.Id] = step
	}

	if initialCount == 0 {
		return fmt.Errorf("%w: workflow must have exactly one initial step (found 0)", ErrInvalidDefinition)
	}
	if initialCount > 1 {
		return fmt.Errorf("%w: workflow must have exactly one initial step (found %d)", ErrInvalidDefinition, initialCount)
	}
	if finalCount == 0 {
		return fmt.Errorf("%w: workflow must have at least one final step (found 0)", ErrInvalidDefinition)
	}

	if strings.TrimSpace(d.StartStepId) == "" {
		return fmt.Errorf("%w: startStepId is required and must match the initial step %q", ErrInvalidDefinition, initialStepID)
	}
	if d.StartStepId != initialStepID {
		return fmt.Errorf("%w: startStepId %q must match the initial step %q", ErrInvalidDefinition, d.StartStepId, initialStepID)
	}

	outgoing := make(map[string][]model.Transition, len(d.Steps))
	incoming := make(map[string][]model.Transition, len(d.Steps))

	for i, tr := range d.Transitions {
		if strings.TrimSpace(tr.From) == "" || strings.TrimSpace(tr.To) == "" {
			return fmt.Errorf("%w: transition at index %d must specify both from and to", ErrInvalidDefinition, i)
		}
		if _, ok := stepsByID[tr.From]; !ok {
			return fmt.Errorf("%w: transition from unknown step %q", ErrInvalidDefinition, tr.From)
		}
		if _, ok := stepsByID[tr.To]; !ok {
			return fmt.Errorf("%w: transition to unknown step %q", ErrInvalidDefinition, tr.To)
		}
		if tr.From == tr.To {
			return fmt.Errorf("%w: self-loop transition on step %q is not allowed", ErrInvalidDefinition, tr.From)
		}
		outgoing[tr.From] = append(outgoing[tr.From], tr)
		incoming[tr.To] = append(incoming[tr.To], tr)
	}

	for id, step := range stepsByID {
		outs := outgoing[id]
		ins := incoming[id]

		switch step.Type {
		case model.StepTypeCodes.INITIAL:
			if len(ins) > 0 {
				return fmt.Errorf("%w: initial step %q cannot have incoming transitions", ErrInvalidDefinition, id)
			}
			if len(outs) == 0 {
				return fmt.Errorf("%w: initial step %q must have at least one outgoing transition", ErrInvalidDefinition, id)
			}
			if err := validateNonForkOutgoing(id, outs); err != nil {
				return err
			}
		case model.StepTypeCodes.FINAL:
			if len(ins) == 0 {
				return fmt.Errorf("%w: final step %q must have at least one incoming transition", ErrInvalidDefinition, id)
			}
			if len(outs) > 0 {
				return fmt.Errorf("%w: final step %q cannot have outgoing transitions", ErrInvalidDefinition, id)
			}
		case model.StepTypeCodes.FORK:
			if len(ins) == 0 {
				return fmt.Errorf("%w: step %q must have at least one incoming transition", ErrInvalidDefinition, id)
			}
			if len(outs) == 0 {
				return fmt.Errorf("%w: fork step %q must have at least one outgoing transition", ErrInvalidDefinition, id)
			}
		case model.StepTypeCodes.JOIN, model.StepTypeCodes.TASK:
			if len(ins) == 0 {
				return fmt.Errorf("%w: step %q must have at least one incoming transition", ErrInvalidDefinition, id)
			}
			if len(outs) == 0 {
				return fmt.Errorf("%w: step %q must have at least one outgoing transition", ErrInvalidDefinition, id)
			}
			if err := validateNonForkOutgoing(id, outs); err != nil {
				return err
			}
		}
	}

	// Ensure the workflow transition graph is acyclic (DAG).
	if err := detectCycles(stepsByID, outgoing); err != nil {
		return err
	}

	return nil
}

func validateNonForkOutgoing(stepID string, outs []model.Transition) error {
	var (
		unconditional int
		defaults      int
		conditional   int
	)
	for _, tr := range outs {
		hasCond := strings.TrimSpace(tr.Condition) != ""
		if tr.IsDefault {
			defaults++
		} else if hasCond {
			conditional++
		} else {
			unconditional++
		}
	}
	if unconditional > 1 {
		return fmt.Errorf("%w: step %q has %d unconditional outgoing transitions (use a FORK step for parallel execution or add conditions)",
			ErrInvalidDefinition, stepID, unconditional)
	}
	if defaults > 1 {
		return fmt.Errorf("%w: step %q has multiple default transitions", ErrInvalidDefinition, stepID)
	}
	if unconditional > 0 && conditional > 0 {
		return fmt.Errorf("%w: step %q mixes unconditional and conditional transitions (mark the fallback with isDefault: true)",
			ErrInvalidDefinition, stepID)
	}
	return nil
}

func detectCycles(steps map[string]model.StepDefinition, outgoing map[string][]model.Transition) error {
	const (
		white = 0 // unvisited
		gray  = 1 // visiting
		black = 2 // visited
	)
	color := make(map[string]int, len(steps))

	var dfs func(id string) error
	dfs = func(id string) error {
		color[id] = gray
		for _, tr := range outgoing[id] {
			switch color[tr.To] {
			case gray:
				return fmt.Errorf("%w: cycle detected involving step %q -> %q", ErrInvalidDefinition, id, tr.To)
			case white:
				if err := dfs(tr.To); err != nil {
					return err
				}
			}
		}
		color[id] = black
		return nil
	}

	for id := range steps {
		if color[id] == white {
			if err := dfs(id); err != nil {
				return err
			}
		}
	}
	return nil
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
	for _, step := range d.Steps {
		if step.Type == model.StepTypeCodes.TASK && !reg.Has(step.Task) {
			return fmt.Errorf("%w: step %q references unknown task %q", ErrTaskNotFound, step.Id, step.Task)
		}
	}
	return nil
}

// ValidateTemplate checks the metadata and structural integrity of a WorkflowTemplate.
func ValidateTemplate(t *model.WorkflowTemplate) error {
	if t == nil {
		return fmt.Errorf("%w: template is nil", ErrInvalidTemplate)
	}
	if strings.TrimSpace(t.Id) == "" {
		return fmt.Errorf("%w: template id is required", ErrInvalidTemplate)
	}
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("%w: template name is required", ErrInvalidTemplate)
	}
	if _, ok := model.TemplateCategories.Normalize(t.Category); !ok {
		return fmt.Errorf("%w: unsupported category %q (expected Event, Alert, Insight, or Action)", ErrInvalidTemplate, t.Category)
	}
	if err := ValidateDefinition(t.ToDefinition()); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidTemplate, err)
	}
	return nil
}

// ValidateTemplateTasks validates the template metadata, workflow structure, and verifies that
// every referenced task name is registered in the provided TaskRegistry.
func ValidateTemplateTasks(t *model.WorkflowTemplate, reg *TaskRegistry) error {
	if err := ValidateTemplate(t); err != nil {
		return err
	}
	return ValidateDefinitionTasks(t.ToDefinition(), reg)
}

func validateTimeTriggerStep(step model.StepDefinition) error {
	if tz := configStringValue(step.Config, "timezone"); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return fmt.Errorf("%w: initial time step %q has invalid timezone %q: %v", ErrInvalidDefinition, step.Id, tz, err)
		}
	}
	mode := strings.ToLower(configStringValue(step.Config, "scheduleMode"))
	switch mode {
	case "", "cron":
		if cronExpr := configStringValue(step.Config, "cron"); cronExpr != "" {
			if _, err := ParseCronSchedule(cronExpr); err != nil {
				return fmt.Errorf("%w: initial time step %q has invalid cron expression %q: %v", ErrInvalidDefinition, step.Id, cronExpr, err)
			}
		}
	case "interval":
		if _, has := step.Config["intervalSec"]; has {
			if intervalSec := configIntValue(step.Config, "intervalSec", 0); intervalSec < 1 {
				return fmt.Errorf("%w: initial time step %q intervalSec must be >= 1", ErrInvalidDefinition, step.Id)
			}
		}
	default:
		return fmt.Errorf("%w: initial time step %q has unsupported scheduleMode %q (expected cron or interval)", ErrInvalidDefinition, step.Id, mode)
	}
	return nil
}

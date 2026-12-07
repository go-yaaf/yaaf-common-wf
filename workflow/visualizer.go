package workflow

import (
	"fmt"

	. "github.com/go-yaaf/yaaf-common-wf/model"
)

type Visualizer struct{}

func NewVisualizer() *Visualizer {
	return &Visualizer{}
}

func (v *Visualizer) RenderGraph(def *WorkflowDefinition) string {
	output := fmt.Sprintf("Workflow: %s (v%d)\n", def.Name, def.Version)
	output += "======================================\n\n"

	visited := make(map[string]bool)
	output += v.renderStep(def.Steps, def.Start, 0, visited)

	return output
}

func (v *Visualizer) renderStep(
	steps map[string]*StepDefinition,
	stepName string,
	indent int,
	visited map[string]bool,
) string {
	if visited[stepName] {
		return fmt.Sprintf("%s↻ %s (already visited)\n", v.indent(indent), stepName)
	}

	step, ok := steps[stepName]
	if !ok {
		return fmt.Sprintf("%s⚠ %s (not found)\n", v.indent(indent), stepName)
	}

	visited[stepName] = true

	// Use different symbols for different step types
	var stepSymbol string
	switch step.Type {
	case StepTypeCodes.HUMAN:
		stepSymbol = "👤" // Human step requires user confirmation
	case StepTypeCodes.TASK:
		stepSymbol = "⚙" // Task step
	case StepTypeCodes.FORK:
		stepSymbol = "🔀" // Fork step
	case StepTypeCodes.JOIN:
		stepSymbol = "🔗" // Join step
	case StepTypeCodes.CONDITION:
		stepSymbol = "❓" // Condition step
	case StepTypeCodes.SAVE_POINT:
		stepSymbol = "💾" // Save point step
	case StepTypeCodes.PARALLEL:
		stepSymbol = "∥" // Parallel step
	default:
		stepSymbol = "→" // Default arrow
	}

	output := fmt.Sprintf("%s%s %s [%s]\n", v.indent(indent), stepSymbol, stepName, step.Type)

	if step.Handler != "" {
		output += fmt.Sprintf("%s  handler: %s\n", v.indent(indent), step.Handler)
	}

	// Add special note for human steps
	if step.Type == StepTypeCodes.HUMAN {
		output += fmt.Sprintf("%s  👥 requires human confirmation\n", v.indent(indent))
	}

	if step.OnFailure != "" {
		output += fmt.Sprintf("%s  ⚡ on failure: %s\n", v.indent(indent), step.OnFailure)
	}

	if step.MaxRetries > 0 {
		output += fmt.Sprintf("%s  🔄 max retries: %d\n", v.indent(indent), step.MaxRetries)
	}

	if len(step.Parallel) > 0 {
		output += fmt.Sprintf("%s  ∥ parallel:\n", v.indent(indent))
		for _, p := range step.Parallel {
			output += v.renderStep(steps, p, indent+2, visited)
		}
	}

	for _, next := range step.Next {
		output += v.renderStep(steps, next, indent+1, visited)
	}

	// Render Else branch for condition steps
	if step.Else != "" {
		output += fmt.Sprintf("%s  ↳ else: %s\n", v.indent(indent), step.Else)
		output += v.renderStep(steps, step.Else, indent+2, visited)
	}

	return output
}

func (v *Visualizer) RenderInstanceStatus(instance *WorkflowInstance, steps []WorkflowStepInstance) string {
	output := fmt.Sprintf("Workflow Instance: %d\n", instance.ID)
	output += fmt.Sprintf("Status: %s\n", instance.Status)
	output += fmt.Sprintf("Workflow: %s\n", instance.Id)
	output += "======================================\n\n"

	// Group steps by status
	statusGroups := make(map[StepStatusCode][]WorkflowStepInstance)
	for _, step := range steps {
		statusGroups[step.Status] = append(statusGroups[step.Status], step)
	}

	// Render steps by status
	statusOrder := []StepStatusCode{
		StepStatusCodes.COMPLETED,
		StepStatusCodes.CONFIRMED,
		StepStatusCodes.RUNNING,
		StepStatusCodes.WAITING,
		StepStatusCodes.PENDING,
		StepStatusCodes.FAILED,
		StepStatusCodes.REJECTED,
		StepStatusCodes.SKIPPED,
		StepStatusCodes.ROLLED_BACK,
		StepStatusCodes.COMPENSATION,
	}

	for _, status := range statusOrder {
		if steps, exists := statusGroups[status]; exists {
			statusSymbol := v.getStatusSymbol(status)
			output += fmt.Sprintf("%s %s (%d steps):\n", statusSymbol, status, len(steps))

			for _, step := range steps {
				stepSymbol := v.getStepSymbol(step.StepType)
				output += fmt.Sprintf("  %s %s", stepSymbol, step.StepName)

				// Add special indicators for human steps
				if step.StepType == StepTypeCodes.HUMAN {
					switch step.Status {
					case StepStatusCodes.WAITING:
						output += " ⏳ waiting for human decision"
					case StepStatusCodes.CONFIRMED:
						output += " ✅ confirmed by human"
					case StepStatusCodes.REJECTED:
						output += " ❌ rejected by human"
					}
				}

				output += "\n"
			}
			output += "\n"
		}
	}

	return output
}

func (v *Visualizer) getStatusSymbol(status StepStatusCode) string {
	switch status {
	case StepStatusCodes.COMPLETED:
		return "✅"
	case StepStatusCodes.CONFIRMED:
		return "✅"
	case StepStatusCodes.RUNNING:
		return "🔄"
	case StepStatusCodes.WAITING:
		return "⏳"
	case StepStatusCodes.PENDING:
		return "⏸"
	case StepStatusCodes.FAILED:
		return "❌"
	case StepStatusCodes.REJECTED:
		return "❌"
	case StepStatusCodes.SKIPPED:
		return "⏭"
	case StepStatusCodes.ROLLED_BACK:
		return "↩"
	case StepStatusCodes.COMPENSATION:
		return "🔄"
	default:
		return "❓"
	}
}

func (v *Visualizer) getStepSymbol(stepType StepTypeCode) string {
	switch stepType {
	case StepTypeCodes.HUMAN:
		return "👤"
	case StepTypeCodes.TASK:
		return "⚙"
	case StepTypeCodes.FORK:
		return "🔀"
	case StepTypeCodes.JOIN:
		return "🔗"
	case StepTypeCodes.CONDITION:
		return "❓"
	case StepTypeCodes.SAVE_POINT:
		return "💾"
	case StepTypeCodes.PARALLEL:
		return "∥"
	default:
		return "→"
	}
}

func (v *Visualizer) indent(level int) string {
	result := ""
	for i := 0; i < level; i++ {
		result += "  "
	}
	return result
}

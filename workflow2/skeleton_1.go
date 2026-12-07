package workflow2

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// StepFunc represents the execution logic for an individual step.
type StepFunc func(ctx context.Context, state *WorkflowState) error

// ConditionFunc evaluates if a branch should be executed.
type ConditionFunc func(state *WorkflowState) bool

// StepDef defines the structural blueprint of a workflow step.
type StepDef struct {
	ID        string
	Func      StepFunc
	Condition ConditionFunc // Optional: determines if step runs
	Delay     time.Duration // Optional: delays execution
	Children  []*StepDef    // Outgoing edges
}

// WorkflowDef represents the compiled immutable DAG blueprint.
type WorkflowDef struct {
	ID    string
	Roots []*StepDef
}

// WorkflowState holds thread-safe runtime data passing through the workflow.
type WorkflowState struct {
	mu   sync.RWMutex
	Data map[string]interface{}
}

func NewWorkflowState() *WorkflowState {
	return &WorkflowState{Data: make(map[string]interface{})}
}

func (s *WorkflowState) Set(key string, val interface{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Data[key] = val
}

func (s *WorkflowState) Get(key string) (interface{}, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	val, ok := s.Data[key]
	return val, ok
}

// Engine orchestrates the execution of individual instances.
type Engine struct{}

type executionInstance struct {
	def        *WorkflowDef
	state      *WorkflowState
	inDegrees  map[string]*int32 // Atomic counters for parent steps remaining
	skippedMap sync.Map          // Tracks if a step was bypassed due to condition
	errChan    chan error
	wg         sync.WaitGroup
}

func NewEngine() *Engine {
	return &Engine{}
}

func (e *Engine) Execute(ctx context.Context, def *WorkflowDef, state *WorkflowState) error {
	instance := &executionInstance{
		def:       def,
		state:     state,
		inDegrees: make(map[string]*int32),
		errChan:   make(chan error, 100), // Buffer to capture parallel execution errors
	}

	// Step 1: Calculate structural dependency counts (In-Degrees)
	instance.calculateInDegrees()

	// Step 2: Kick off execution from all root nodes
	for _, root := range def.Roots {
		instance.wg.Add(1)
		go instance.executeStep(ctx, root)
	}

	// Step 3: Wait for all processing branches to exhaust
	instance.wg.Wait()
	close(instance.errChan)

	// Step 4: Aggregate errors if any occurred
	for err := range instance.errChan {
		if err != nil {
			return fmt.Errorf("workflow failed during execution: %w", err)
		}
	}

	return nil
}

func (inst *executionInstance) calculateInDegrees() {
	visited := make(map[string]bool)
	var traverse func(*StepDef)

	traverse = func(step *StepDef) {
		if visited[step.ID] {
			return
		}
		visited[step.ID] = true
		for _, child := range step.Children {
			if inst.inDegrees[child.ID] == nil {
				var val int32
				inst.inDegrees[child.ID] = &val
			}
			atomic.AddInt32(inst.inDegrees[child.ID], 1)
			traverse(child)
		}
	}

	for _, root := range inst.def.Roots {
		traverse(root)
	}
}

func (inst *executionInstance) executeStep(ctx context.Context, step *StepDef) {
	defer inst.wg.Done()

	// 1. Check if context cancelled early
	if err := ctx.Err(); err != nil {
		inst.errChan <- err
		return
	}

	// 2. Check if parent dependencies requested a skip on this branch
	_, skippedByParent := inst.skippedMap.Load(step.ID)
	shouldSkip := skippedByParent

	// 3. Evaluate conditional skip
	if !shouldSkip && step.Condition != nil {
		if !step.Condition(inst.state) {
			shouldSkip = true
		}
	}

	// 4. Run Execution if applicable
	if !shouldSkip {
		// Handle Delay
		if step.Delay > 0 {
			select {
			case <-time.After(step.Delay):
			case <-ctx.Done():
				inst.errChan <- ctx.Err()
				return
			}
		}

		// Run the concrete action
		if step.Func != nil {
			if err := step.Func(ctx, inst.state); err != nil {
				inst.errChan <- fmt.Errorf("step %s failed: %w", step.ID, err)
				return // Abort branch on failure
			}
		}
	} else {
		// Propagate skip flag down to all immediate child nodes
		for _, child := range step.Children {
			inst.skippedMap.Store(child.ID, true)
		}
	}

	// 5. Reactive Triggering (Join Logic)
	for _, child := range step.Children {
		// Atomically decrement remaining parent dependency count
		if atomic.AddInt32(inst.inDegrees[child.ID], -1) == 0 {
			// All paths met (Join condition satisfied). Dispatch child node!
			inst.wg.Add(1)
			go inst.executeStep(ctx, child)
		}
	}
}

// --- Example Usage ---
func main() {
	// Designing a workflow pattern:
	//             ┌──> StepB (Delay 200ms) ──┐
	// RootStep ───┤                          ├──> JoinStep (Condition checked)
	//             └──> StepC (Parallel)   ───┘

	stepJoin := &StepDef{
		ID: "JoinStep",
		Condition: func(state *WorkflowState) bool {
			val, _ := state.Get("allow_join")
			return val == true
		},
		Func: func(ctx context.Context, state *WorkflowState) error {
			fmt.Println("🚀 JoinStep executed safely after Fork/Join!")
			return nil
		},
	}

	stepB := &StepDef{
		ID:    "StepB",
		Delay: 200 * time.Millisecond,
		Func: func(ctx context.Context, state *WorkflowState) error {
			fmt.Println("⏱️ StepB finished after delay")
			return nil
		},
		Children: []*StepDef{stepJoin},
	}

	stepC := &StepDef{
		ID: "StepC",
		Func: func(ctx context.Context, state *WorkflowState) error {
			fmt.Println("⚡ StepC finished fast execution")
			state.Set("allow_join", true) // satisfy the condition for stepJoin
			return nil
		},
		Children: []*StepDef{stepJoin},
	}

	rootStep := &StepDef{
		ID: "RootStep",
		Func: func(ctx context.Context, state *WorkflowState) error {
			fmt.Println("🌱 RootStep started workflow")
			return nil
		},
		Children: []*StepDef{stepB, stepC}, // Forking into B and C
	}

	wd := &WorkflowDef{
		ID:    "SampleParallelFlow",
		Roots: []*StepDef{rootStep},
	}

	engine := NewEngine()
	state := NewWorkflowState()

	fmt.Println("--- Starting Workflow Execution ---")
	err := engine.Execute(context.Background(), wd, state)
	if err != nil {
		fmt.Printf("Execution Error: %v\n", err)
	}
	fmt.Println("--- Workflow Execution Finalized ---")
}

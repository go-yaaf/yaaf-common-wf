package workflow22

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// State types for workflows and steps
type ExecStatus string

const (
	StatusPending   ExecStatus = "PENDING"
	StatusRunning   ExecStatus = "RUNNING"
	StatusCompleted ExecStatus = "COMPLETED"
	StatusFailed    ExecStatus = "FAILED"
	StatusSkipped   ExecStatus = "SKIPPED"
)

// StepFunc and ConditionFunc matching core engine structure
type StepFunc func(ctx context.Context, state *WorkflowState) error
type ConditionFunc func(state *WorkflowState) bool

// RetryConfig configures local exponential backoff behavior
type RetryConfig struct {
	MaxAttempts int
	InitialWait time.Duration
	MaxWait     time.Duration
}

// StepDef defines the static layout blueprint of a workflow step
type StepDef struct {
	ID          string
	Func        StepFunc
	Condition   ConditionFunc
	Delay       time.Duration
	RetryPolicy *RetryConfig // Optional: enables robust retries
	Children    []*StepDef
}

// WorkflowDef holds structural rules for execution
type WorkflowDef struct {
	ID    string
	Roots []*StepDef
}

// WorkflowState holds thread-safe custom values passed through steps
type WorkflowState struct {
	mu   sync.RWMutex
	Data map[string]interface{}
}

func NewWorkflowState() *WorkflowState {
	return &WorkflowState{Data: make(map[string]interface{})}
}

// --- 💾 DURABLE STORAGE INTERFACE 💾 ---

type StepStateRecord struct {
	WorkflowInstanceID string
	StepID             string
	Status             ExecStatus
	Attempts           int
	Error              string
	UpdatedAt          time.Time
}

// Storage abstracts database interactions to ensure ACID durability
type Storage interface {
	SaveStepState(ctx context.Context, record StepStateRecord) error
	GetStepStates(ctx context.Context, workflowInstanceID string) (map[string]StepStateRecord, error)
}

// InMemorySQLStorage simulates a strict relational DB tracking rows
type InMemorySQLStorage struct {
	mu     sync.RWMutex
	tables map[string]map[string]StepStateRecord // workflowInstanceID -> stepID -> record
}

func NewInMemorySQLStorage() *InMemorySQLStorage {
	return &InMemorySQLStorage{tables: make(map[string]map[string]StepStateRecord)}
}

func (s *InMemorySQLStorage) SaveStepState(ctx context.Context, record StepStateRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tables[record.WorkflowInstanceID] == nil {
		s.tables[record.WorkflowInstanceID] = make(map[string]StepStateRecord)
	}
	record.UpdatedAt = time.Now()
	s.tables[record.WorkflowInstanceID][record.StepID] = record

	// Simulate writing out to database logs
	fmt.Printf("[DB PROCESSED] Row written: Step %s -> %s\n", record.StepID, record.Status)
	return nil
}

func (s *InMemorySQLStorage) GetStepStates(ctx context.Context, workflowInstanceID string) (map[string]StepStateRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records, exists := s.tables[workflowInstanceID]
	if !exists {
		return make(map[string]StepStateRecord), nil
	}
	// Return a deep copy
	cp := make(map[string]StepStateRecord)
	for k, v := range records {
		cp[k] = v
	}
	return cp, nil
}

// --- ⚙️ WORKFLOW ENGINE ⚙️ ---

type Engine struct {
	db Storage
}

func NewEngine(storage Storage) *Engine {
	return &Engine{db: storage}
}

type executionInstance struct {
	engine     *Engine
	instanceID string
	def        *WorkflowDef
	state      *WorkflowState
	inDegrees  map[string]*int32
	history    map[string]StepStateRecord
	errChan    chan error
	wg         sync.WaitGroup
}

func (e *Engine) Execute(ctx context.Context, instanceID string, def *WorkflowDef, state *WorkflowState) error {
	// 1. Fetch durability records to see if this is a system crash recovery run
	history, err := e.db.GetStepStates(ctx, instanceID)
	if err != nil {
		return fmt.Errorf("failed to reload historical state checkpoints: %w", err)
	}

	inst := &executionInstance{
		engine:     e,
		instanceID: instanceID,
		def:        def,
		state:      state,
		inDegrees:  make(map[string]*int32),
		history:    history,
		errChan:    make(chan error, 100),
	}

	// 2. Map dependencies out across graph structure
	inst.calculateInDegrees()

	// 3. Process structural updates for nodes that were already resolved in a prior crash runtime
	inst.reconcileHistoricalState()

	// 4. Kickoff processing starting with roots
	for _, root := range def.Roots {
		inst.wg.Add(1)
		go inst.executeStep(ctx, root)
	}

	inst.wg.Wait()
	close(inst.errChan)

	for err := range inst.errChan {
		if err != nil {
			return fmt.Errorf("durable workflow run halted: %w", err)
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

func (inst *executionInstance) reconcileHistoricalState() {
	for stepID, record := range inst.history {
		if record.Status == StatusCompleted || record.Status == StatusSkipped {
			// Decrement dependencies for children since this node is done
			var targetStep *StepDef
			inst.findStep(inst.def.Roots, stepID, &targetStep, make(map[string]bool))
			if targetStep != nil {
				for _, child := range targetStep.Children {
					if inst.inDegrees[child.ID] != nil {
						atomic.AddInt32(inst.inDegrees[child.ID], -1)
					}
				}
			}
		}
	}
}

func (inst *executionInstance) findStep(nodes []*StepDef, id string, result **StepDef, visited map[string]bool) {
	for _, n := range nodes {
		if visited[n.ID] {
			continue
		}
		visited[n.ID] = true
		if n.ID == id {
			*result = n
			return
		}
		inst.findStep(n.Children, id, result, visited)
	}
}

func (inst *executionInstance) executeStep(ctx context.Context, step *StepDef) {
	defer inst.wg.Done()

	// Handle early pipeline evaluation shortcuts if historical run completed it
	if record, resolved := inst.history[step.ID]; resolved {
		if record.Status == StatusCompleted || record.Status == StatusSkipped {
			// Cascade execution to downstream nodes that didn't run before the crash
			inst.triggerChildren(ctx, step)
			return
		}
	}

	// Read parental records to calculate cascade skips
	shouldSkip := false
	records, _ := inst.engine.db.GetStepStates(ctx, inst.instanceID)

	// If any parent evaluation forced a skip status down here, mark skipped
	if current, exists := records[step.ID]; exists && current.Status == StatusSkipped {
		shouldSkip = true
	}

	if !shouldSkip && step.Condition != nil {
		if !step.Condition(inst.state) {
			shouldSkip = true
		}
	}

	if shouldSkip {
		_ = inst.engine.db.SaveStepState(ctx, StepStateRecord{
			WorkflowInstanceID: inst.instanceID,
			StepID:             step.ID,
			Status:             StatusSkipped,
		})
		// Propagate structural skip out to immediate dependencies
		for _, child := range step.Children {
			_ = inst.engine.db.SaveStepState(ctx, StepStateRecord{
				WorkflowInstanceID: inst.instanceID,
				StepID:             child.ID,
				Status:             StatusSkipped,
			})
		}
		inst.triggerChildren(ctx, step)
		return
	}

	// -------------------------------------------------------------
	// Execution & Resilient Local Retry Mechanics
	// -------------------------------------------------------------
	_ = inst.engine.db.SaveStepState(ctx, StepStateRecord{WorkflowInstanceID: inst.instanceID, StepID: step.ID, Status: StatusRunning})

	if step.Delay > 0 {
		select {
		case <-time.After(step.Delay):
		case <-ctx.Done():
			inst.errChan <- ctx.Err()
			return
		}
	}

	attempts := 0
	maxAttempts := 1
	if step.RetryPolicy != nil {
		maxAttempts = step.RetryPolicy.MaxAttempts
	}

	var stepErr error
	for attempts < maxAttempts {
		attempts++
		if step.Func != nil {
			stepErr = step.Func(ctx, inst.state)
		}

		if stepErr == nil {
			break // Success! Exit retry loop.
		}

		fmt.Printf("⚠️ Step %s failed (Attempt %d/%d): %v\n", step.ID, attempts, maxAttempts, stepErr)

		// If execution limits aren't exhausted, wait with an exponential backoff
		if attempts < maxAttempts {
			backoffWait := inst.calculateBackoff(attempts, step.RetryPolicy)
			select {
			case <-time.After(backoffWait):
			case <-ctx.Done():
				inst.errChan <- ctx.Err()
				return
			}
		}
	}

	if stepErr != nil {
		// Log the terminal failure to database
		_ = inst.engine.db.SaveStepState(ctx, StepStateRecord{
			WorkflowInstanceID: inst.instanceID,
			StepID:             step.ID,
			Status:             StatusFailed,
			Attempts:           attempts,
			Error:              stepErr.Error(),
		})
		inst.errChan <- fmt.Errorf("step %s failed terminally: %w", step.ID, stepErr)
		return
	}

	// Mark transaction completion cleanly inside DB
	_ = inst.engine.db.SaveStepState(ctx, StepStateRecord{
		WorkflowInstanceID: inst.instanceID,
		StepID:             step.ID,
		Status:             StatusCompleted,
		Attempts:           attempts,
	})

	inst.triggerChildren(ctx, step)
}

func (inst *executionInstance) calculateBackoff(attempt int, policy *RetryConfig) time.Duration {
	if policy == nil {
		return 0
	}
	base := policy.InitialWait
	if base <= 0 {
		base = 100 * time.Millisecond
	}

	// Exponential calculation: base * 2^(attempt-1)
	backoff := float64(base) * math.Pow(2, float64(attempt-1))
	duration := time.Duration(backoff)

	if policy.MaxWait > 0 && duration > policy.MaxWait {
		return policy.MaxWait
	}
	return duration
}

func (inst *executionInstance) triggerChildren(ctx context.Context, step *StepDef) {
	for _, child := range step.Children {
		if inst.inDegrees[child.ID] != nil {
			if atomic.AddInt32(inst.inDegrees[child.ID], -1) == 0 {
				inst.wg.Add(1)
				go inst.executeStep(ctx, child)
			}
		}
	}
}

// --- 🧪 RUNNABLE SIMULATION 🧪 ---

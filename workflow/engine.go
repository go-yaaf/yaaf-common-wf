package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/logger"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// EngineOption configures an Engine instance.
type EngineOption func(*Engine)

// WithInstanceStore sets the InstanceStore used to persist and query workflow runs.
func WithInstanceStore(store InstanceStore) EngineOption {
	return func(e *Engine) {
		if store != nil {
			e.instances = store
		}
	}
}

// WithDefinitionStore sets the DefinitionStore used to look up definitions by ID.
func WithDefinitionStore(store DefinitionStore) EngineOption {
	return func(e *Engine) {
		if store != nil {
			e.definitions = store
		}
	}
}

// Engine executes workflow definitions, manages parallel branches, and tracks/logs instances.
type Engine struct {
	registry    *TaskRegistry
	instances   InstanceStore
	definitions DefinitionStore

	activeMu sync.Mutex
	active   map[string]context.CancelFunc
}

// NewEngine creates a new workflow Engine with the given TaskRegistry and Store.
// The store (e.g. created via yaafdb.NewStore(db) from the host's database.IDatabase)
// is injected by the caller and is required.
func NewEngine(registry *TaskRegistry, store Store, opts ...EngineOption) (*Engine, error) {
	if store == nil {
		return nil, fmt.Errorf("workflow: store cannot be nil")
	}
	if registry == nil {
		registry = NewTaskRegistry()
	}
	e := &Engine{
		registry:    registry,
		instances:   store,
		definitions: store,
		active:      make(map[string]context.CancelFunc),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e, nil
}

// SaveDefinition persists a workflow definition in the configured DefinitionStore.
func (e *Engine) SaveDefinition(ctx context.Context, def *model.WorkflowDefinition) error {
	if e.definitions == nil {
		return ErrNoDefinitionStore
	}
	return e.definitions.SaveDefinition(ctx, def)
}

// Run executes a workflow definition synchronously and returns the final WorkflowInstance.
func (e *Engine) Run(ctx context.Context, def *model.WorkflowDefinition, input json.RawMessage) (*model.WorkflowInstance, error) {
	if err := ValidateDefinitionTasks(def, e.registry); err != nil {
		return nil, err
	}

	runCtx, cancel := context.WithCancel(ctx)
	inst := e.newInstance(def, input)

	e.registerActive(inst.Id, cancel)
	defer func() {
		cancel()
		e.unregisterActive(inst.Id)
	}()

	if err := e.instances.SaveInstance(ctx, inst); err != nil {
		return nil, fmt.Errorf("persist initial workflow instance: %w", err)
	}

	err := e.execute(runCtx, def, inst)
	return inst.Clone(), err
}

// RunByID loads a workflow definition from the DefinitionStore and runs it synchronously.
func (e *Engine) RunByID(ctx context.Context, definitionID string, input json.RawMessage) (*model.WorkflowInstance, error) {
	if e.definitions == nil {
		return nil, ErrNoDefinitionStore
	}
	def, err := e.definitions.GetDefinition(ctx, definitionID)
	if err != nil {
		return nil, err
	}
	return e.Run(ctx, def, input)
}

// Start launches a workflow definition asynchronously and returns its instance ID immediately.
func (e *Engine) Start(ctx context.Context, def *model.WorkflowDefinition, input json.RawMessage) (string, error) {
	if err := ValidateDefinitionTasks(def, e.registry); err != nil {
		return "", err
	}

	runCtx, cancel := context.WithCancel(ctx)
	inst := e.newInstance(def, input)

	if err := e.instances.SaveInstance(ctx, inst); err != nil {
		cancel()
		return "", fmt.Errorf("persist initial workflow instance: %w", err)
	}

	e.registerActive(inst.Id, cancel)
	go func() {
		defer func() {
			cancel()
			e.unregisterActive(inst.Id)
		}()
		_ = e.execute(runCtx, def, inst)
	}()

	return inst.Id, nil
}

// Cancel requests cancellation of an actively running workflow instance.
func (e *Engine) Cancel(instanceID string) error {
	e.activeMu.Lock()
	cancel, ok := e.active[instanceID]
	e.activeMu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %s", ErrInstanceNotRunning, instanceID)
	}
	cancel()
	return nil
}

// GetInstance retrieves a tracked workflow instance from the store.
func (e *Engine) GetInstance(ctx context.Context, instanceID string) (*model.WorkflowInstance, error) {
	return e.instances.GetInstance(ctx, instanceID)
}

// ListInstances queries tracked workflow instances from the store.
func (e *Engine) ListInstances(ctx context.Context, filter model.InstanceFilter) ([]*model.WorkflowInstance, error) {
	return e.instances.ListInstances(ctx, filter)
}

func (e *Engine) newInstance(def *model.WorkflowDefinition, input json.RawMessage) *model.WorkflowInstance {
	now := entity.Now()
	inst := model.NewWorkflowInstance().(*model.WorkflowInstance)
	inst.WorkflowId = def.Id
	inst.WorkflowVersion = def.Version
	inst.Status = model.WorkflowStatusCodes.RUNNING
	inst.Input = cloneRawJSON(input)
	inst.StartedOn = now
	return inst
}

func (e *Engine) registerActive(id string, cancel context.CancelFunc) {
	e.activeMu.Lock()
	e.active[id] = cancel
	e.activeMu.Unlock()
}

func (e *Engine) unregisterActive(id string) {
	e.activeMu.Lock()
	delete(e.active, id)
	e.activeMu.Unlock()
}

type runState struct {
	mu   sync.Mutex
	inst *model.WorkflowInstance
}

func (e *Engine) execute(ctx context.Context, def *model.WorkflowDefinition, inst *model.WorkflowInstance) error {
	state := &runState{inst: inst}

	logger.Info("workflow started: instance=%s workflow=%s version=%s", inst.Id, def.Id, def.Version)

	output, err := e.runSteps(ctx, state, def.Steps, "", cloneRawJSON(inst.Input))

	now := entity.Now()
	state.mu.Lock()
	inst.CompletedOn = now
	inst.UpdatedOn = now
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled {
			inst.Status = model.WorkflowStatusCodes.CANCELED
		} else {
			inst.Status = model.WorkflowStatusCodes.FAILED
		}
		inst.Error = err.Error()
		logger.Error("workflow finished with error: instance=%s workflow=%s status=%s error=%s",
			inst.Id, def.Id, model.WorkflowStatusCodes.String(inst.Status), err.Error())
	} else {
		inst.Status = model.WorkflowStatusCodes.COMPLETED
		inst.Output = cloneRawJSON(output)
		logger.Info("workflow completed: instance=%s workflow=%s", inst.Id, def.Id)
	}
	snapshot := inst.Clone()
	state.mu.Unlock()

	// Use a detached context when persisting final state so canceled runs still record their terminal status.
	saveCtx := context.WithoutCancel(ctx)
	if saveErr := e.instances.SaveInstance(saveCtx, snapshot); saveErr != nil {
		logger.Error("failed to save final workflow instance: instance=%s error=%s", inst.Id, saveErr.Error())
		if err == nil {
			return saveErr
		}
	}

	return err
}

func (e *Engine) runSteps(
	ctx context.Context,
	state *runState,
	steps []model.StepDefinition,
	branch string,
	input json.RawMessage,
) (json.RawMessage, error) {
	current := cloneRawJSON(input)
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		var err error
		switch step.Type {
		case model.StepTypeCodes.TASK:
			current, err = e.runTaskStep(ctx, state, step, branch, current)
		case model.StepTypeCodes.PARALLEL:
			current, err = e.runParallelStep(ctx, state, step, branch, current)
		default:
			err = fmt.Errorf("%w: unsupported step type %d", ErrInvalidDefinition, step.Type)
		}
		if err != nil {
			return nil, err
		}
	}
	return current, nil
}

func (e *Engine) runTaskStep(
	ctx context.Context,
	state *runState,
	step model.StepDefinition,
	branch string,
	input json.RawMessage,
) (json.RawMessage, error) {
	fn, ok := e.registry.Get(step.Task)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrTaskNotFound, step.Task)
	}

	started := entity.Now()
	idx := e.recordStepStart(ctx, state, model.StepInstance{
		StepId:    step.Id,
		StepType:  model.StepTypeCodes.TASK,
		Branch:    branch,
		Task:      step.Task,
		Status:    model.WorkflowStatusCodes.RUNNING,
		Input:     cloneRawJSON(input),
		StartedOn: started,
	})

	logger.Info("step started: instance=%s step=%s task=%s branch=%s", state.inst.Id, step.Id, step.Task, branch)

	output, err := fn(ctx, cloneRawJSON(input))
	finished := entity.Now()

	status := model.WorkflowStatusCodes.COMPLETED
	errMsg := ""
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled {
			status = model.WorkflowStatusCodes.CANCELED
		} else {
			status = model.WorkflowStatusCodes.FAILED
		}
		errMsg = err.Error()
		logger.Error("step failed: instance=%s step=%s task=%s branch=%s error=%s",
			state.inst.Id, step.Id, step.Task, branch, errMsg)
	} else {
		logger.Info("step completed: instance=%s step=%s task=%s branch=%s duration_ms=%d",
			state.inst.Id, step.Id, step.Task, branch, int64(finished-started))
	}

	e.recordStepFinish(ctx, state, idx, status, output, errMsg, finished)
	if err != nil {
		return nil, fmt.Errorf("step %q (%s): %w", step.Id, step.Task, err)
	}
	return output, nil
}

func (e *Engine) runParallelStep(
	ctx context.Context,
	state *runState,
	step model.StepDefinition,
	parentBranch string,
	input json.RawMessage,
) (json.RawMessage, error) {
	started := entity.Now()
	idx := e.recordStepStart(ctx, state, model.StepInstance{
		StepId:    step.Id,
		StepType:  model.StepTypeCodes.PARALLEL,
		Branch:    parentBranch,
		Status:    model.WorkflowStatusCodes.RUNNING,
		Input:     cloneRawJSON(input),
		StartedOn: started,
	})

	logger.Info("parallel fork started: instance=%s step=%s branches=%d fail_fast=%t",
		state.inst.Id, step.Id, len(step.Branches), step.FailFast)

	branchCtx := ctx
	var cancel context.CancelFunc
	if step.FailFast {
		branchCtx, cancel = context.WithCancel(ctx)
		defer cancel()
	}

	var (
		wg      sync.WaitGroup
		resMu   sync.Mutex
		outputs = make(map[string]json.RawMessage, len(step.Branches))
		errs    = make([]error, 0)
	)

	for _, br := range step.Branches {
		br := br
		branchLabel := br.Name
		if parentBranch != "" {
			branchLabel = parentBranch + "/" + br.Name
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := e.runSteps(branchCtx, state, br.Steps, branchLabel, cloneRawJSON(input))
			resMu.Lock()
			defer resMu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("branch %q: %w", br.Name, err))
				if step.FailFast && cancel != nil {
					cancel()
				}
				return
			}
			if len(out) == 0 {
				outputs[br.Name] = json.RawMessage("null")
			} else {
				outputs[br.Name] = cloneRawJSON(out)
			}
		}()
	}

	wg.Wait()
	finished := entity.Now()

	if len(errs) > 0 {
		filtered := errs
		if step.FailFast && ctx.Err() == nil {
			nonCanceled := make([]error, 0, len(errs))
			for _, bErr := range errs {
				if !errors.Is(bErr, context.Canceled) {
					nonCanceled = append(nonCanceled, bErr)
				}
			}
			if len(nonCanceled) > 0 {
				filtered = nonCanceled
			}
		}

		joinedErr := errors.Join(filtered...)
		status := model.WorkflowStatusCodes.FAILED
		if ctx.Err() == context.Canceled {
			status = model.WorkflowStatusCodes.CANCELED
		}
		e.recordStepFinish(ctx, state, idx, status, nil, joinedErr.Error(), finished)
		return nil, fmt.Errorf("parallel step %q: %w", step.Id, joinedErr)
	}

	joinedJSON, err := json.Marshal(outputs)
	if err != nil {
		e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.FAILED, nil, err.Error(), finished)
		return nil, fmt.Errorf("parallel step %q join marshal: %w", step.Id, err)
	}

	logger.Info("parallel join completed: instance=%s step=%s duration_ms=%d",
		state.inst.Id, step.Id, int64(finished-started))

	e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.COMPLETED, joinedJSON, "", finished)
	return joinedJSON, nil
}

func (e *Engine) recordStepStart(ctx context.Context, state *runState, exec model.StepInstance) int {
	state.mu.Lock()
	state.inst.Steps = append(state.inst.Steps, exec)
	state.inst.UpdatedOn = entity.Now()
	idx := len(state.inst.Steps) - 1
	snapshot := state.inst.Clone()
	state.mu.Unlock()

	if err := e.instances.SaveInstance(context.WithoutCancel(ctx), snapshot); err != nil {
		logger.Warn("failed to persist step start: instance=%s step=%s error=%s",
			state.inst.Id, exec.StepId, err.Error())
	}
	return idx
}

func (e *Engine) recordStepFinish(
	ctx context.Context,
	state *runState,
	idx int,
	status model.WorkflowStatusCode,
	output json.RawMessage,
	errMsg string,
	finished entity.Timestamp,
) {
	state.mu.Lock()
	step := &state.inst.Steps[idx]
	step.Status = status
	step.Output = cloneRawJSON(output)
	step.Error = errMsg
	step.CompletedOn = finished
	step.DurationMs = int64(finished - step.StartedOn)
	state.inst.UpdatedOn = finished
	snapshot := state.inst.Clone()
	state.mu.Unlock()

	if err := e.instances.SaveInstance(context.WithoutCancel(ctx), snapshot); err != nil {
		logger.Warn("failed to persist step completion: instance=%s step=%s error=%s",
			state.inst.Id, step.StepId, err.Error())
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

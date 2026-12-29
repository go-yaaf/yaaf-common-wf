package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/logger"
	"github.com/go-yaaf/yaaf-common/messaging"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// EngineOption configures an Engine instance.
type EngineOption func(*Engine)

// WithDatabase sets the required main database.IDatabase used to persist workflow definitions
// and templates. It also serves as the fallback database for workflow instances and tasks when
// WithInstanceDatabase or WithTaskDatabase are not provided (or are nil).
func WithDatabase(db database.IDatabase) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(db) {
			e.mainDB = db
		} else {
			e.mainDB = nil
		}
	}
}

// WithInstanceDatabase sets an optional database.IDatabase dedicated to workflow instances.
// When omitted (or nil), the Engine uses the main database provided via WithDatabase.
func WithInstanceDatabase(db database.IDatabase) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(db) {
			e.instanceDB = db
		} else {
			e.instanceDB = nil
		}
	}
}

// WithTaskDatabase sets an optional database.IDatabase used by Database ("db.query") tasks.
// When omitted (or nil), the Engine uses the main database provided via WithDatabase.
func WithTaskDatabase(db database.IDatabase) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(db) {
			e.taskDB = db
		} else {
			e.taskDB = nil
		}
	}
}

// WithShardKey sets an optional yaaf-common sharding/tenant key for workflow database queries and writes.
func WithShardKey(key string) EngineOption {
	return func(e *Engine) {
		e.shardKey = key
	}
}

// WithTaskMessageBus injects a concrete messaging.IMessageBus for Messaging ("mq.publish") tasks.
// When omitted (or nil), "mq.publish" is hidden from AvailableTasks and rejected during validation.
func WithTaskMessageBus(bus messaging.IMessageBus) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(bus) {
			e.taskBus = bus
		}
	}
}

// WithTaskDataCache injects a concrete database.IDataCache for Cache ("cache.op") tasks.
// When omitted (or nil), "cache.op" is hidden from AvailableTasks and rejected during validation.
func WithTaskDataCache(cache database.IDataCache) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(cache) {
			e.taskCache = cache
		}
	}
}

const (
	builtinTaskMessaging = "mq.publish"
	builtinTaskDatabase  = "db.query"
	builtinTaskCache     = "cache.op"
)

// Engine acts as the workflow controller: it resolves workflow-level transitions,
// orchestrates sequential, parallel (fork/join), and conditional routes, and tracks/logs instances.
type Engine struct {
	registry        *TaskRegistry
	mainDB          database.IDatabase
	instanceDB      database.IDatabase
	taskDB          database.IDatabase
	shardKey        string
	store           *DBStore
	instances       InstanceStore
	definitions     DefinitionStore
	templates       TemplateStore
	bus             messaging.IMessageBus
	cache           database.IDataCache
	taskBus         messaging.IMessageBus
	taskCache       database.IDataCache
	secretResolver  SecretResolver
	triggerShardKey string
	schedTick       time.Duration
	schedClock      func() time.Time

	triggerMu      sync.Mutex
	triggerRunning bool
	triggerCtx     context.Context
	triggerCancel  context.CancelFunc
	triggerSubIDs  map[string]string

	schedMu     sync.Mutex
	schedCancel context.CancelFunc
	schedWG     sync.WaitGroup
	schedStates map[string]*scheduleRuntimeState

	activeMu sync.Mutex
	active   map[string]context.CancelFunc

	debugMu       sync.RWMutex
	debugSessions map[string]*DebugSession
}

// NewEngine creates a new workflow Engine with the given TaskRegistry and options.
// The main database must be provided via WithDatabase. Optional instance and task databases
// may be supplied via WithInstanceDatabase and WithTaskDatabase; when omitted or nil,
// both fall back to the main database.
func NewEngine(registry *TaskRegistry, opts ...EngineOption) (*Engine, error) {
	if registry == nil {
		registry = NewTaskRegistry()
	}
	e := &Engine{
		registry:      registry,
		schedTick:     time.Second,
		schedClock:    time.Now,
		schedStates:   make(map[string]*scheduleRuntimeState),
		triggerSubIDs: make(map[string]string),
		active:        make(map[string]context.CancelFunc),
		debugSessions: make(map[string]*DebugSession),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	if !isConcreteNonNil(e.mainDB) {
		return nil, fmt.Errorf("workflow: main database cannot be nil (use WithDatabase)")
	}
	if !isConcreteNonNil(e.instanceDB) {
		e.instanceDB = e.mainDB
	}
	if !isConcreteNonNil(e.taskDB) {
		e.taskDB = e.mainDB
	}

	st, err := NewDBStore(e.mainDB, e.instanceDB, e.shardKey)
	if err != nil {
		return nil, err
	}
	e.store = st
	e.instances = st
	e.definitions = st
	e.templates = st

	if err := e.InitDDL(context.Background()); err != nil {
		return nil, fmt.Errorf("workflow: init ddl: %w", err)
	}
	return e, nil
}

// Database returns the main database.IDatabase configured via WithDatabase.
func (e *Engine) Database() database.IDatabase {
	if e == nil {
		return nil
	}
	return e.mainDB
}

// InstanceDatabase returns the database.IDatabase used for workflow instances
// (WithInstanceDatabase when provided, otherwise the main database).
func (e *Engine) InstanceDatabase() database.IDatabase {
	if e == nil {
		return nil
	}
	return e.instanceDB
}

// TaskDatabase returns the database.IDatabase used for "db.query" tasks
// (WithTaskDatabase when provided, otherwise the main database).
func (e *Engine) TaskDatabase() database.IDatabase {
	if e == nil {
		return nil
	}
	return e.taskDB
}

// Store returns the Engine's internal Store backed by the main and instance databases.
func (e *Engine) Store() Store {
	if e == nil || e.store == nil {
		return nil
	}
	return e.store
}

// InitDDL creates workflow tables and indexes on the configured main and instance databases.
func (e *Engine) InitDDL(ctx context.Context) error {
	if e == nil || e.store == nil {
		return fmt.Errorf("workflow: database store is not initialized")
	}
	return e.store.InitDDL(ctx)
}

// TaskMessageBus returns the injected messaging.IMessageBus used for "mq.publish" tasks, or nil.
func (e *Engine) TaskMessageBus() messaging.IMessageBus {
	if e == nil {
		return nil
	}
	return e.taskBus
}

// TaskDataCache returns the injected database.IDataCache used for "cache.op" tasks, or nil.
func (e *Engine) TaskDataCache() database.IDataCache {
	if e == nil {
		return nil
	}
	return e.taskCache
}

// IsTaskAvailable reports whether taskName is registered and has any required concrete
// engine dependency injected (TaskDatabase for "db.query", TaskMessageBus for "mq.publish",
// TaskDataCache for "cache.op").
func (e *Engine) IsTaskAvailable(taskName string) bool {
	if e == nil || e.registry == nil || !e.registry.Has(taskName) {
		return false
	}
	switch taskName {
	case builtinTaskMessaging:
		return e.taskBus != nil
	case builtinTaskDatabase:
		return e.taskDB != nil
	case builtinTaskCache:
		return e.taskCache != nil
	default:
		return true
	}
}

// AvailableTasks returns the sorted list of registered task names whose required concrete
// dependencies are configured on the Engine.
func (e *Engine) AvailableTasks() []string {
	if e == nil || e.registry == nil {
		return nil
	}
	all := e.registry.List()
	out := make([]string, 0, len(all))
	for _, name := range all {
		if e.IsTaskAvailable(name) {
			out = append(out, name)
		}
	}
	return out
}

// ValidateDefinition validates structural integrity, registered tasks, and that any
// connectivity task ("mq.publish", "db.query", "cache.op") has a concrete implementation injected.
func (e *Engine) ValidateDefinition(def *model.WorkflowDefinition) error {
	var reg *TaskRegistry
	if e != nil {
		reg = e.registry
	}
	if err := ValidateDefinitionTasks(def, reg); err != nil {
		return err
	}
	if e == nil || def == nil {
		return nil
	}
	for _, step := range def.Steps {
		if step.Type != model.StepTypeCodes.TASK {
			continue
		}
		if e.IsTaskAvailable(step.Task) {
			continue
		}
		switch step.Task {
		case builtinTaskDatabase:
			return fmt.Errorf("%w: step %q requires TaskDatabase (IDatabase) to be injected for task %q",
				ErrTaskNotFound, step.Id, step.Task)
		case builtinTaskMessaging:
			return fmt.Errorf("%w: step %q requires TaskMessageBus (IMessageBus) to be injected for task %q",
				ErrTaskNotFound, step.Id, step.Task)
		case builtinTaskCache:
			return fmt.Errorf("%w: step %q requires TaskDataCache (IDataCache) to be injected for task %q",
				ErrTaskNotFound, step.Id, step.Task)
		default:
			return fmt.Errorf("%w: step %q references unavailable task %q",
				ErrTaskNotFound, step.Id, step.Task)
		}
	}
	return nil
}

// SaveDefinition persists a workflow definition in the configured DefinitionStore.
// When the entity change trigger listener is running, subscriptions are refreshed automatically.
func (e *Engine) SaveDefinition(ctx context.Context, def *model.WorkflowDefinition) error {
	if e.definitions == nil {
		return ErrNoDefinitionStore
	}
	if err := e.definitions.SaveDefinition(ctx, def); err != nil {
		return err
	}
	if e.isTriggerListenerRunning() {
		if err := e.SyncEntityChangeTriggers(ctx); err != nil {
			logger.Warn("failed to sync entity change triggers after saving definition %q: %s", def.Id, err.Error())
		}
	}
	return nil
}

// GetDefinition retrieves a workflow definition by ID from the main database store.
func (e *Engine) GetDefinition(ctx context.Context, id string) (*model.WorkflowDefinition, error) {
	if e.definitions == nil {
		return nil, ErrNoDefinitionStore
	}
	return e.definitions.GetDefinition(ctx, id)
}

// ListDefinitions returns all workflow definitions from the main database store.
func (e *Engine) ListDefinitions(ctx context.Context) ([]*model.WorkflowDefinition, error) {
	if e.definitions == nil {
		return nil, ErrNoDefinitionStore
	}
	return e.definitions.ListDefinitions(ctx)
}

// DeleteDefinition removes a workflow definition by ID from the main database store.
// When the entity change trigger listener is running, subscriptions are refreshed automatically.
func (e *Engine) DeleteDefinition(ctx context.Context, id string) error {
	if e.definitions == nil {
		return ErrNoDefinitionStore
	}
	if err := e.definitions.DeleteDefinition(ctx, id); err != nil {
		return err
	}
	if e.isTriggerListenerRunning() {
		if err := e.SyncEntityChangeTriggers(ctx); err != nil {
			logger.Warn("failed to sync entity change triggers after deleting definition %q: %s", id, err.Error())
		}
	}
	return nil
}

// SaveTemplate persists a workflow template in the configured TemplateStore.
func (e *Engine) SaveTemplate(ctx context.Context, tmpl *model.WorkflowTemplate) error {
	if e.templates == nil {
		return ErrNoTemplateStore
	}
	return e.templates.SaveTemplate(ctx, tmpl)
}

// GetTemplate retrieves a workflow template by ID from the configured TemplateStore.
func (e *Engine) GetTemplate(ctx context.Context, id string) (*model.WorkflowTemplate, error) {
	if e.templates == nil {
		return nil, ErrNoTemplateStore
	}
	return e.templates.GetTemplate(ctx, id)
}

// ListTemplates queries workflow templates matching the filter from the configured TemplateStore.
func (e *Engine) ListTemplates(ctx context.Context, filter model.TemplateFilter) ([]*model.WorkflowTemplate, error) {
	if e.templates == nil {
		return nil, ErrNoTemplateStore
	}
	return e.templates.ListTemplates(ctx, filter)
}

// DeleteTemplate deletes a workflow template by ID from the configured TemplateStore.
func (e *Engine) DeleteTemplate(ctx context.Context, id string) error {
	if e.templates == nil {
		return ErrNoTemplateStore
	}
	return e.templates.DeleteTemplate(ctx, id)
}

// Run executes a workflow definition synchronously and returns the final WorkflowInstance.
func (e *Engine) Run(ctx context.Context, def *model.WorkflowDefinition, input json.RawMessage) (*model.WorkflowInstance, error) {
	if err := e.ValidateDefinition(def); err != nil {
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
	return e.startWithContext(ctx, def, input, nil)
}

func (e *Engine) startWithContext(ctx context.Context, def *model.WorkflowDefinition, input json.RawMessage, extraCtx entity.Json) (string, error) {
	if err := e.ValidateDefinition(def); err != nil {
		return "", err
	}

	runCtx, cancel := context.WithCancel(ctx)
	inst := e.newInstance(def, input)
	for k, v := range extraCtx {
		if inst.Context == nil {
			inst.Context = make(entity.Json)
		}
		inst.Context[k] = v
	}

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

// DeleteInstance removes a tracked workflow instance by ID from the instance database store.
func (e *Engine) DeleteInstance(ctx context.Context, instanceID string) error {
	return e.instances.DeleteInstance(ctx, instanceID)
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

// workflowGraph is the compiled lookup view of a WorkflowDefinition's steps, transitions, and global config.
type workflowGraph struct {
	config       map[string]string
	steps        map[string]model.StepDefinition
	outgoing     map[string][]model.Transition
	incoming     map[string][]model.Transition
	matchingJoin map[string]string // forkStepID -> matching joinStepID (if any)
}

func compileGraph(def *model.WorkflowDefinition) *workflowGraph {
	g := &workflowGraph{
		config:       tuplesToConfigMap(def.Config),
		steps:        make(map[string]model.StepDefinition, len(def.Steps)),
		outgoing:     make(map[string][]model.Transition, len(def.Steps)),
		incoming:     make(map[string][]model.Transition, len(def.Steps)),
		matchingJoin: make(map[string]string),
	}
	for _, s := range def.Steps {
		g.steps[s.Id] = s
	}
	for _, tr := range def.Transitions {
		g.outgoing[tr.From] = append(g.outgoing[tr.From], tr)
		g.incoming[tr.To] = append(g.incoming[tr.To], tr)
	}
	for id, s := range g.steps {
		if s.Type == model.StepTypeCodes.FORK {
			if joinID := g.findMatchingJoin(id); joinID != "" {
				g.matchingJoin[id] = joinID
			}
		}
	}
	return g
}

// findMatchingJoin finds the nearest JOIN step reachable at nesting depth 0
// from every outgoing branch of forkID.
func (g *workflowGraph) findMatchingJoin(forkID string) string {
	branches := g.outgoing[forkID]
	if len(branches) == 0 {
		return ""
	}

	type queueItem struct {
		id    string
		depth int
		dist  int
	}

	branchDists := make([]map[string]int, len(branches))
	for i, br := range branches {
		joins := make(map[string]int)
		visited := make(map[string]int) // id -> min depth seen
		q := []queueItem{{id: br.To, depth: 0, dist: 1}}

		for len(q) > 0 {
			cur := q[0]
			q = q[1:]

			if prevDepth, seen := visited[cur.id]; seen && prevDepth <= cur.depth {
				continue
			}
			visited[cur.id] = cur.depth

			step := g.steps[cur.id]
			nextDepth := cur.depth
			if step.Type == model.StepTypeCodes.JOIN {
				if cur.depth == 0 {
					if prev, ok := joins[cur.id]; !ok || cur.dist < prev {
						joins[cur.id] = cur.dist
					}
					// Do not traverse past a depth-0 join when searching for this fork's join.
					continue
				}
				nextDepth = cur.depth - 1
			} else if step.Type == model.StepTypeCodes.FORK {
				nextDepth = cur.depth + 1
			}

			for _, tr := range g.outgoing[cur.id] {
				q = append(q, queueItem{id: tr.To, depth: nextDepth, dist: cur.dist + 1})
			}
		}
		branchDists[i] = joins
	}

	// Pick the JOIN present in all branches with the smallest total distance.
	bestJoin := ""
	bestTotal := -1
	for joinID, d0 := range branchDists[0] {
		total := d0
		inAll := true
		for i := 1; i < len(branchDists); i++ {
			d, ok := branchDists[i][joinID]
			if !ok {
				inAll = false
				break
			}
			total += d
		}
		if inAll && (bestTotal == -1 || total < bestTotal) {
			bestJoin = joinID
			bestTotal = total
		}
	}
	if bestJoin != "" {
		return bestJoin
	}

	// Fallback: pick a depth-0 JOIN configured with mode ANY reachable from the most branches.
	joinStats := make(map[string]struct {
		count int
		total int
	})
	for _, joins := range branchDists {
		for joinID, dist := range joins {
			if !isJoinAnyMode(g.steps[joinID]) {
				continue
			}
			st := joinStats[joinID]
			st.count++
			st.total += dist
			joinStats[joinID] = st
		}
	}
	bestCount := 0
	for joinID, st := range joinStats {
		if st.count > bestCount || (st.count == bestCount && (bestTotal == -1 || st.total < bestTotal)) {
			bestJoin = joinID
			bestCount = st.count
			bestTotal = st.total
		}
	}
	return bestJoin
}

func isJoinAnyMode(step model.StepDefinition) bool {
	return strings.EqualFold(strings.TrimSpace(step.JoinMode), model.JoinModes.ANY)
}

type runState struct {
	mu        sync.Mutex
	inst      *model.WorkflowInstance
	globalCtx *GlobalContext
	finished  bool
	debug     *DebugSession
}

func (s *runState) snapshot() *model.WorkflowInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inst.Context = s.globalCtx.Snapshot()
	return s.inst.Clone()
}

func (e *Engine) updateInstanceStatus(ctx context.Context, state *runState, status model.WorkflowStatusCode) {
	if state == nil {
		return
	}
	state.mu.Lock()
	if state.finished {
		state.mu.Unlock()
		return
	}
	state.inst.Status = status
	state.inst.Context = state.globalCtx.Snapshot()
	state.inst.UpdatedOn = entity.Now()
	snapshot := state.inst.Clone()
	err := e.instances.SaveInstance(context.WithoutCancel(ctx), snapshot)
	instID := state.inst.Id
	state.mu.Unlock()

	if err != nil {
		logger.Warn("failed to persist instance status: instance=%s status=%d error=%s",
			instID, status, err.Error())
	}
}

func (e *Engine) execute(ctx context.Context, def *model.WorkflowDefinition, inst *model.WorkflowInstance) error {
	gc := newGlobalContextFrom(def.Context)
	for k, v := range inst.Context {
		gc.Set(k, v)
	}
	state := &runState{inst: inst, globalCtx: gc}
	return e.executeWithState(ctx, def, state)
}

func (e *Engine) executeWithState(ctx context.Context, def *model.WorkflowDefinition, state *runState) error {
	gc := state.globalCtx
	if gc == nil {
		gc = newGlobalContextFrom(def.Context)
		for k, v := range state.inst.Context {
			gc.Set(k, v)
		}
		state.globalCtx = gc
	}
	inst := state.inst
	graph := compileGraph(def)
	baseCtx := withSecretResolver(withTaskDependencies(ctx, e.taskDB, e.taskBus, e.taskCache), e.secretResolver)
	execCtx := withStepConfig(withGlobalContext(baseCtx, gc), graph.config, nil)
	state.mu.Lock()
	inst.Context = gc.Snapshot()
	state.mu.Unlock()

	logger.Info("workflow started: instance=%s workflow=%s version=%s start=%s",
		inst.Id, def.Id, def.Version, def.StartStepId)

	output, _, _, err := e.runFrom(execCtx, state, graph, def.StartStepId, "", "", cloneRawJSON(inst.Input))

	now := entity.Now()
	state.mu.Lock()
	state.finished = true
	inst.CompletedOn = now
	inst.UpdatedOn = now
	inst.Context = gc.Snapshot()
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
	// Use a detached context when persisting final state so canceled runs still record their terminal status.
	saveCtx := context.WithoutCancel(ctx)
	saveErr := e.instances.SaveInstance(saveCtx, snapshot)
	state.mu.Unlock()

	if saveErr != nil {
		logger.Error("failed to save final workflow instance: instance=%s error=%s", inst.Id, saveErr.Error())
		if err == nil {
			return saveErr
		}
	}

	return err
}

// runFrom executes steps starting at startStepID until either a terminal step is reached
// or execution arrives at stopAtJoinID. It returns the final JSON output, the ID of the
// last step executed before stopping, and whether execution stopped at stopAtJoinID.
func (e *Engine) runFrom(
	ctx context.Context,
	state *runState,
	graph *workflowGraph,
	startStepID string,
	stopAtJoinID string,
	branch string,
	input json.RawMessage,
) (json.RawMessage, string, bool, error) {
	curID := startStepID
	curInput := cloneRawJSON(input)
	lastStepID := ""

	for curID != "" {
		if stopAtJoinID != "" && curID == stopAtJoinID {
			return curInput, lastStepID, true, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, lastStepID, false, err
		}

		step, ok := graph.steps[curID]
		if !ok {
			return nil, lastStepID, false, fmt.Errorf("%w: unknown step %q", ErrInvalidDefinition, curID)
		}

		switch step.Type {
		case model.StepTypeCodes.INITIAL:
			dbgRes, err := state.debug.beforeStep(ctx, graph, step, branch, curInput)
			if err != nil {
				return nil, lastStepID, false, err
			}
			if dbgRes.hasContext {
				state.globalCtx.replaceAll(dbgRes.context)
			}
			curInput = cloneRawJSON(dbgRes.input)

			stepCtx := withStepDefinition(withStepConfig(ctx, graph.config, step.Config), step)
			now := entity.Now()
			idx := e.recordStepStart(ctx, state, model.StepInstance{
				StepId:        step.Id,
				StepName:      step.Name,
				StepType:      model.StepTypeCodes.INITIAL,
				Branch:        branch,
				Status:        model.WorkflowStatusCodes.RUNNING,
				Input:         cloneRawJSON(curInput),
				Variables:     BuildStepVariablesSnapshot(stepCtx, graph.config, step, curInput),
				ContextBefore: state.globalCtx.Snapshot(),
				Mocked:        dbgRes.mocked,
				StartedOn:     now,
			})
			stepOut := curInput
			if dbgRes.mocked {
				stepOut = cloneRawJSON(dbgRes.mockOutput)
			}
			applySetContext(stepCtx, state.globalCtx, step.SetContext, stepOut)
			e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.COMPLETED, stepOut, "", 0, entity.Now())

			curInput = stepOut
			lastStepID = curID
			nextID, err := e.resolveNext(ctx, graph, curID, curInput)
			if err != nil {
				return nil, curID, false, err
			}
			e.recordStepNext(ctx, state, idx, nextID)
			curID = nextID

		case model.StepTypeCodes.FINAL:
			dbgRes, err := state.debug.beforeStep(ctx, graph, step, branch, curInput)
			if err != nil {
				return nil, lastStepID, false, err
			}
			if dbgRes.hasContext {
				state.globalCtx.replaceAll(dbgRes.context)
			}
			curInput = cloneRawJSON(dbgRes.input)

			stepCtx := withStepDefinition(withStepConfig(ctx, graph.config, step.Config), step)
			now := entity.Now()
			idx := e.recordStepStart(ctx, state, model.StepInstance{
				StepId:        step.Id,
				StepName:      step.Name,
				StepType:      model.StepTypeCodes.FINAL,
				Branch:        branch,
				Status:        model.WorkflowStatusCodes.RUNNING,
				Input:         cloneRawJSON(curInput),
				Variables:     BuildStepVariablesSnapshot(stepCtx, graph.config, step, curInput),
				ContextBefore: state.globalCtx.Snapshot(),
				Mocked:        dbgRes.mocked,
				StartedOn:     now,
			})
			stepOut := curInput
			if dbgRes.mocked {
				stepOut = cloneRawJSON(dbgRes.mockOutput)
			}
			applySetContext(stepCtx, state.globalCtx, step.SetContext, stepOut)
			e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.COMPLETED, stepOut, "", 0, entity.Now())
			return stepOut, curID, false, nil

		case model.StepTypeCodes.TASK:
			stepCtx := withStepDefinition(withStepConfig(ctx, graph.config, step.Config), step)
			out, idx, err := e.runTaskStep(stepCtx, state, graph.config, step, branch, curInput, graph)
			if err != nil {
				return nil, curID, false, err
			}
			curInput = out
			lastStepID = curID

			nextID, err := e.resolveNext(ctx, graph, curID, curInput)
			if err != nil {
				return nil, curID, false, err
			}
			e.recordStepNext(ctx, state, idx, nextID)
			curID = nextID

		case model.StepTypeCodes.FORK:
			out, nextAfterJoin, joinID, err := e.runForkStep(ctx, state, graph, step, branch, curInput)
			if err != nil {
				return nil, curID, false, err
			}
			curInput = out
			if joinID != "" {
				lastStepID = joinID
			} else {
				lastStepID = curID
			}
			curID = nextAfterJoin

		case model.StepTypeCodes.JOIN:
			// Reached a JOIN that is not stopAtJoinID (e.g. a join wired outside a fork).
			dbgRes, err := state.debug.beforeStep(ctx, graph, step, branch, curInput)
			if err != nil {
				return nil, lastStepID, false, err
			}
			if dbgRes.hasContext {
				state.globalCtx.replaceAll(dbgRes.context)
			}
			curInput = cloneRawJSON(dbgRes.input)

			stepCtx := withStepDefinition(withStepConfig(ctx, graph.config, step.Config), step)
			now := entity.Now()
			idx := e.recordStepStart(ctx, state, model.StepInstance{
				StepId:        step.Id,
				StepName:      step.Name,
				StepType:      model.StepTypeCodes.JOIN,
				Branch:        branch,
				Status:        model.WorkflowStatusCodes.RUNNING,
				Input:         cloneRawJSON(curInput),
				Variables:     BuildStepVariablesSnapshot(stepCtx, graph.config, step, curInput),
				ContextBefore: state.globalCtx.Snapshot(),
				Mocked:        dbgRes.mocked,
				StartedOn:     now,
			})
			if !dbgRes.mocked && len(graph.incoming[curID]) > 1 && !isJoinAnyMode(step) {
				err := fmt.Errorf("join step %q (mode ALL) requires all %d incoming branches, but only 1 executed",
					step.Id, len(graph.incoming[curID]))
				e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.FAILED, nil, err.Error(), 0, entity.Now())
				return nil, curID, false, err
			}
			stepOut := curInput
			if dbgRes.mocked {
				stepOut = cloneRawJSON(dbgRes.mockOutput)
			}
			applySetContext(stepCtx, state.globalCtx, step.SetContext, stepOut)
			e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.COMPLETED, stepOut, "", 0, entity.Now())

			curInput = stepOut
			lastStepID = curID
			nextID, err := e.resolveNext(ctx, graph, curID, curInput)
			if err != nil {
				return nil, curID, false, err
			}
			e.recordStepNext(ctx, state, idx, nextID)
			curID = nextID

		default:
			return nil, curID, false, fmt.Errorf("%w: unsupported step type %d", ErrInvalidDefinition, step.Type)
		}
	}

	return curInput, lastStepID, false, nil
}

// resolveNext evaluates outgoing transitions for stepID against output and returns the next step ID
// (or "" if the step is terminal or no route matched).
func (e *Engine) resolveNext(ctx context.Context, graph *workflowGraph, stepID string, output json.RawMessage) (string, error) {
	outs := graph.outgoing[stepID]
	if len(outs) == 0 {
		return "", nil
	}

	// Single unconditional transition fast-path.
	if len(outs) == 1 && strings.TrimSpace(outs[0].Condition) == "" {
		return outs[0].To, nil
	}

	defaultTarget := ""
	stepCfg := graph.steps[stepID].Config
	evalCtx := withStepConfig(ctx, graph.config, stepCfg)
	for _, tr := range outs {
		if tr.IsDefault {
			defaultTarget = tr.To
			continue
		}
		cond := strings.TrimSpace(tr.Condition)
		if cond == "" {
			defaultTarget = tr.To
			continue
		}
		matched, err := EvaluateCondition(evalCtx, e.registry, cond, output)
		if err != nil {
			return "", fmt.Errorf("evaluate transition %q -> %q (%s): %w", stepID, tr.To, cond, err)
		}
		if matched {
			return tr.To, nil
		}
	}

	return defaultTarget, nil
}

func (e *Engine) runTaskStep(
	ctx context.Context,
	state *runState,
	wfConfig map[string]string,
	step model.StepDefinition,
	branch string,
	input json.RawMessage,
	graph *workflowGraph,
) (json.RawMessage, int, error) {
	fn, ok := e.registry.Get(step.Task)
	if !ok {
		return nil, -1, fmt.Errorf("%w: %q", ErrTaskNotFound, step.Task)
	}

	dbgRes, err := state.debug.beforeStep(ctx, graph, step, branch, input)
	if err != nil {
		return nil, -1, err
	}
	if dbgRes.hasContext {
		state.globalCtx.replaceAll(dbgRes.context)
	}
	input = cloneRawJSON(dbgRes.input)

	started := entity.Now()
	idx := e.recordStepStart(ctx, state, model.StepInstance{
		StepId:        step.Id,
		StepName:      step.Name,
		StepType:      model.StepTypeCodes.TASK,
		Branch:        branch,
		Task:          step.Task,
		Status:        model.WorkflowStatusCodes.RUNNING,
		Input:         cloneRawJSON(input),
		Variables:     BuildStepVariablesSnapshot(ctx, wfConfig, step, input),
		ContextBefore: state.globalCtx.Snapshot(),
		Mocked:        dbgRes.mocked,
		StartedOn:     started,
	})

	logger.Info("step started: instance=%s step=%s task=%s branch=%s mocked=%t",
		state.inst.Id, step.Id, step.Task, branch, dbgRes.mocked)

	if dbgRes.mocked {
		output := cloneRawJSON(dbgRes.mockOutput)
		finished := entity.Now()
		applySetContext(ctx, state.globalCtx, step.SetContext, output)
		e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.COMPLETED, output, "", 0, finished)
		return output, idx, nil
	}

	// Optional pre-execution delay (context-aware).
	if step.DelayMs > 0 {
		if err := sleepWithContext(ctx, time.Duration(step.DelayMs)*time.Millisecond); err != nil {
			finished := entity.Now()
			e.recordStepFinish(ctx, state, idx, model.WorkflowStatusCodes.CANCELED, nil, err.Error(), 0, finished)
			return nil, idx, fmt.Errorf("step %q (%s) delay canceled: %w", step.Id, step.Task, err)
		}
	}

	var (
		output     json.RawMessage
		retryCount int
	)
	maxAttempts := 1 + step.MaxRetries
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			retryCount = attempt
			logger.Warn("step retry: instance=%s step=%s task=%s attempt=%d/%d",
				state.inst.Id, step.Id, step.Task, attempt, step.MaxRetries)
			if step.RetryDelayMs > 0 {
				if sleepErr := sleepWithContext(ctx, time.Duration(step.RetryDelayMs)*time.Millisecond); sleepErr != nil {
					err = sleepErr
					break
				}
			}
		}

		attemptCtx := ctx
		var cancel context.CancelFunc
		if step.TimeoutMs > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, time.Duration(step.TimeoutMs)*time.Millisecond)
		}

		output, err = fn(attemptCtx, cloneRawJSON(input))
		if cancel != nil {
			cancel()
		}

		if err == nil {
			break
		}
		// Do not retry if the parent workflow context was canceled.
		if ctx.Err() != nil {
			break
		}
	}

	finished := entity.Now()

	status := model.WorkflowStatusCodes.COMPLETED
	errMsg := ""
	if err != nil {
		if errors.Is(err, context.Canceled) && ctx.Err() == context.Canceled {
			status = model.WorkflowStatusCodes.CANCELED
		} else {
			status = model.WorkflowStatusCodes.FAILED
		}
		errMsg = err.Error()
		logger.Error("step failed: instance=%s step=%s task=%s branch=%s retries=%d error=%s",
			state.inst.Id, step.Id, step.Task, branch, retryCount, errMsg)
	} else {
		applySetContext(ctx, state.globalCtx, step.SetContext, output)
		logger.Info("step completed: instance=%s step=%s task=%s branch=%s retries=%d duration_ms=%d",
			state.inst.Id, step.Id, step.Task, branch, retryCount, int64(finished-started))
	}

	e.recordStepFinish(ctx, state, idx, status, output, errMsg, retryCount, finished)
	if err != nil {
		return nil, idx, fmt.Errorf("step %q (%s): %w", step.Id, step.Task, err)
	}
	return output, idx, nil
}

type branchOutcome struct {
	branchTo      string
	lastID        string
	out           json.RawMessage
	stoppedAtJoin bool
	err           error
}

func (e *Engine) runForkStep(
	ctx context.Context,
	state *runState,
	graph *workflowGraph,
	step model.StepDefinition,
	parentBranch string,
	input json.RawMessage,
) (json.RawMessage, string, string, error) {
	branches := graph.outgoing[step.Id]
	joinID := graph.matchingJoin[step.Id]
	isAnyJoin := joinID != "" && isJoinAnyMode(graph.steps[joinID])

	dbgRes, err := state.debug.beforeStep(ctx, graph, step, parentBranch, input)
	if err != nil {
		return nil, "", joinID, err
	}
	if dbgRes.hasContext {
		state.globalCtx.replaceAll(dbgRes.context)
	}
	input = cloneRawJSON(dbgRes.input)

	started := entity.Now()
	forkStepCtx := withStepDefinition(withStepConfig(ctx, graph.config, step.Config), step)
	forkIdx := e.recordStepStart(ctx, state, model.StepInstance{
		StepId:        step.Id,
		StepName:      step.Name,
		StepType:      model.StepTypeCodes.FORK,
		Branch:        parentBranch,
		Status:        model.WorkflowStatusCodes.RUNNING,
		Input:         cloneRawJSON(input),
		Variables:     BuildStepVariablesSnapshot(forkStepCtx, graph.config, step, input),
		ContextBefore: state.globalCtx.Snapshot(),
		Mocked:        dbgRes.mocked,
		StartedOn:     started,
	})

	logger.Info("parallel fork started: instance=%s step=%s branches=%d join=%s fail_fast=%t join_any=%t",
		state.inst.Id, step.Id, len(branches), joinID, step.FailFast, isAnyJoin)

	var joinedJSON json.RawMessage
	if dbgRes.mocked {
		joinedJSON = cloneRawJSON(dbgRes.mockOutput)
		finished := entity.Now()
		applySetContext(forkStepCtx, state.globalCtx, step.SetContext, joinedJSON)
		e.recordStepFinish(ctx, state, forkIdx, model.WorkflowStatusCodes.COMPLETED, joinedJSON, "", 0, finished)
	} else {
		branchCtx := ctx
		var cancel context.CancelFunc
		if step.FailFast || isAnyJoin {
			branchCtx, cancel = context.WithCancel(ctx)
			defer cancel()
		}

		var (
			forkMu      sync.Mutex
			remaining   = len(branches)
			forkResumed bool
		)
		if len(branches) > 0 {
			state.debug.adjustWorkers(len(branches) - 1)
		}

		resultsCh := make(chan branchOutcome, len(branches))
		for _, tr := range branches {
			tr := tr
			branchLabel := tr.To
			if parentBranch != "" {
				branchLabel = parentBranch + "/" + tr.To
			}

			go func() {
				out, lastID, stoppedAtJoin, bErr := e.runFrom(branchCtx, state, graph, tr.To, joinID, branchLabel, cloneRawJSON(input))
				oc := branchOutcome{
					branchTo:      tr.To,
					lastID:        lastID,
					out:           out,
					stoppedAtJoin: stoppedAtJoin,
					err:           bErr,
				}
				var transferToParent bool
				forkMu.Lock()
				remaining--
				if !forkResumed {
					if remaining == 0 || (isAnyJoin && bErr == nil && stoppedAtJoin) {
						forkResumed = true
						transferToParent = true
					}
				}
				forkMu.Unlock()
				if !transferToParent {
					state.debug.adjustWorkers(-1)
				}
				resultsCh <- oc
			}()
		}

		outputs := make(map[string]json.RawMessage, len(branches))
		errs := make([]error, 0)
		recordOutput := func(oc branchOutcome) {
			key := oc.lastID
			if key == "" {
				key = oc.branchTo
			}
			if len(oc.out) == 0 {
				outputs[key] = json.RawMessage("null")
			} else {
				outputs[key] = cloneRawJSON(oc.out)
			}
		}

		if isAnyJoin {
			for i := 0; i < len(branches); i++ {
				oc := <-resultsCh
				if oc.err == nil && oc.stoppedAtJoin {
					recordOutput(oc)
				drain:
					for {
						select {
						case extra := <-resultsCh:
							if extra.err == nil && extra.stoppedAtJoin {
								recordOutput(extra)
							}
						default:
							break drain
						}
					}
					cancel()
					state.debug.evictWaiters(branchCtx)
					break
				}
				if oc.err != nil {
					errs = append(errs, fmt.Errorf("branch %q: %w", oc.branchTo, oc.err))
				} else {
					errs = append(errs, fmt.Errorf("branch %q finished without reaching join %q", oc.branchTo, joinID))
				}
			}
			if len(outputs) > 0 {
				errs = nil
			}
		} else {
			for i := 0; i < len(branches); i++ {
				oc := <-resultsCh
				if oc.err != nil {
					errs = append(errs, fmt.Errorf("branch %q: %w", oc.branchTo, oc.err))
					if step.FailFast && cancel != nil {
						cancel()
					}
					continue
				}
				if joinID != "" && !oc.stoppedAtJoin {
					errs = append(errs, fmt.Errorf("branch %q finished without reaching join %q (mode ALL)", oc.branchTo, joinID))
					if step.FailFast && cancel != nil {
						cancel()
					}
					continue
				}
				recordOutput(oc)
			}
		}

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
			e.recordStepFinish(ctx, state, forkIdx, status, nil, joinedErr.Error(), 0, finished)
			return nil, "", joinID, fmt.Errorf("fork step %q: %w", step.Id, joinedErr)
		}

		joinedJSON, err = json.Marshal(outputs)
		if err != nil {
			e.recordStepFinish(ctx, state, forkIdx, model.WorkflowStatusCodes.FAILED, nil, err.Error(), 0, finished)
			return nil, "", joinID, fmt.Errorf("fork step %q join marshal: %w", step.Id, err)
		}

		applySetContext(forkStepCtx, state.globalCtx, step.SetContext, joinedJSON)
		e.recordStepFinish(ctx, state, forkIdx, model.WorkflowStatusCodes.COMPLETED, joinedJSON, "", 0, finished)
	}

	if joinID == "" {
		logger.Info("parallel fork completed (no join): instance=%s step=%s duration_ms=%d",
			state.inst.Id, step.Id, int64(entity.Now()-started))
		return joinedJSON, "", "", nil
	}

	// Pause at JOIN step if debugging, then record execution and resolve the next transition after the join.
	joinStep := graph.steps[joinID]
	joinDbg, err := state.debug.beforeStep(ctx, graph, joinStep, parentBranch, joinedJSON)
	if err != nil {
		return nil, "", joinID, err
	}
	if joinDbg.hasContext {
		state.globalCtx.replaceAll(joinDbg.context)
	}
	joinedJSON = cloneRawJSON(joinDbg.input)

	joinStepCtx := withStepDefinition(withStepConfig(ctx, graph.config, joinStep.Config), joinStep)
	joinNow := entity.Now()
	joinIdx := e.recordStepStart(ctx, state, model.StepInstance{
		StepId:        joinID,
		StepName:      joinStep.Name,
		StepType:      model.StepTypeCodes.JOIN,
		Branch:        parentBranch,
		Status:        model.WorkflowStatusCodes.RUNNING,
		Input:         cloneRawJSON(joinedJSON),
		Variables:     BuildStepVariablesSnapshot(joinStepCtx, graph.config, joinStep, joinedJSON),
		ContextBefore: state.globalCtx.Snapshot(),
		Mocked:        joinDbg.mocked,
		StartedOn:     joinNow,
	})
	joinOut := joinedJSON
	if joinDbg.mocked {
		joinOut = cloneRawJSON(joinDbg.mockOutput)
	}
	applySetContext(joinStepCtx, state.globalCtx, joinStep.SetContext, joinOut)
	e.recordStepFinish(ctx, state, joinIdx, model.WorkflowStatusCodes.COMPLETED, joinOut, "", 0, entity.Now())

	logger.Info("parallel join completed: instance=%s fork=%s join=%s mode=%s duration_ms=%d",
		state.inst.Id, step.Id, joinID, joinStep.JoinMode, int64(entity.Now()-started))

	nextID, err := e.resolveNext(ctx, graph, joinID, joinOut)
	if err != nil {
		return nil, "", joinID, err
	}
	e.recordStepNext(ctx, state, joinIdx, nextID)
	e.recordStepNext(ctx, state, forkIdx, joinID)
	return joinOut, nextID, joinID, nil
}

func (e *Engine) recordStepStart(ctx context.Context, state *runState, exec model.StepInstance) int {
	state.mu.Lock()
	if state.finished {
		state.mu.Unlock()
		return -1
	}
	state.inst.Steps = append(state.inst.Steps, exec)
	state.inst.Context = state.globalCtx.Snapshot()
	state.inst.UpdatedOn = entity.Now()
	idx := len(state.inst.Steps) - 1
	instID := state.inst.Id
	snapshot := state.inst.Clone()
	err := e.instances.SaveInstance(context.WithoutCancel(ctx), snapshot)
	state.mu.Unlock()

	if err != nil {
		logger.Warn("failed to persist step start: instance=%s step=%s error=%s",
			instID, exec.StepId, err.Error())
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
	retryCount int,
	finished entity.Timestamp,
) {
	if idx < 0 {
		return
	}
	state.mu.Lock()
	if state.finished || idx >= len(state.inst.Steps) {
		state.mu.Unlock()
		return
	}
	step := &state.inst.Steps[idx]
	step.Status = status
	step.Output = cloneRawJSON(output)
	step.Context = state.globalCtx.Snapshot()
	step.Error = errMsg
	step.RetryCount = retryCount
	step.CompletedOn = finished
	step.DurationMs = int64(finished - step.StartedOn)
	stepID := step.StepId
	instID := state.inst.Id
	state.inst.Context = state.globalCtx.Snapshot()
	state.inst.UpdatedOn = finished
	snapshot := state.inst.Clone()
	err := e.instances.SaveInstance(context.WithoutCancel(ctx), snapshot)
	state.mu.Unlock()

	if err != nil {
		logger.Warn("failed to persist step completion: instance=%s step=%s error=%s",
			instID, stepID, err.Error())
	}
}

func (e *Engine) recordStepNext(ctx context.Context, state *runState, idx int, nextStepID string) {
	if idx < 0 || nextStepID == "" {
		return
	}
	state.mu.Lock()
	if state.finished || idx >= len(state.inst.Steps) {
		state.mu.Unlock()
		return
	}
	state.inst.Steps[idx].NextStepId = nextStepID
	snapshot := state.inst.Clone()
	err := e.instances.SaveInstance(context.WithoutCancel(ctx), snapshot)
	instID := state.inst.Id
	state.mu.Unlock()

	if err != nil {
		logger.Warn("failed to persist step next transition: instance=%s stepIdx=%d error=%s",
			instID, idx, err.Error())
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// applySetContext evaluates a step's SetContext directives against its JSON output,
// shared context (ctx.XXX), and read-only config (config.XXX), and writes the resolved values
// to the workflow's shared GlobalContext.
func applySetContext(ctx context.Context, gc *GlobalContext, directives entity.Json, output json.RawMessage) {
	if gc == nil || len(directives) == 0 {
		return
	}
	var parsed any
	parsedReady := false
	ensureParsed := func() any {
		if !parsedReady {
			parsedReady = true
			if len(output) > 0 {
				_ = json.Unmarshal(output, &parsed)
			}
		}
		return parsed
	}

	for key, expr := range directives {
		if s, ok := expr.(string); ok {
			trimmed := strings.TrimSpace(s)
			switch {
			case trimmed == "$":
				gc.Set(key, ensureParsed())
				continue
			case strings.HasPrefix(trimmed, "$."):
				if val, found := lookupPath(ensureParsed(), trimmed[2:]); found {
					gc.Set(key, val)
				}
				continue
			case strings.HasPrefix(trimmed, "step."):
				if val, found := lookupPath(ensureParsed(), trimmed[5:]); found {
					gc.Set(key, val)
				}
				continue
			case strings.HasPrefix(trimmed, "input."):
				if val, found := lookupPath(ensureParsed(), trimmed[6:]); found {
					gc.Set(key, val)
				}
				continue
			case strings.HasPrefix(trimmed, "ctx."):
				if val, found := lookupMapOrPath(map[string]any(gc.Snapshot()), trimmed[4:]); found {
					gc.Set(key, val)
				}
				continue
			case strings.HasPrefix(trimmed, "config."):
				if val, found := lookupMapOrPath(map[string]any(ConfigFromContext(ctx)), trimmed[7:]); found {
					gc.Set(key, val)
				}
				continue
			case strings.HasPrefix(trimmed, "cfg."):
				if val, found := lookupMapOrPath(map[string]any(ConfigFromContext(ctx)), trimmed[4:]); found {
					gc.Set(key, val)
				}
				continue
			case strings.Contains(s, "{{"):
				gc.Set(key, ResolveValuePlaceholders(ctx, output, s))
				continue
			}
		}
		gc.Set(key, expr)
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

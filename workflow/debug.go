package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

const defaultDebugIdleTimeout = 15 * time.Minute
const maxFinishedDebugSessions = 50

// DebugOption configures an interactive workflow debug session.
type DebugOption func(*debugOptions)

type debugOptions struct {
	breakpoints      []string
	idleTimeout      time.Duration
	pauseImmediately bool
}

// WithBreakpoints sets step IDs where Continue will pause before executing the step.
func WithBreakpoints(stepIDs ...string) DebugOption {
	return func(o *debugOptions) {
		for _, id := range stepIDs {
			trimmed := strings.TrimSpace(id)
			if trimmed != "" {
				o.breakpoints = append(o.breakpoints, trimmed)
			}
		}
	}
}

// WithDebugIdleTimeout sets how long an idle debug session stays alive before auto-canceling.
func WithDebugIdleTimeout(d time.Duration) DebugOption {
	return func(o *debugOptions) {
		if d > 0 {
			o.idleTimeout = d
		}
	}
}

// WithPauseImmediately controls whether debugging pauses before the very first step (default: true).
// When set to false, execution runs until the first configured breakpoint or completion.
func WithPauseImmediately(pause bool) DebugOption {
	return func(o *debugOptions) {
		o.pauseImmediately = pause
	}
}

// DebugStepInput holds optional overrides and mock output supplied when advancing a paused debug step.
type DebugStepInput struct {
	Input      json.RawMessage `json:"input,omitempty"`
	Context    entity.Json     `json:"context,omitempty"`
	MockOutput json.RawMessage `json:"mockOutput,omitempty"`
	HasMock    bool            `json:"hasMock,omitempty"`
}

type debugMode int

const (
	debugModeStep debugMode = iota
	debugModeContinue
)

type debugCommand struct {
	input      json.RawMessage
	hasInput   bool
	context    entity.Json
	hasContext bool
	mockOutput json.RawMessage
	mocked     bool
}

type debugBeforeResult struct {
	input      json.RawMessage
	hasInput   bool
	context    entity.Json
	hasContext bool
	mockOutput json.RawMessage
	mocked     bool
}

type debugWaiter struct {
	ctx      context.Context
	step     model.StepDefinition
	branch   string
	paused   *model.DebugPausedStep
	resumeCh chan debugCommand
	evicted  bool
}

// DebugSession controls interactive step-by-step execution of a workflow instance.
type DebugSession struct {
	engine     *Engine
	sessionID  string
	workflowID string
	cancel     context.CancelFunc
	state      *runState

	mu           sync.Mutex
	mode         debugMode
	breakpoints  map[string]bool
	waiters      []*debugWaiter
	activeCount  int
	done         bool
	finishedOn   time.Time
	stateChanged chan struct{}
	doneCh       chan struct{}
	idleTimeout  time.Duration
	idleTimer    *time.Timer
}

func newDebugSession(
	engine *Engine,
	state *runState,
	workflowID string,
	cancel context.CancelFunc,
	opts debugOptions,
) *DebugSession {
	bp := make(map[string]bool, len(opts.breakpoints))
	for _, id := range opts.breakpoints {
		bp[id] = true
	}
	mode := debugModeStep
	if !opts.pauseImmediately {
		mode = debugModeContinue
	}
	idle := opts.idleTimeout
	if idle <= 0 {
		idle = defaultDebugIdleTimeout
	}
	s := &DebugSession{
		engine:       engine,
		sessionID:    state.inst.Id,
		workflowID:   workflowID,
		cancel:       cancel,
		state:        state,
		mode:         mode,
		breakpoints:  bp,
		activeCount:  1,
		stateChanged: make(chan struct{}),
		doneCh:       make(chan struct{}),
		idleTimeout:  idle,
	}
	s.idleTimer = time.AfterFunc(idle, func() {
		s.cancel()
	})
	return s
}

func (s *DebugSession) resetIdleTimer() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.done && s.idleTimer != nil {
		s.idleTimer.Reset(s.idleTimeout)
	}
	s.mu.Unlock()
}

func (s *DebugSession) notifyLocked() {
	close(s.stateChanged)
	s.stateChanged = make(chan struct{})
}

func (s *DebugSession) adjustWorkers(delta int) {
	if s == nil || delta == 0 {
		return
	}
	var pauseNow bool
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	s.activeCount += delta
	if s.activeCount < 0 {
		s.activeCount = 0
	}
	if s.activeCount == 0 && len(s.waiters) > 0 {
		pauseNow = true
	}
	s.notifyLocked()
	s.mu.Unlock()

	if pauseNow {
		s.engine.updateInstanceStatus(context.Background(), s.state, model.WorkflowStatusCodes.PAUSED)
	}
}

func (s *DebugSession) evictWaiters(targetCtx context.Context) {
	if s == nil || targetCtx == nil {
		return
	}
	s.mu.Lock()
	if s.done || len(s.waiters) == 0 {
		s.mu.Unlock()
		return
	}
	kept := s.waiters[:0]
	for _, w := range s.waiters {
		if w.ctx == targetCtx {
			w.evicted = true
			s.activeCount++
			continue
		}
		kept = append(kept, w)
	}
	s.waiters = kept
	s.notifyLocked()
	s.mu.Unlock()
}

func (s *DebugSession) markFinished() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	s.done = true
	s.activeCount = 0
	s.waiters = nil
	s.finishedOn = time.Now()
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	close(s.doneCh)
	s.notifyLocked()
	s.mu.Unlock()
}

func (s *DebugSession) beforeStep(
	ctx context.Context,
	graph *workflowGraph,
	step model.StepDefinition,
	branch string,
	input json.RawMessage,
) (debugBeforeResult, error) {
	if s == nil {
		return debugBeforeResult{input: input}, nil
	}

	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return debugBeforeResult{}, context.Canceled
	}
	shouldPause := s.mode == debugModeStep || s.breakpoints[step.Id]
	if !shouldPause {
		s.mu.Unlock()
		return debugBeforeResult{input: input}, nil
	}

	// Build paused inspection payload outside state lock using deep, secret-redacted snapshots.
	stepCfgCtx := withStepDefinition(withStepConfig(ctx, graph.config, step.Config), step)
	wfCfgJson := RedactSensitiveMap(stringMapToJson(graph.config))
	rawStepCfg := RedactSensitiveMap(step.Config)
	mergedCfg := RedactSensitiveMap(ConfigFromContext(stepCfgCtx))
	preview := BuildStepResolvedPreview(stepCfgCtx, step, input)
	liveCtx := s.state.globalCtx.Snapshot()

	w := &debugWaiter{
		ctx:    ctx,
		step:   step,
		branch: branch,
		paused: &model.DebugPausedStep{
			StepId:          step.Id,
			StepName:        step.Name,
			StepType:        step.Type,
			Branch:          branch,
			Task:            step.Task,
			Input:           cloneRawJSON(input),
			WorkflowConfig:  wfCfgJson,
			StepConfig:      rawStepCfg,
			MergedConfig:    mergedCfg,
			ResolvedPreview: preview,
			Context:         liveCtx,
		},
		resumeCh: make(chan debugCommand, 1),
	}

	s.waiters = append(s.waiters, w)
	s.activeCount--
	if s.activeCount < 0 {
		s.activeCount = 0
	}
	pauseNow := s.activeCount == 0
	s.notifyLocked()
	s.mu.Unlock()

	if pauseNow {
		s.engine.updateInstanceStatus(ctx, s.state, model.WorkflowStatusCodes.PAUSED)
	}

	select {
	case cmd := <-w.resumeCh:
		res := debugBeforeResult{
			input:      input,
			context:    cmd.context,
			hasContext: cmd.hasContext,
			mockOutput: cmd.mockOutput,
			mocked:     cmd.mocked,
		}
		if cmd.hasInput {
			res.input = cmd.input
			res.hasInput = true
		}
		return res, nil

	case <-ctx.Done():
		s.mu.Lock()
		if !w.evicted {
			for i, existing := range s.waiters {
				if existing == w {
					s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
					break
				}
			}
			if !s.done {
				s.activeCount++
				s.notifyLocked()
			}
		}
		s.mu.Unlock()
		return debugBeforeResult{}, ctx.Err()
	}
}

func (s *DebugSession) waitUntilPausedOrDone(ctx context.Context) error {
	for {
		s.mu.Lock()
		settled := s.done || (s.activeCount == 0 && len(s.waiters) > 0)
		ch := s.stateChanged
		s.mu.Unlock()
		if settled {
			return nil
		}
		select {
		case <-ch:
		case <-s.doneCh:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// StepNext executes the next paused step (applying optional input, context, or mock output overrides)
// and waits until the workflow pauses before the subsequent step or finishes.
func (s *DebugSession) StepNext(ctx context.Context, opts DebugStepInput) (*model.DebugSnapshot, error) {
	s.resetIdleTimer()

	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil, ErrDebugSessionFinished
	}
	if len(s.waiters) == 0 {
		s.mu.Unlock()
		return nil, ErrDebugSessionNotPaused
	}

	w := s.waiters[0]
	s.waiters = s.waiters[1:]
	s.mode = debugModeStep
	s.activeCount++

	cmd := debugCommand{}
	trimmedIn := bytes.TrimSpace(opts.Input)
	if len(trimmedIn) > 0 {
		cmd.input = cloneRawJSON(trimmedIn)
		cmd.hasInput = true
	}
	if opts.Context != nil {
		cmd.context = deepCloneJsonMap(opts.Context)
		cmd.hasContext = true
	}
	trimmedMock := bytes.TrimSpace(opts.MockOutput)
	if opts.HasMock || len(trimmedMock) > 0 {
		if len(trimmedMock) == 0 {
			trimmedMock = json.RawMessage(`{}`)
		}
		cmd.mockOutput = cloneRawJSON(trimmedMock)
		cmd.mocked = true
	}

	s.notifyLocked()
	s.mu.Unlock()

	s.engine.updateInstanceStatus(context.Background(), s.state, model.WorkflowStatusCodes.RUNNING)
	w.resumeCh <- cmd

	if err := s.waitUntilPausedOrDone(ctx); err != nil {
		return s.Snapshot(), err
	}
	return s.Snapshot(), nil
}

// Continue resumes execution until the workflow reaches a configured breakpoint or finishes.
func (s *DebugSession) Continue(ctx context.Context) (*model.DebugSnapshot, error) {
	s.resetIdleTimer()

	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil, ErrDebugSessionFinished
	}
	if len(s.waiters) == 0 {
		s.mu.Unlock()
		return nil, ErrDebugSessionNotPaused
	}

	s.mode = debugModeContinue

	// Always advance past the currently active paused step, plus any other waiting steps not on a breakpoint.
	toResume := make([]*debugWaiter, 0, len(s.waiters))
	remaining := make([]*debugWaiter, 0, len(s.waiters))
	for i, w := range s.waiters {
		if i == 0 || !s.breakpoints[w.step.Id] {
			toResume = append(toResume, w)
			s.activeCount++
		} else {
			remaining = append(remaining, w)
		}
	}
	s.waiters = remaining
	s.notifyLocked()
	s.mu.Unlock()

	s.engine.updateInstanceStatus(context.Background(), s.state, model.WorkflowStatusCodes.RUNNING)
	for _, w := range toResume {
		w.resumeCh <- debugCommand{}
	}

	if err := s.waitUntilPausedOrDone(ctx); err != nil {
		return s.Snapshot(), err
	}
	return s.Snapshot(), nil
}

// SetBreakpoints replaces the session's active breakpoint step IDs and returns the updated snapshot.
func (s *DebugSession) SetBreakpoints(stepIDs []string) *model.DebugSnapshot {
	s.resetIdleTimer()
	bp := make(map[string]bool, len(stepIDs))
	for _, id := range stepIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			bp[trimmed] = true
		}
	}
	s.mu.Lock()
	s.breakpoints = bp
	s.mu.Unlock()
	return s.Snapshot()
}

// Stop aborts the debug session and waits briefly for the workflow instance to record its canceled status.
func (s *DebugSession) Stop() (*model.DebugSnapshot, error) {
	s.cancel()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-s.doneCh:
	case <-timer.C:
	}
	return s.Snapshot(), nil
}

// Snapshot returns a point-in-time model.DebugSnapshot of the debug session and its workflow instance.
func (s *DebugSession) Snapshot() *model.DebugSnapshot {
	s.mu.Lock()
	done := s.done
	active := s.activeCount
	waitingCount := len(s.waiters)
	bpList := make([]string, 0, len(s.breakpoints))
	for id := range s.breakpoints {
		bpList = append(bpList, id)
	}
	sort.Strings(bpList)

	var pausedCopy *model.DebugPausedStep
	if !done && active == 0 && waitingCount > 0 && s.waiters[0].paused != nil {
		pausedCopy = clonePausedStep(s.waiters[0].paused)
	}
	s.mu.Unlock()

	instSnapshot := s.state.snapshot()
	status := instSnapshot.Status
	if pausedCopy != nil && !done {
		status = model.WorkflowStatusCodes.PAUSED
	}

	return &model.DebugSnapshot{
		SessionId:    s.sessionID,
		WorkflowId:   s.workflowID,
		Status:       status,
		Breakpoints:  bpList,
		PausedStep:   pausedCopy,
		WaitingCount: waitingCount,
		Instance:     instSnapshot,
	}
}

func clonePausedStep(src *model.DebugPausedStep) *model.DebugPausedStep {
	if src == nil {
		return nil
	}
	return &model.DebugPausedStep{
		StepId:          src.StepId,
		StepName:        src.StepName,
		StepType:        src.StepType,
		Branch:          src.Branch,
		Task:            src.Task,
		Input:           cloneRawJSON(src.Input),
		WorkflowConfig:  deepCloneJsonMap(src.WorkflowConfig),
		StepConfig:      deepCloneJsonMap(src.StepConfig),
		MergedConfig:    deepCloneJsonMap(src.MergedConfig),
		ResolvedPreview: deepCloneJsonMap(src.ResolvedPreview),
		Context:         deepCloneJsonMap(src.Context),
	}
}

// StartDebug launches a workflow definition under interactive debugger control.
func (e *Engine) StartDebug(
	ctx context.Context,
	def *model.WorkflowDefinition,
	input json.RawMessage,
	opts ...DebugOption,
) (*DebugSession, error) {
	if err := e.ValidateDefinition(def); err != nil {
		return nil, err
	}

	cfg := debugOptions{
		idleTimeout:      defaultDebugIdleTimeout,
		pauseImmediately: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	runCtx, cancel := context.WithCancel(context.Background())
	inst := e.newInstance(def, input)
	if err := e.instances.SaveInstance(ctx, inst); err != nil {
		cancel()
		return nil, fmt.Errorf("persist initial debug workflow instance: %w", err)
	}

	gc := newGlobalContextFrom(def.Context)
	state := &runState{inst: inst, globalCtx: gc}
	session := newDebugSession(e, state, def.Id, cancel, cfg)
	state.debug = session

	e.registerActive(inst.Id, cancel)
	e.registerDebugSession(session)

	go func() {
		defer func() {
			session.markFinished()
			cancel()
			e.unregisterActive(inst.Id)
		}()
		_ = e.executeWithState(runCtx, def, state)
	}()

	if err := session.waitUntilPausedOrDone(ctx); err != nil {
		return session, err
	}
	return session, nil
}

// StartDebugByID loads a workflow definition by ID and starts an interactive debug session.
func (e *Engine) StartDebugByID(
	ctx context.Context,
	definitionID string,
	input json.RawMessage,
	opts ...DebugOption,
) (*DebugSession, error) {
	if e.definitions == nil {
		return nil, ErrNoDefinitionStore
	}
	def, err := e.definitions.GetDefinition(ctx, definitionID)
	if err != nil {
		return nil, err
	}
	return e.StartDebug(ctx, def, input, opts...)
}

// GetDebugSession returns an active or recently finished debug session by ID.
func (e *Engine) GetDebugSession(sessionID string) (*DebugSession, error) {
	e.debugMu.RLock()
	session, ok := e.debugSessions[sessionID]
	e.debugMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrDebugSessionNotFound, sessionID)
	}
	return session, nil
}

// ListDebugSessions returns snapshots of tracked debug sessions sorted newest first.
func (e *Engine) ListDebugSessions() []*model.DebugSnapshot {
	e.debugMu.RLock()
	sessions := make([]*DebugSession, 0, len(e.debugSessions))
	for _, s := range e.debugSessions {
		sessions = append(sessions, s)
	}
	e.debugMu.RUnlock()

	out := make([]*model.DebugSnapshot, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, s.Snapshot())
	}
	sort.Slice(out, func(i, j int) bool {
		var ti, tj entity.Timestamp
		if out[i].Instance != nil {
			ti = out[i].Instance.StartedOn
		}
		if out[j].Instance != nil {
			tj = out[j].Instance.StartedOn
		}
		return ti > tj
	})
	return out
}

// RemoveDebugSession aborts (if still running) and removes a tracked debug session.
func (e *Engine) RemoveDebugSession(sessionID string) (*model.DebugSnapshot, error) {
	e.debugMu.Lock()
	session, ok := e.debugSessions[sessionID]
	if ok {
		delete(e.debugSessions, sessionID)
	}
	e.debugMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrDebugSessionNotFound, sessionID)
	}
	return session.Stop()
}

// CancelAll cancels all active workflow runs, stops trigger listeners and scheduler, and closes debug sessions cleanly.
func (e *Engine) CancelAll() {
	e.StopScheduler()
	e.StopTriggerListener()

	e.activeMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(e.active))
	for _, cancel := range e.active {
		cancels = append(cancels, cancel)
	}
	e.activeMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}

	e.debugMu.Lock()
	sessions := make([]*DebugSession, 0, len(e.debugSessions))
	for _, s := range e.debugSessions {
		sessions = append(sessions, s)
	}
	e.debugMu.Unlock()
	for _, s := range sessions {
		_, _ = s.Stop()
	}
}

func (e *Engine) registerDebugSession(s *DebugSession) {
	e.debugMu.Lock()
	defer e.debugMu.Unlock()
	if e.debugSessions == nil {
		e.debugSessions = make(map[string]*DebugSession)
	}
	e.pruneFinishedDebugLocked()
	e.debugSessions[s.sessionID] = s
}

func (e *Engine) pruneFinishedDebugLocked() {
	cutoff := time.Now().Add(-defaultDebugIdleTimeout)
	type finishedItem struct {
		id string
		at time.Time
	}
	var finished []finishedItem
	for id, s := range e.debugSessions {
		s.mu.Lock()
		isDone := s.done
		at := s.finishedOn
		s.mu.Unlock()
		if !isDone {
			continue
		}
		if at.Before(cutoff) {
			delete(e.debugSessions, id)
		} else {
			finished = append(finished, finishedItem{id: id, at: at})
		}
	}
	if len(finished) <= maxFinishedDebugSessions {
		return
	}
	sort.Slice(finished, func(i, j int) bool {
		return finished[i].at.Before(finished[j].at)
	})
	excess := len(finished) - maxFinishedDebugSessions
	for i := 0; i < excess; i++ {
		delete(e.debugSessions, finished[i].id)
	}
}

// BuildStepResolvedPreview computes a preview of step configuration fields with runtime {{...}}
// placeholders resolved against the current input, GlobalContext, and Config (secrets are masked).
func BuildStepResolvedPreview(ctx context.Context, step model.StepDefinition, input json.RawMessage) entity.Json {
	ctx = withMaskedSecretResolver(ctx)
	preview := make(entity.Json)

	if step.HttpConfig != nil || step.Task == "http.request" {
		var hc model.HttpTaskConfig
		if step.HttpConfig != nil {
			hc = *step.HttpConfig
		} else {
			if ep, ok := GetConfigString(ctx, "endpoint"); ok {
				hc.Endpoint = ep
			} else if u, ok := GetConfigString(ctx, "url"); ok {
				hc.Endpoint = u
			}
			if m, ok := GetConfigString(ctx, "method"); ok {
				hc.Verb = m
			}
			if b, ok := GetConfigString(ctx, "body"); ok {
				hc.Body = b
			}
		}
		verb := strings.ToUpper(strings.TrimSpace(ResolvePlaceholders(ctx, input, hc.Verb)))
		if verb == "" {
			verb = model.HttpVerbs.GET
		}
		endpoint := strings.TrimSpace(ResolvePlaceholders(ctx, input, hc.Endpoint))
		body := ResolvePlaceholders(ctx, input, hc.Body)
		if body == "" && (verb == model.HttpVerbs.POST || verb == model.HttpVerbs.PUT) &&
			len(input) > 0 && !bytes.Equal(bytes.TrimSpace(input), nullJSON) {
			body = string(input)
		}
		headers := make(map[string]string, len(hc.Headers))
		for k, v := range hc.Headers {
			rk := strings.TrimSpace(ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				rv := ResolvePlaceholders(ctx, input, v)
				if isSensitiveHTTPHeader(rk) && strings.TrimSpace(rv) != "" {
					rv = "••••••••"
				}
				headers[rk] = rv
			}
		}
		preview["http"] = entity.Json{
			"verb":     verb,
			"endpoint": endpoint,
			"headers":  headers,
			"body":     body,
		}
	}

	if step.SmtpConfig != nil || step.Task == "smtp.send" {
		sc := model.SmtpTaskConfig{}
		if step.SmtpConfig != nil {
			sc = *step.SmtpConfig
		}
		resolveList := func(items []string) []string {
			out := make([]string, 0, len(items))
			for _, item := range items {
				resolved := strings.TrimSpace(ResolvePlaceholders(ctx, input, item))
				if resolved != "" {
					out = append(out, resolved)
				}
			}
			return out
		}
		passwordPreview := ""
		if strings.TrimSpace(sc.Password) != "" {
			passwordPreview = "••••••••"
		}
		port := sc.Port
		if port <= 0 {
			port = 587
		}
		contentType := ResolvePlaceholders(ctx, input, sc.ContentType)
		if strings.TrimSpace(contentType) == "" {
			contentType = "text/plain"
		}
		preview["smtp"] = entity.Json{
			"host":               ResolvePlaceholders(ctx, input, sc.Host),
			"port":               port,
			"user":               ResolvePlaceholders(ctx, input, sc.User),
			"password":           passwordPreview,
			"useTls":             sc.UseTLS,
			"insecureSkipVerify": sc.InsecureSkipVerify,
			"from":               ResolvePlaceholders(ctx, input, sc.From),
			"to":                 resolveList(sc.To),
			"cc":                 resolveList(sc.Cc),
			"bcc":                resolveList(sc.Bcc),
			"subject":            ResolvePlaceholders(ctx, input, sc.Subject),
			"body":               ResolvePlaceholders(ctx, input, sc.Body),
			"contentType":        contentType,
		}
	}

	if step.MessagingConfig != nil || step.Task == "mq.publish" {
		mc := model.MessagingTaskConfig{}
		if step.MessagingConfig != nil {
			mc = *step.MessagingConfig
		}
		pattern := strings.ToUpper(strings.TrimSpace(ResolvePlaceholders(ctx, input, mc.Pattern)))
		if pattern == "" {
			pattern = "PUBLISH"
		}
		headers := make(map[string]string, len(mc.Headers))
		for k, v := range mc.Headers {
			rk := strings.TrimSpace(ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				headers[rk] = ResolvePlaceholders(ctx, input, v)
			}
		}
		payload := ResolvePlaceholders(ctx, input, mc.Payload)
		if payload == "" && len(input) > 0 && !bytes.Equal(bytes.TrimSpace(input), nullJSON) {
			payload = string(input)
		}
		preview["messaging"] = entity.Json{
			"pattern":   pattern,
			"topic":     ResolvePlaceholders(ctx, input, mc.Topic),
			"opCode":    mc.OpCode,
			"addressee": ResolvePlaceholders(ctx, input, mc.Addressee),
			"sessionId": ResolvePlaceholders(ctx, input, mc.SessionId),
			"headers":   headers,
			"payload":   payload,
		}
	}

	if step.DbConfig != nil || step.Task == "db.query" {
		dc := model.DbTaskConfig{}
		if step.DbConfig != nil {
			dc = *step.DbConfig
		}
		op := strings.ToUpper(strings.TrimSpace(ResolvePlaceholders(ctx, input, dc.Operation)))
		if op == "" {
			op = "QUERY"
		}
		resolvedParams := make([]any, 0, len(dc.Params))
		for _, p := range dc.Params {
			resolvedParams = append(resolvedParams, ResolveValuePlaceholders(ctx, input, p))
		}
		preview["database"] = entity.Json{
			"operation": op,
			"query":     ResolvePlaceholders(ctx, input, dc.Query),
			"params":    resolvedParams,
			"singleRow": dc.SingleRow,
		}
	}

	if step.CacheConfig != nil || step.Task == "cache.op" {
		cc := model.CacheTaskConfig{}
		if step.CacheConfig != nil {
			cc = *step.CacheConfig
		}
		op := strings.ToUpper(strings.TrimSpace(ResolvePlaceholders(ctx, input, cc.Operation)))
		if op == "" {
			op = "GET"
		}
		preview["cache"] = entity.Json{
			"operation":  op,
			"key":        ResolvePlaceholders(ctx, input, cc.Key),
			"field":      ResolvePlaceholders(ctx, input, cc.Field),
			"value":      ResolvePlaceholders(ctx, input, cc.Value),
			"ttlSec":     cc.TTLSec,
			"failOnMiss": cc.FailOnMiss,
		}
	}

	if step.AiConfig != nil || step.Task == "ai.prompt" {
		ac := model.AiTaskConfig{}
		if step.AiConfig != nil {
			ac = *step.AiConfig
		}
		provider := strings.ToLower(strings.TrimSpace(ResolvePlaceholders(ctx, input, ac.Provider)))
		if provider == "" {
			provider = "openai"
		}
		apiKeyPreview := ""
		if strings.TrimSpace(ac.ApiKey) != "" {
			apiKeyPreview = "••••••••"
		}
		preview["ai"] = entity.Json{
			"provider":     provider,
			"endpoint":     ResolvePlaceholders(ctx, input, ac.Endpoint),
			"apiKey":       apiKeyPreview,
			"model":        ResolvePlaceholders(ctx, input, ac.Model),
			"systemPrompt": ResolvePlaceholders(ctx, input, ac.SystemPrompt),
			"userPrompt":   ResolvePlaceholders(ctx, input, ac.UserPrompt),
			"temperature":  ac.Temperature,
			"maxTokens":    ac.MaxTokens,
			"jsonResponse": ac.JsonResponse,
		}
	}

	if len(step.Config) > 0 {
		resolvedCfg := ResolveValuePlaceholders(ctx, input, step.Config)
		if m, ok := resolvedCfg.(map[string]any); ok {
			preview["config"] = RedactSensitiveMap(entity.Json(m))
		}
	}

	if len(step.SetContext) > 0 {
		preview["setContext"] = deepCloneJsonMap(step.SetContext)
	}

	if len(preview) == 0 {
		return nil
	}
	return preview
}

// BuildStepVariablesSnapshot captures workflowConfig, stepConfig, mergedConfig, and resolvedPreview
// for storage on a StepInstance during normal or debug runs.
func BuildStepVariablesSnapshot(
	ctx context.Context,
	wfConfig map[string]string,
	step model.StepDefinition,
	input json.RawMessage,
) entity.Json {
	out := make(entity.Json)
	if len(wfConfig) > 0 {
		out["workflowConfig"] = RedactSensitiveMap(stringMapToJson(wfConfig))
	}
	if len(step.Config) > 0 {
		out["stepConfig"] = RedactSensitiveMap(step.Config)
	}
	if merged := ConfigFromContext(ctx); len(merged) > 0 {
		out["mergedConfig"] = RedactSensitiveMap(merged)
	}
	if preview := BuildStepResolvedPreview(ctx, step, input); len(preview) > 0 {
		out["resolvedPreview"] = preview
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stringMapToJson(m map[string]string) entity.Json {
	if len(m) == 0 {
		return nil
	}
	out := make(entity.Json, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func isSensitiveHTTPHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key", "x-auth-token":
		return true
	default:
		return false
	}
}

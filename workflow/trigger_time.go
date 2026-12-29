package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/logger"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// CronSchedule represents a compiled 5-field cron expression (minute hour dom month dow).
type CronSchedule struct {
	expr    string
	minutes [60]bool
	hours   [24]bool
	dom     [32]bool
	months  [13]bool
	dow     [7]bool
	domWild bool
	dowWild bool
}

// ParseCronSchedule parses a standard 5-field cron expression (minute hour day-of-month month day-of-week)
// or predefined descriptor (@yearly, @annually, @monthly, @weekly, @daily, @midnight, @hourly).
func ParseCronSchedule(expr string) (*CronSchedule, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return nil, fmt.Errorf("cron expression is empty")
	}

	switch strings.ToLower(trimmed) {
	case "@yearly", "@annually":
		trimmed = "0 0 1 1 *"
	case "@monthly":
		trimmed = "0 0 1 * *"
	case "@weekly":
		trimmed = "0 0 * * 0"
	case "@daily", "@midnight":
		trimmed = "0 0 * * *"
	case "@hourly":
		trimmed = "0 * * * *"
	}

	fields := strings.Fields(trimmed)
	if len(fields) != 5 {
		return nil, fmt.Errorf("expected 5 cron fields (minute hour dom month dow), got %d", len(fields))
	}

	sched := &CronSchedule{
		expr:    expr,
		domWild: fields[2] == "*",
		dowWild: fields[4] == "*",
	}

	if err := parseCronFieldInto(fields[0], 0, 59, nil, sched.minutes[:]); err != nil {
		return nil, fmt.Errorf("minute field %q: %w", fields[0], err)
	}
	if err := parseCronFieldInto(fields[1], 0, 23, nil, sched.hours[:]); err != nil {
		return nil, fmt.Errorf("hour field %q: %w", fields[1], err)
	}
	if err := parseCronFieldInto(fields[2], 1, 31, nil, sched.dom[:]); err != nil {
		return nil, fmt.Errorf("day-of-month field %q: %w", fields[2], err)
	}
	if err := parseCronFieldInto(fields[3], 1, 12, monthAliases, sched.months[:]); err != nil {
		return nil, fmt.Errorf("month field %q: %w", fields[3], err)
	}

	var dowBits [8]bool
	if err := parseCronFieldInto(fields[4], 0, 7, dowAliases, dowBits[:]); err != nil {
		return nil, fmt.Errorf("day-of-week field %q: %w", fields[4], err)
	}
	for i := 0; i < 7; i++ {
		sched.dow[i] = dowBits[i]
	}
	if dowBits[7] {
		sched.dow[0] = true
	}

	return sched, nil
}

// Matches reports whether t (truncated to its minute in t's Location) matches the cron schedule.
func (c *CronSchedule) Matches(t time.Time) bool {
	if c == nil {
		return false
	}
	if !c.minutes[t.Minute()] || !c.hours[t.Hour()] || !c.months[int(t.Month())] {
		return false
	}
	domMatch := c.dom[t.Day()]
	dowMatch := c.dow[int(t.Weekday())]

	switch {
	case c.domWild && c.dowWild:
		return true
	case !c.domWild && c.dowWild:
		return domMatch
	case c.domWild && !c.dowWild:
		return dowMatch
	default:
		return domMatch || dowMatch
	}
}

// Next returns the next time strictly after after's minute boundary that matches the schedule,
// or the zero time if no match exists within 5 years.
func (c *CronSchedule) Next(after time.Time) time.Time {
	if c == nil {
		return time.Time{}
	}
	candidate := after.Truncate(time.Minute).Add(time.Minute)
	limit := candidate.Add(5 * 366 * 24 * time.Hour)
	for !candidate.After(limit) {
		if !c.months[int(candidate.Month())] {
			candidate = time.Date(candidate.Year(), candidate.Month()+1, 1, 0, 0, 0, 0, candidate.Location())
			continue
		}
		if !c.matchesDay(candidate) {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day()+1, 0, 0, 0, 0, candidate.Location())
			continue
		}
		if !c.hours[candidate.Hour()] {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day(), candidate.Hour()+1, 0, 0, 0, candidate.Location())
			continue
		}
		if !c.minutes[candidate.Minute()] {
			candidate = candidate.Add(time.Minute)
			continue
		}
		return candidate
	}
	return time.Time{}
}

func (c *CronSchedule) matchesDay(t time.Time) bool {
	domMatch := c.dom[t.Day()]
	dowMatch := c.dow[int(t.Weekday())]
	switch {
	case c.domWild && c.dowWild:
		return true
	case !c.domWild && c.dowWild:
		return domMatch
	case c.domWild && !c.dowWild:
		return dowMatch
	default:
		return domMatch || dowMatch
	}
}

var monthAliases = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

var dowAliases = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

func parseCronFieldInto(field string, minVal, maxVal int, aliases map[string]int, out []bool) error {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty list element")
		}

		rangeExpr := part
		step := 1
		if slashIdx := strings.Index(part, "/"); slashIdx >= 0 {
			rangeExpr = strings.TrimSpace(part[:slashIdx])
			stepStr := strings.TrimSpace(part[slashIdx+1:])
			parsedStep, err := strconv.Atoi(stepStr)
			if err != nil || parsedStep < 1 {
				return fmt.Errorf("invalid step %q", stepStr)
			}
			step = parsedStep
		}

		var startVal, endVal int
		if rangeExpr == "*" {
			startVal = minVal
			endVal = maxVal
		} else if dashIdx := strings.Index(rangeExpr, "-"); dashIdx >= 0 {
			s, err := parseCronAtom(rangeExpr[:dashIdx], minVal, maxVal, aliases)
			if err != nil {
				return err
			}
			e, err := parseCronAtom(rangeExpr[dashIdx+1:], minVal, maxVal, aliases)
			if err != nil {
				return err
			}
			if s > e {
				return fmt.Errorf("range start %d exceeds end %d", s, e)
			}
			startVal = s
			endVal = e
		} else {
			v, err := parseCronAtom(rangeExpr, minVal, maxVal, aliases)
			if err != nil {
				return err
			}
			startVal = v
			if strings.Contains(part, "/") {
				endVal = maxVal
			} else {
				endVal = v
			}
		}

		for v := startVal; v <= endVal; v += step {
			out[v] = true
		}
	}
	return nil
}

func parseCronAtom(raw string, minVal, maxVal int, aliases map[string]int) (int, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return 0, fmt.Errorf("empty value")
	}
	if aliases != nil {
		if v, ok := aliases[trimmed]; ok {
			return v, nil
		}
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil || v < minVal || v > maxVal {
		return 0, fmt.Errorf("value %q out of range [%d..%d]", raw, minVal, maxVal)
	}
	return v, nil
}

// WithDataCache injects an optional yaaf-common database.IDataCache used by the built-in TIME
// scheduler to deduplicate scheduled fires across multiple Engine instances.
func WithDataCache(cache database.IDataCache) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(cache) {
			e.cache = cache
		}
	}
}

// WithSchedulerTick overrides the polling tick interval of the built-in TIME scheduler (default 1s).
func WithSchedulerTick(interval time.Duration) EngineOption {
	return func(e *Engine) {
		if interval > 0 {
			e.schedTick = interval
		}
	}
}

// WithSchedulerClock injects a custom clock function for the built-in TIME scheduler (useful in tests).
func WithSchedulerClock(nowFn func() time.Time) EngineOption {
	return func(e *Engine) {
		if nowFn != nil {
			e.schedClock = nowFn
		}
	}
}

type scheduleRuntimeState struct {
	fingerprint         string
	loc                 *time.Location
	sched               *CronSchedule
	lastFiredMinuteUnix int64
	nextIntervalAt      time.Time
}

func (e *Engine) now() time.Time {
	if e.schedClock != nil {
		return e.schedClock()
	}
	return time.Now()
}

// StartScheduler starts the background goroutine that evaluates TIME-triggered workflows
// (both cron and interval modes) and launches due workflows automatically.
func (e *Engine) StartScheduler(ctx context.Context) error {
	if e.definitions == nil {
		return ErrNoDefinitionStore
	}

	e.schedMu.Lock()
	if e.schedCancel != nil {
		e.schedMu.Unlock()
		return nil
	}
	tick := e.schedTick
	if tick <= 0 {
		tick = time.Second
	}
	loopCtx, cancel := context.WithCancel(ctx)
	e.schedCancel = cancel
	if e.schedStates == nil {
		e.schedStates = make(map[string]*scheduleRuntimeState)
	}
	// Establish baseline state for existing schedules before starting the ticker loop.
	e.evaluateSchedulesLocked(loopCtx, true)
	e.schedWG.Add(1)
	e.schedMu.Unlock()

	go func() {
		defer e.schedWG.Done()
		ticker := time.NewTicker(tick)
		defer ticker.Stop()

		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				e.EvaluateSchedulesNow(loopCtx)
			}
		}
	}()

	logger.Info("Built-in TIME workflow scheduler started (tick=%s)", tick.String())
	return nil
}

// StopScheduler stops the built-in TIME scheduler and waits for its worker goroutine to exit.
func (e *Engine) StopScheduler() {
	e.schedMu.Lock()
	cancel := e.schedCancel
	if cancel == nil {
		e.schedMu.Unlock()
		return
	}
	e.schedCancel = nil
	e.schedStates = make(map[string]*scheduleRuntimeState)
	e.schedMu.Unlock()

	cancel()
	e.schedWG.Wait()
}

// EvaluateSchedulesNow runs a single scheduler evaluation pass using the Engine's clock.
func (e *Engine) EvaluateSchedulesNow(ctx context.Context) {
	e.schedMu.Lock()
	defer e.schedMu.Unlock()
	if e.schedCancel == nil && ctx.Err() != nil {
		return
	}
	if e.schedStates == nil {
		e.schedStates = make(map[string]*scheduleRuntimeState)
	}
	e.evaluateSchedulesLocked(ctx, false)
}

func (e *Engine) evaluateSchedulesLocked(ctx context.Context, seedOnly bool) {
	if e.definitions == nil || ctx.Err() != nil {
		return
	}
	defs, err := e.definitions.ListDefinitions(ctx)
	if err != nil {
		logger.Warn("scheduler failed to list workflow definitions: %s", err.Error())
		return
	}

	now := e.now()
	activeIDs := make(map[string]struct{}, len(defs))

	for _, def := range defs {
		initStep, isTime := findInitialTimeStep(def)
		if !isTime {
			continue
		}
		if !configBoolValue(initStep.Config, "enabled", true) {
			delete(e.schedStates, def.Id)
			continue
		}

		mode, cronExpr, intervalSec, ok := readTimeStepRawConfig(initStep.Config)
		if !ok {
			logger.Warn("skipping TIME trigger on workflow %q: invalid schedule configuration", def.Id)
			continue
		}

		activeIDs[def.Id] = struct{}{}
		fingerprint := fmt.Sprintf("%s|%s|%d|%s", mode, cronExpr, intervalSec, tzNameFromConfig(initStep.Config))
		st, exists := e.schedStates[def.Id]
		if !exists || st.fingerprint != fingerprint {
			loc, sched, err := compileTimeStepSchedule(mode, cronExpr, tzNameFromConfig(initStep.Config))
			if err != nil {
				logger.Warn("skipping TIME trigger on workflow %q: invalid schedule configuration: %s", def.Id, err.Error())
				delete(activeIDs, def.Id)
				continue
			}
			e.schedStates[def.Id] = &scheduleRuntimeState{
				fingerprint:         fingerprint,
				loc:                 loc,
				sched:               sched,
				lastFiredMinuteUnix: now.In(loc).Truncate(time.Minute).Unix(),
				nextIntervalAt:      now.Add(time.Duration(intervalSec) * time.Second),
			}
			continue
		}
		if seedOnly {
			continue
		}

		switch mode {
		case "cron":
			curMin := now.In(st.loc).Truncate(time.Minute)
			curUnix := curMin.Unix()
			if curUnix <= st.lastFiredMinuteUnix {
				continue
			}
			st.lastFiredMinuteUnix = curUnix

			if st.sched == nil || !st.sched.Matches(curMin) {
				continue
			}
			slotKey := fmt.Sprintf("wf:sched:%s:cron:%d", def.Id, curUnix)
			if !e.acquireScheduleSlot(ctx, slotKey, 2*time.Minute) {
				continue
			}

			meta := entity.Json{
				"triggerType":      "TIME",
				"scheduleMode":     "cron",
				"cron":             cronExpr,
				"timezone":         st.loc.String(),
				"scheduledAt":      curMin.Format(time.RFC3339),
				"triggerTimestamp": now.UnixMilli(),
			}
			e.dispatchScheduledWorkflow(ctx, def, initStep, meta)

		case "interval":
			if now.Before(st.nextIntervalAt) {
				continue
			}
			stepDur := time.Duration(intervalSec) * time.Second
			slotIdx := now.Unix() / int64(intervalSec)
			st.nextIntervalAt = now.Add(stepDur)

			slotKey := fmt.Sprintf("wf:sched:%s:interval:%d:%d", def.Id, intervalSec, slotIdx)
			if !e.acquireScheduleSlot(ctx, slotKey, stepDur) {
				continue
			}

			meta := entity.Json{
				"triggerType":      "TIME",
				"scheduleMode":     "interval",
				"intervalSec":      intervalSec,
				"timezone":         st.loc.String(),
				"scheduledAt":      now.In(st.loc).Format(time.RFC3339),
				"triggerTimestamp": now.UnixMilli(),
			}
			e.dispatchScheduledWorkflow(ctx, def, initStep, meta)
		}
	}

	for id := range e.schedStates {
		if _, keep := activeIDs[id]; !keep {
			delete(e.schedStates, id)
		}
	}
}

func (e *Engine) acquireScheduleSlot(ctx context.Context, slotKey string, ttl time.Duration) bool {
	if e.cache == nil {
		return true
	}
	if ttl <= 0 {
		ttl = time.Minute
	}
	ok, err := e.cache.SetRawNX(ctx, slotKey, []byte("1"), ttl)
	if err != nil {
		// Fail open on transient cache error so schedules still run locally.
		logger.Warn("scheduler cache lock failed for %s: %s", slotKey, err.Error())
		return true
	}
	return ok
}

func (e *Engine) dispatchScheduledWorkflow(ctx context.Context, def *model.WorkflowDefinition, initStep model.StepDefinition, meta entity.Json) {
	input := resolveTimeTriggerInput(initStep.Config)
	instID, err := e.startWithContext(ctx, def, input, meta)
	if err != nil {
		logger.Warn("scheduler failed to start workflow %q: %s", def.Id, err.Error())
		return
	}
	logger.Info("scheduled workflow started: workflow=%s instance=%s mode=%v at=%v",
		def.Id, instID, meta["scheduleMode"], meta["scheduledAt"])
}

func findInitialTimeStep(def *model.WorkflowDefinition) (model.StepDefinition, bool) {
	if def == nil {
		return model.StepDefinition{}, false
	}
	for _, s := range def.Steps {
		if s.Type == model.StepTypeCodes.INITIAL && s.Trigger == model.TriggerTypeCodes.TIME {
			return s, true
		}
	}
	return model.StepDefinition{}, false
}

func tzNameFromConfig(cfg entity.Json) string {
	tzName := configStringValue(cfg, "timezone")
	if tzName == "" {
		return "UTC"
	}
	return tzName
}

func readTimeStepRawConfig(cfg entity.Json) (mode, cronExpr string, intervalSec int, ok bool) {
	mode = strings.ToLower(configStringValue(cfg, "scheduleMode"))
	if mode == "" {
		mode = "cron"
	}
	switch mode {
	case "cron":
		cronExpr = configStringValue(cfg, "cron")
		if cronExpr == "" {
			cronExpr = "0 9 * * 1-5"
		}
		return "cron", cronExpr, 0, true
	case "interval":
		intervalSec = configIntValue(cfg, "intervalSec", 3600)
		if intervalSec < 1 {
			return "", "", 0, false
		}
		return "interval", "", intervalSec, true
	default:
		return "", "", 0, false
	}
}

func compileTimeStepSchedule(mode, cronExpr, tzName string) (*time.Location, *CronSchedule, error) {
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return nil, nil, err
	}
	if mode == "cron" {
		sched, err := ParseCronSchedule(cronExpr)
		if err != nil {
			return nil, nil, err
		}
		return loc, sched, nil
	}
	return loc, nil, nil
}

func resolveTimeTriggerInput(cfg entity.Json) json.RawMessage {
	if cfg == nil {
		return json.RawMessage(`{}`)
	}
	for _, key := range []string{"input", "sampleInput"} {
		v, exists := cfg[key]
		if !exists || v == nil {
			continue
		}
		switch raw := v.(type) {
		case string:
			trimmed := strings.TrimSpace(raw)
			if trimmed != "" && json.Valid([]byte(trimmed)) {
				return json.RawMessage(trimmed)
			}
		case json.RawMessage:
			if len(raw) > 0 && json.Valid(raw) {
				return cloneRawJSON(raw)
			}
		default:
			if encoded, err := json.Marshal(raw); err == nil && len(encoded) > 0 && string(encoded) != "null" {
				return encoded
			}
		}
	}
	return json.RawMessage(`{}`)
}

func configBoolValue(cfg entity.Json, key string, fallback bool) bool {
	if cfg == nil {
		return fallback
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return fallback
	}
	switch typed := v.(type) {
	case bool:
		return typed
	case string:
		lower := strings.ToLower(strings.TrimSpace(typed))
		if lower == "true" || lower == "1" {
			return true
		}
		if lower == "false" || lower == "0" {
			return false
		}
	}
	return fallback
}

func configIntValue(cfg entity.Json, key string, fallback int) int {
	if cfg == nil {
		return fallback
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return fallback
	}
	switch typed := v.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return int(n)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return n
		}
	}
	return fallback
}

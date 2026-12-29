package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/logger"
	"github.com/go-yaaf/yaaf-common/messaging"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// WithMessageBus injects a yaaf-common messaging.IMessageBus so the Engine can
// subscribe to entity mutation events (ENTITY-{table}-{key}) and auto-trigger workflows.
func WithMessageBus(bus messaging.IMessageBus) EngineOption {
	return func(e *Engine) {
		if isConcreteNonNil(bus) {
			e.bus = bus
		}
	}
}

// WithTriggerShardKey sets a default sharding key for exact-topic ENTITY_CHANGE subscriptions
// when using an in-memory message bus without wildcard topic matching.
func WithTriggerShardKey(shardKey string) EngineOption {
	return func(e *Engine) {
		e.triggerShardKey = strings.TrimSpace(shardKey)
	}
}

// PublishEntityChange publishes an entity mutation message in the exact format emitted by
// yaaf-common-postgresql's publishChange:
//   - Topic:     ENTITY-{table}-{key}
//   - OpCode:    entity.EntityAction (1=Add, 2=Update, 3=Delete)
//   - Addressee: unqualified Go struct type name (e.g. "Order")
//   - SessionId: entity.ID()
//   - Payload:   the entity itself
func PublishEntityChange(ctx context.Context, bus messaging.IMessageBus, action entity.EntityAction, ent entity.Entity) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if bus == nil {
		return fmt.Errorf("workflow: message bus cannot be nil")
	}
	if ent == nil {
		return fmt.Errorf("workflow: entity cannot be nil")
	}

	topic := fmt.Sprintf("%s-%s-%s", messaging.EntityMessageTopic, ent.TABLE(), ent.KEY())
	addressee := reflect.TypeOf(ent).String()
	if idx := strings.LastIndex(addressee, "."); idx >= 0 {
		addressee = addressee[idx+1:]
	}
	addressee = strings.TrimPrefix(addressee, "*")

	msg := messaging.EntityMessage{
		BaseMessage: messaging.BaseMessage{
			MsgTopic:     topic,
			MsgOpCode:    int(action),
			MsgAddressee: addressee,
			MsgSessionId: ent.ID(),
		},
		MsgPayload: ent,
	}
	return bus.Publish(ctx, &msg)
}

func (e *Engine) isTriggerListenerRunning() bool {
	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()
	return e.triggerRunning
}

// StartTriggerListener subscribes to entity mutation messages on the Engine's IMessageBus
// and dispatches matching ENTITY_CHANGE workflows asynchronously.
func (e *Engine) StartTriggerListener(ctx context.Context) error {
	if e.bus == nil || e.definitions == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()

	if e.triggerCtx == nil || e.triggerCtx.Err() != nil {
		e.triggerCtx, e.triggerCancel = context.WithCancel(ctx)
	}
	e.triggerRunning = true

	if _, isInMemory := e.bus.(*messaging.InMemoryMessageBus); !isInMemory {
		pattern := messaging.EntityMessageTopic + "-*"
		if _, exists := e.triggerSubIDs[pattern]; !exists {
			subID, err := e.bus.Subscribe(e.triggerCtx, "wf-entity-change-listener", messaging.NewEntityMessage, e.handleEntityChangeMessage, pattern)
			if err != nil {
				e.triggerRunning = false
				if e.triggerCancel != nil {
					e.triggerCancel()
					e.triggerCancel = nil
					e.triggerCtx = nil
				}
				return fmt.Errorf("workflow: subscribe entity change pattern %q: %w", pattern, err)
			}
			e.triggerSubIDs[pattern] = subID
		}
		logger.Info("Entity change trigger listener active (pattern=%s)", pattern)
		return nil
	}

	return e.syncInMemoryEntityTopicsLocked(ctx)
}

// SyncEntityChangeTriggers ensures exact-topic subscriptions on an InMemoryMessageBus
// cover all stored workflow definitions that have an INITIAL ENTITY_CHANGE trigger.
func (e *Engine) SyncEntityChangeTriggers(ctx context.Context) error {
	if e.bus == nil || e.definitions == nil {
		return nil
	}

	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()

	if !e.triggerRunning {
		return nil
	}
	if _, isInMemory := e.bus.(*messaging.InMemoryMessageBus); isInMemory {
		return e.syncInMemoryEntityTopicsLocked(ctx)
	}
	return nil
}

// StopTriggerListener unsubscribes all active entity change message bus subscriptions.
func (e *Engine) StopTriggerListener() {
	if e.bus == nil {
		return
	}

	e.triggerMu.Lock()
	if !e.triggerRunning {
		e.triggerMu.Unlock()
		return
	}
	subs := make(map[string]string, len(e.triggerSubIDs))
	for k, v := range e.triggerSubIDs {
		subs[k] = v
	}
	e.triggerSubIDs = make(map[string]string)
	e.triggerRunning = false
	cancel := e.triggerCancel
	e.triggerCancel = nil
	e.triggerCtx = nil
	e.triggerMu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, subID := range subs {
		e.bus.Unsubscribe(context.Background(), subID)
	}
}

func (e *Engine) syncInMemoryEntityTopicsLocked(ctx context.Context) error {
	defs, err := e.definitions.ListDefinitions(ctx)
	if err != nil {
		return fmt.Errorf("workflow: list definitions for trigger sync: %w", err)
	}

	subCtx := e.triggerCtx
	if subCtx == nil {
		subCtx = ctx
	}

	topics := make(map[string]struct{})
	for _, def := range defs {
		initStep, ok := findInitialChangeStep(def)
		if !ok {
			continue
		}
		for _, topic := range buildCandidateEntityTopics(initStep.Config, e.triggerShardKey) {
			topics[topic] = struct{}{}
		}
	}

	for topic := range topics {
		if _, exists := e.triggerSubIDs[topic]; exists {
			continue
		}
		subID, err := e.bus.Subscribe(subCtx, "wf-entity-change:"+topic, messaging.NewEntityMessage, e.handleEntityChangeMessage, topic)
		if err != nil {
			return fmt.Errorf("workflow: subscribe entity topic %q: %w", topic, err)
		}
		e.triggerSubIDs[topic] = subID
		logger.Debug("Subscribed in-memory entity change trigger topic=%s", topic)
	}
	return nil
}

func buildCandidateEntityTopics(cfg entity.Json, defaultShardKey string) []string {
	entityName := configStringValue(cfg, "entityName")
	tableName := configStringValue(cfg, "table")
	shardKey := configStringValue(cfg, "shardKey")

	tableSet := make(map[string]struct{})
	addTable := func(t string) {
		t = strings.TrimSpace(t)
		if t != "" {
			tableSet[t] = struct{}{}
		}
	}
	if tableName != "" {
		addTable(tableName)
		addTable(strings.ToLower(tableName))
	}
	if entityName != "" {
		addTable(entityName)
		lower := strings.ToLower(entityName)
		addTable(lower)
		if !strings.HasSuffix(lower, "s") {
			addTable(lower + "s")
		}
	}

	keySet := make(map[string]struct{})
	if shardKey != "" && shardKey != "*" {
		keySet[shardKey] = struct{}{}
	} else {
		keySet[""] = struct{}{}
		if defaultShardKey != "" {
			keySet[defaultShardKey] = struct{}{}
		}
	}

	out := make([]string, 0, len(tableSet)*len(keySet))
	for tbl := range tableSet {
		for key := range keySet {
			out = append(out, fmt.Sprintf("%s-%s-%s", messaging.EntityMessageTopic, tbl, key))
		}
	}
	return out
}

func (e *Engine) handleEntityChangeMessage(msg messaging.IMessage) bool {
	if msg == nil || e.definitions == nil {
		return true
	}

	prefix := messaging.EntityMessageTopic + "-"
	if !strings.HasPrefix(msg.Topic(), prefix) {
		return true
	}
	rest := strings.TrimPrefix(msg.Topic(), prefix)
	rawTable, rawKey := splitTopicTableAndKey(rest)

	// Guard against recursive self-triggering from workflow instance persistence.
	if strings.EqualFold(rawTable, "wf_inst") || strings.EqualFold(strings.TrimSpace(msg.Addressee()), "WorkflowInstance") {
		return true
	}

	actionName, ok := entityActionName(msg.OpCode())
	if !ok {
		return true
	}

	payloadJSON := encodeTriggerPayload(msg.Payload())

	ctx := context.Background()
	defs, err := e.definitions.ListDefinitions(ctx)
	if err != nil {
		logger.Warn("entity change trigger failed to list definitions: %s", err.Error())
		return true
	}

	for _, def := range defs {
		initStep, isChange := findInitialChangeStep(def)
		if !isChange {
			continue
		}

		matchedTable, matchedKey, matched := matchEntityTriggerStep(initStep, rest, rawTable, rawKey, msg.Addressee())
		if !matched {
			continue
		}
		if !matchTriggerEvents(initStep.Config, actionName) {
			continue
		}

		triggerMeta := entity.Json{
			"triggerType":     "ENTITY_CHANGE",
			"triggerAction":   actionName,
			"triggerOpCode":   msg.OpCode(),
			"triggerEntity":   msg.Addressee(),
			"triggerTable":    matchedTable,
			"triggerEntityId": msg.SessionId(),
			"triggerShardKey": matchedKey,
			"triggerTopic":    msg.Topic(),
		}

		filterExpr := configStringValue(initStep.Config, "filter")
		if filterExpr != "" {
			if !e.evaluateTriggerFilter(ctx, def, initStep, triggerMeta, filterExpr, payloadJSON) {
				continue
			}
		}

		instID, startErr := e.startWithContext(ctx, def, cloneRawJSON(payloadJSON), triggerMeta)
		if startErr != nil {
			logger.Warn("failed to start workflow %q on entity change (%s %s): %s",
				def.Id, actionName, msg.Topic(), startErr.Error())
			continue
		}
		logger.Info("triggered workflow=%s instance=%s action=%s topic=%s entityId=%s",
			def.Id, instID, actionName, msg.Topic(), msg.SessionId())
	}

	return true
}

func (e *Engine) evaluateTriggerFilter(
	ctx context.Context,
	def *model.WorkflowDefinition,
	initStep model.StepDefinition,
	triggerMeta entity.Json,
	filterExpr string,
	payloadJSON json.RawMessage,
) bool {
	mergedCtx := make(entity.Json, len(def.Context)+len(triggerMeta))
	for k, v := range def.Context {
		mergedCtx[k] = v
	}
	for k, v := range triggerMeta {
		mergedCtx[k] = v
	}
	gc := newGlobalContextFrom(mergedCtx)
	evalCtx := withStepConfig(withGlobalContext(ctx, gc), tuplesToConfigMap(def.Config), initStep.Config)

	ok, err := EvaluateCondition(evalCtx, e.registry, filterExpr, payloadJSON)
	if err != nil {
		logger.Debug("entity change filter %q on workflow %q evaluated with error: %s", filterExpr, def.Id, err.Error())
		return false
	}
	return ok
}

func findInitialChangeStep(def *model.WorkflowDefinition) (model.StepDefinition, bool) {
	if def == nil {
		return model.StepDefinition{}, false
	}
	for _, s := range def.Steps {
		if s.Type == model.StepTypeCodes.INITIAL && s.Trigger == model.TriggerTypeCodes.ENTITY_CHANGE {
			return s, true
		}
	}
	return model.StepDefinition{}, false
}

func splitTopicTableAndKey(rest string) (string, string) {
	if strings.HasSuffix(rest, "-") {
		return rest[:len(rest)-1], ""
	}
	if idx := strings.Index(rest, "-"); idx >= 0 {
		return rest[:idx], rest[idx+1:]
	}
	return rest, ""
}

func matchTopicTableAndKey(rest, candidateTable string) (string, string, bool) {
	prefix := strings.ToLower(candidateTable) + "-"
	if strings.HasPrefix(strings.ToLower(rest), prefix) {
		return rest[:len(candidateTable)], rest[len(candidateTable)+1:], true
	}
	return "", "", false
}

func matchEntityTriggerStep(step model.StepDefinition, rest, rawTable, rawKey, addressee string) (string, string, bool) {
	cfgEntity := configStringValue(step.Config, "entityName")
	cfgTable := configStringValue(step.Config, "table")
	cfgShard := configStringValue(step.Config, "shardKey")

	if cfgEntity == "" && cfgTable == "" {
		return "", "", false
	}

	var matchedTable, matchedKey string
	var matched bool

	if cfgTable != "" {
		matchedTable, matchedKey, matched = matchTopicTableAndKey(rest, cfgTable)
		if !matched {
			return "", "", false
		}
		if cfgEntity != "" && addressee != "" && !strings.EqualFold(cfgEntity, addressee) && !strings.EqualFold(cfgEntity, matchedTable) {
			return "", "", false
		}
	} else {
		switch {
		case addressee != "" && strings.EqualFold(cfgEntity, addressee):
			matchedTable, matchedKey, matched = rawTable, rawKey, true
		default:
			if t, k, ok := matchTopicTableAndKey(rest, cfgEntity); ok {
				matchedTable, matchedKey, matched = t, k, true
			} else if !strings.HasSuffix(strings.ToLower(cfgEntity), "s") {
				if t, k, ok := matchTopicTableAndKey(rest, cfgEntity+"s"); ok {
					matchedTable, matchedKey, matched = t, k, true
				}
			}
		}
	}

	if !matched {
		return "", "", false
	}
	if cfgShard != "" && cfgShard != "*" && cfgShard != matchedKey {
		return "", "", false
	}
	return matchedTable, matchedKey, true
}

func matchTriggerEvents(cfg entity.Json, actionName string) bool {
	if cfg == nil {
		return actionName == "create" || actionName == "update"
	}
	rawEvents, exists := cfg["events"]
	if !exists || rawEvents == nil {
		return actionName == "create" || actionName == "update"
	}

	switch typed := rawEvents.(type) {
	case []string:
		if len(typed) == 0 {
			return false
		}
		for _, item := range typed {
			if normalizeTriggerEventName(item) == actionName {
				return true
			}
		}
	case []any:
		if len(typed) == 0 {
			return false
		}
		for _, item := range typed {
			if s, ok := item.(string); ok && normalizeTriggerEventName(s) == actionName {
				return true
			}
		}
	case string:
		for _, part := range strings.Split(typed, ",") {
			if normalizeTriggerEventName(part) == actionName {
				return true
			}
		}
	}
	return false
}

func normalizeTriggerEventName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "create", "add", "insert", "1":
		return "create"
	case "update", "modify", "2":
		return "update"
	case "delete", "remove", "3":
		return "delete"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func entityActionName(opCode int) (string, bool) {
	switch entity.EntityAction(opCode) {
	case entity.AddEntity:
		return "create", true
	case entity.UpdateEntity:
		return "update", true
	case entity.DeleteEntity:
		return "delete", true
	default:
		return "", false
	}
}

func configStringValue(cfg entity.Json, key string) string {
	if cfg == nil {
		return ""
	}
	val, ok := cfg[key]
	if !ok || val == nil {
		return ""
	}
	s, ok := val.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func encodeTriggerPayload(payload any) json.RawMessage {
	if payload == nil {
		return json.RawMessage(`{}`)
	}
	if raw, ok := payload.(json.RawMessage); ok && len(raw) > 0 {
		return cloneRawJSON(raw)
	}
	encoded, err := json.Marshal(payload)
	if err != nil || len(encoded) == 0 || string(encoded) == "null" {
		return json.RawMessage(`{}`)
	}
	return encoded
}

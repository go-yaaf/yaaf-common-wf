package messagingtask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/messaging"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for publishing or queueing messages.
const TaskName = "mq.publish"

// Legacy generic config keys (used only when StepDefinition.MessagingConfig is nil).
const (
	ConfigPattern   = "pattern"
	ConfigTopic     = "topic"
	ConfigOpCode    = "opCode"
	ConfigAddressee = "addressee"
	ConfigSessionId = "sessionId"
	ConfigHeaders   = "headers"
	ConfigPayload   = "payload"
)

const (
	PatternPublish = "PUBLISH"
	PatternPush    = "PUSH"
)

type busMessage struct {
	messaging.BaseMessage
	MsgPayload any               `json:"payload"`
	Headers    map[string]string `json:"headers,omitempty"`
}

func (m *busMessage) Payload() any {
	return m.MsgPayload
}

// Response is the JSON output produced by mq.publish.
type Response struct {
	Published bool              `json:"published"`
	Pattern   string            `json:"pattern"`
	Topic     string            `json:"topic"`
	OpCode    int               `json:"opCode,omitempty"`
	Addressee string            `json:"addressee,omitempty"`
	SessionId string            `json:"sessionId,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Payload   any               `json:"payload,omitempty"`
}

// Task publishes or pushes a message using the IMessageBus injected on the workflow Engine
// via workflow.WithTaskMessageBus.
var Task workflow.TaskFunc = New(nil)

// New creates a Messaging TaskFunc backed by the provided messaging.IMessageBus.
// When bus is nil, the task resolves TaskMessageBus from the workflow Engine execution context.
func New(bus messaging.IMessageBus) workflow.TaskFunc {
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		targetBus := bus
		if targetBus == nil {
			var ok bool
			targetBus, ok = workflow.TaskMessageBusFromContext(ctx)
			if !ok {
				return nil, fmt.Errorf("messaging task: TaskMessageBus (IMessageBus) is not configured on the workflow engine")
			}
		}

		cfg, err := resolveMessagingConfig(ctx)
		if err != nil {
			return nil, err
		}

		pattern := strings.ToUpper(strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Pattern)))
		if pattern == "" {
			pattern = PatternPublish
		}
		if pattern != PatternPublish && pattern != PatternPush {
			return nil, fmt.Errorf("messaging task: unsupported pattern %q (expected PUBLISH or PUSH)", pattern)
		}

		topic := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Topic))
		if topic == "" {
			return nil, fmt.Errorf("messaging task: missing required topic")
		}

		addressee := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Addressee))
		sessionID := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.SessionId))

		resolvedHeaders := make(map[string]string, len(cfg.Headers))
		for k, v := range cfg.Headers {
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				resolvedHeaders[rk] = workflow.ResolvePlaceholders(ctx, input, v)
			}
		}

		payloadVal := resolvePayloadValue(ctx, input, cfg.Payload)
		msg := &busMessage{
			BaseMessage: messaging.BaseMessage{
				MsgTopic:     topic,
				MsgOpCode:    cfg.OpCode,
				MsgVersion:   "1.0",
				MsgAddressee: addressee,
				MsgSessionId: sessionID,
			},
			MsgPayload: payloadVal,
			Headers:    resolvedHeaders,
		}

		if pattern == PatternPush {
			if err := targetBus.Push(ctx, msg); err != nil {
				return nil, fmt.Errorf("messaging task: push to %q: %w", topic, err)
			}
		} else {
			if err := targetBus.Publish(ctx, msg); err != nil {
				return nil, fmt.Errorf("messaging task: publish to %q: %w", topic, err)
			}
		}

		resp := Response{
			Published: true,
			Pattern:   pattern,
			Topic:     topic,
			OpCode:    cfg.OpCode,
			Addressee: addressee,
			SessionId: sessionID,
			Headers:   resolvedHeaders,
			Payload:   payloadVal,
		}
		encoded, err := json.Marshal(resp)
		if err != nil {
			return nil, fmt.Errorf("messaging task: marshal response: %w", err)
		}
		return encoded, nil
	}
}

var nullJSON = []byte("null")

func resolvePayloadValue(ctx context.Context, input json.RawMessage, rawTemplate string) any {
	resolved := workflow.ResolvePlaceholders(ctx, input, rawTemplate)
	trimmed := strings.TrimSpace(resolved)
	var raw []byte
	if trimmed != "" {
		raw = []byte(trimmed)
	} else {
		raw = bytes.TrimSpace(input)
	}
	if len(raw) == 0 || bytes.Equal(raw, nullJSON) {
		return map[string]any{}
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err == nil {
		return parsed
	}
	if trimmed != "" {
		return resolved
	}
	return string(raw)
}

func resolveMessagingConfig(ctx context.Context) (model.MessagingTaskConfig, error) {
	if step, ok := workflow.StepFromContext(ctx); ok && step.MessagingConfig != nil {
		return *step.MessagingConfig, nil
	}
	var cfg model.MessagingTaskConfig
	if v, ok := workflow.GetConfigString(ctx, ConfigPattern); ok {
		cfg.Pattern = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigTopic); ok {
		cfg.Topic = v
	}
	if v, ok := workflow.GetConfigInt(ctx, ConfigOpCode); ok {
		cfg.OpCode = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigAddressee); ok {
		cfg.Addressee = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigSessionId); ok {
		cfg.SessionId = v
	}
	if rawPayload, exists := workflow.GetConfig(ctx, ConfigPayload); exists && rawPayload != nil {
		switch p := rawPayload.(type) {
		case string:
			cfg.Payload = p
		default:
			if enc, err := json.Marshal(p); err == nil {
				cfg.Payload = string(enc)
			}
		}
	}
	if rawHdrs, exists := workflow.GetConfig(ctx, ConfigHeaders); exists && rawHdrs != nil {
		cfg.Headers = make(map[string]string)
		switch h := rawHdrs.(type) {
		case map[string]string:
			for k, v := range h {
				cfg.Headers[k] = v
			}
		case entity.Json:
			for k, v := range h {
				cfg.Headers[k] = fmt.Sprint(v)
			}
		case map[string]any:
			for k, v := range h {
				cfg.Headers[k] = fmt.Sprint(v)
			}
		}
	}
	return cfg, nil
}

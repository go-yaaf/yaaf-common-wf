package httptask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/tasks/netguard"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for the HTTP/REST task.
const TaskName = "http.request"

// Legacy generic config keys (used only when StepDefinition.HttpConfig is nil).
const (
	ConfigMethod            = "method"
	ConfigEndpoint          = "endpoint"
	ConfigURL               = "url"
	ConfigBody              = "body"
	ConfigHeaders           = "headers"
	ConfigTimeoutSec        = "timeoutSec"
	ConfigFailOnErrorStatus = "failOnErrorStatus"
)

const defaultHTTPTimeout = 30 * time.Second

// Response is the JSON output produced by the HTTP task.
type Response struct {
	StatusCode int               `json:"statusCode"`
	Status     string            `json:"status"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       json.RawMessage   `json:"body,omitempty"`
}

var nullJSON = []byte("null")

// Task executes an HTTP/REST request using an SSRF-hardened http.Client.
var Task workflow.TaskFunc = New(nil)

// New creates an HTTP TaskFunc backed by the provided *http.Client.
// If client is nil, an SSRF-hardened client with a 30-second timeout is used.
func New(client *http.Client) workflow.TaskFunc {
	if client == nil {
		client = netguard.NewSafeClientFromEnv(defaultHTTPTimeout)
	}

	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		cfg, err := resolveHttpConfig(ctx, input)
		if err != nil {
			return nil, err
		}

		// Resolve runtime {{...}} placeholders on all configuration fields.
		verb := strings.ToUpper(strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Verb)))
		if verb == "" {
			verb = model.HttpVerbs.GET
		}
		if !model.HttpVerbs.IsValid(verb) {
			return nil, fmt.Errorf("http task: unsupported verb %q (expected GET, POST, PUT, or DELETE)", verb)
		}

		endpoint := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Endpoint))
		if endpoint == "" {
			return nil, fmt.Errorf("http task: missing required endpoint URL")
		}

		resolvedBody := workflow.ResolvePlaceholders(ctx, input, cfg.Body)
		var (
			bodyReader io.Reader
			isJSONBody bool
		)
		if resolvedBody != "" {
			bodyReader = strings.NewReader(resolvedBody)
			isJSONBody = json.Valid([]byte(resolvedBody))
		} else if (verb == model.HttpVerbs.POST || verb == model.HttpVerbs.PUT) &&
			len(input) > 0 && !bytes.Equal(bytes.TrimSpace(input), nullJSON) {
			bodyReader = bytes.NewReader(input)
			isJSONBody = true
		}

		reqCtx := ctx
		var cancel context.CancelFunc
		if cfg.TimeoutSec > 0 {
			reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.TimeoutSec)*time.Second)
			defer cancel()
		}

		req, err := http.NewRequestWithContext(reqCtx, verb, endpoint, bodyReader)
		if err != nil {
			return nil, fmt.Errorf("http task: build request: %w", err)
		}

		for k, v := range cfg.Headers {
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			rv := workflow.ResolvePlaceholders(ctx, input, v)
			if rk != "" {
				req.Header.Set(rk, rv)
			}
		}
		if isJSONBody && req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("http task: execute %s %s: %w", verb, endpoint, err)
		}
		defer func() { _ = resp.Body.Close() }()

		rawBody, err := netguard.ReadBodyLimited(resp.Body, netguard.DefaultMaxResponseBytes)
		if err != nil {
			return nil, fmt.Errorf("http task: read response body: %w", err)
		}

		respHeaders := make(map[string]string, len(resp.Header))
		for k, vals := range resp.Header {
			respHeaders[k] = strings.Join(vals, ", ")
		}

		out := Response{
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
			Headers:    respHeaders,
			Body:       encodeResponseBody(rawBody),
		}

		if cfg.FailOnErrorStatus && resp.StatusCode >= 400 {
			return nil, fmt.Errorf("http task: %s %s returned status %d (%s)", verb, endpoint, resp.StatusCode, resp.Status)
		}

		encoded, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("http task: marshal response: %w", err)
		}
		return encoded, nil
	}
}

// resolveHttpConfig prefers the typed StepDefinition.HttpConfig and falls back
// to legacy generic Config map entries when HttpConfig is not set.
func resolveHttpConfig(ctx context.Context, _ json.RawMessage) (model.HttpTaskConfig, error) {
	if step, ok := workflow.StepFromContext(ctx); ok && step.HttpConfig != nil {
		return *step.HttpConfig, nil
	}

	var cfg model.HttpTaskConfig
	if endpoint, ok := workflow.GetConfigString(ctx, ConfigEndpoint); ok && strings.TrimSpace(endpoint) != "" {
		cfg.Endpoint = endpoint
	} else if url, ok := workflow.GetConfigString(ctx, ConfigURL); ok && strings.TrimSpace(url) != "" {
		cfg.Endpoint = url
	}
	if method, ok := workflow.GetConfigString(ctx, ConfigMethod); ok {
		cfg.Verb = method
	}
	if timeout, ok := workflow.GetConfigInt(ctx, ConfigTimeoutSec); ok {
		cfg.TimeoutSec = timeout
	}
	if fail, ok := workflow.GetConfigBool(ctx, ConfigFailOnErrorStatus); ok {
		cfg.FailOnErrorStatus = fail
	}
	if rawBody, exists := workflow.GetConfig(ctx, ConfigBody); exists && rawBody != nil {
		switch v := rawBody.(type) {
		case string:
			cfg.Body = v
		case []byte:
			cfg.Body = string(v)
		case json.RawMessage:
			cfg.Body = string(v)
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return cfg, fmt.Errorf("http task: marshal body: %w", err)
			}
			cfg.Body = string(encoded)
		}
	}
	headers, err := resolveLegacyHeaders(ctx)
	if err != nil {
		return cfg, fmt.Errorf("http task: parse headers: %w", err)
	}
	cfg.Headers = headers
	return cfg, nil
}

func resolveLegacyHeaders(ctx context.Context) (map[string]string, error) {
	raw, exists := workflow.GetConfig(ctx, ConfigHeaders)
	if !exists || raw == nil {
		return nil, nil
	}
	var out map[string]string
	switch h := raw.(type) {
	case map[string]string:
		out = make(map[string]string, len(h))
		for k, v := range h {
			out[k] = v
		}
	case entity.Json:
		out = make(map[string]string, len(h))
		for k, v := range h {
			out[k] = fmt.Sprint(v)
		}
	case map[string]any:
		out = make(map[string]string, len(h))
		for k, v := range h {
			out[k] = fmt.Sprint(v)
		}
	case []string:
		out = make(map[string]string, len(h))
		for _, line := range h {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return nil, fmt.Errorf("invalid header entry %q (expected 'Key: Value')", line)
			}
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	case []any:
		out = make(map[string]string, len(h))
		for _, item := range h {
			line := fmt.Sprint(item)
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return nil, fmt.Errorf("invalid header entry %q (expected 'Key: Value')", line)
			}
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	default:
		return nil, fmt.Errorf("unsupported headers config type %T", raw)
	}
	return out, nil
}

func encodeResponseBody(raw []byte) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if json.Valid(trimmed) {
		cp := make(json.RawMessage, len(trimmed))
		copy(cp, trimmed)
		return cp
	}
	encoded, _ := json.Marshal(string(raw))
	return encoded
}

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

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for the HTTP/REST task.
const TaskName = "http.request"

// Configuration keys for the HTTP task (may be set in step Config or shared in workflow Config).
const (
	ConfigMethod            = "method"            // HTTP verb: GET, POST, PUT, PATCH, DELETE (default: GET)
	ConfigEndpoint          = "endpoint"          // Target HTTP/REST URL (alias: "url")
	ConfigURL               = "url"               // Alias for "endpoint"
	ConfigBody              = "body"              // Request body (string, []byte, json.RawMessage, or JSON-serializable value)
	ConfigHeaders           = "headers"           // HTTP headers (map[string]string, entity.Json / map[string]any, or []string "Key: Value")
	ConfigTimeoutSec        = "timeoutSec"        // Optional request timeout in seconds (default: 30)
	ConfigFailOnErrorStatus = "failOnErrorStatus" // If true, return an error when statusCode >= 400 (default: false)
)

const defaultHTTPTimeout = 30 * time.Second

// Response is the JSON output produced by the HTTP task.
type Response struct {
	StatusCode int               `json:"statusCode"`
	Status     string            `json:"status"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       json.RawMessage   `json:"body,omitempty"`
}

// Task executes an HTTP/REST request using a default http.Client.
var Task workflow.TaskFunc = New(nil)

// New creates an HTTP TaskFunc backed by the provided *http.Client.
// If client is nil, a default client with a 30-second timeout is used.
func New(client *http.Client) workflow.TaskFunc {
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}

	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		endpoint, ok := workflow.GetConfigString(ctx, ConfigEndpoint)
		if !ok || strings.TrimSpace(endpoint) == "" {
			endpoint, ok = workflow.GetConfigString(ctx, ConfigURL)
		}
		if !ok || strings.TrimSpace(endpoint) == "" {
			return nil, fmt.Errorf("http task: missing required config %q (or %q)", ConfigEndpoint, ConfigURL)
		}

		method, ok := workflow.GetConfigString(ctx, ConfigMethod)
		if !ok || strings.TrimSpace(method) == "" {
			method = http.MethodGet
		}
		method = strings.ToUpper(strings.TrimSpace(method))

		bodyReader, isJSONBody, err := resolveRequestBody(ctx, method, input)
		if err != nil {
			return nil, fmt.Errorf("http task: prepare body: %w", err)
		}

		reqCtx := ctx
		var cancel context.CancelFunc
		if timeoutSec, hasTimeout := workflow.GetConfigInt(ctx, ConfigTimeoutSec); hasTimeout && timeoutSec > 0 {
			reqCtx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
			defer cancel()
		}

		req, err := http.NewRequestWithContext(reqCtx, method, endpoint, bodyReader)
		if err != nil {
			return nil, fmt.Errorf("http task: build request: %w", err)
		}

		headers, err := resolveHeaders(ctx)
		if err != nil {
			return nil, fmt.Errorf("http task: parse headers: %w", err)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if isJSONBody && req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("http task: execute %s %s: %w", method, endpoint, err)
		}
		defer func() { _ = resp.Body.Close() }()

		rawBody, err := io.ReadAll(resp.Body)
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

		if failOnErr, _ := workflow.GetConfigBool(ctx, ConfigFailOnErrorStatus); failOnErr && resp.StatusCode >= 400 {
			return nil, fmt.Errorf("http task: %s %s returned status %d (%s)", method, endpoint, resp.StatusCode, resp.Status)
		}

		encoded, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("http task: marshal response: %w", err)
		}
		return encoded, nil
	}
}

func resolveRequestBody(ctx context.Context, method string, input json.RawMessage) (io.Reader, bool, error) {
	if raw, exists := workflow.GetConfig(ctx, ConfigBody); exists && raw != nil {
		switch v := raw.(type) {
		case string:
			return strings.NewReader(v), json.Valid([]byte(v)), nil
		case []byte:
			return bytes.NewReader(v), json.Valid(v), nil
		case json.RawMessage:
			return bytes.NewReader(v), json.Valid(v), nil
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return nil, false, err
			}
			return bytes.NewReader(encoded), true, nil
		}
	}

	if (method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch) &&
		len(input) > 0 && string(bytes.TrimSpace(input)) != "null" {
		return bytes.NewReader(input), true, nil
	}

	return nil, false, nil
}

func resolveHeaders(ctx context.Context) (map[string]string, error) {
	raw, exists := workflow.GetConfig(ctx, ConfigHeaders)
	if !exists || raw == nil {
		return nil, nil
	}

	out := make(map[string]string)
	switch h := raw.(type) {
	case map[string]string:
		for k, v := range h {
			out[k] = v
		}
	case entity.Json:
		for k, v := range h {
			out[k] = fmt.Sprint(v)
		}
	case map[string]any:
		for k, v := range h {
			out[k] = fmt.Sprint(v)
		}
	case []string:
		for _, line := range h {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return nil, fmt.Errorf("invalid header entry %q (expected 'Key: Value')", line)
			}
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	case []any:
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

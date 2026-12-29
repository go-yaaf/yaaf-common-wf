package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/tasks/netguard"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Registered task identifiers for notification tasks.
const (
	TaskWebhook = "notify.webhook"
	TaskSlack   = "notify.slack"
	TaskTeams   = "notify.teams"
)

// Configuration keys for notification tasks.
const (
	// Common keys
	ConfigURL               = "url"               // Target webhook URL (required; alias: "endpoint")
	ConfigEndpoint          = "endpoint"          // Alias for "url"
	ConfigHeaders           = "headers"           // Optional extra HTTP headers (map[string]string, entity.Json, or []string)
	ConfigTimeoutSec        = "timeoutSec"        // Request timeout in seconds (default: 15)
	ConfigFailOnErrorStatus = "failOnErrorStatus" // Return error when statusCode >= 400 (default: true)

	// Webhook-specific
	ConfigPayload = "payload" // Custom JSON payload for notify.webhook (falls back to step JSON input)

	// Slack & Teams message keys
	ConfigMessage    = "message"    // Notification text/body (alias: "text"; falls back to step JSON input)
	ConfigText       = "text"       // Alias for "message"
	ConfigTitle      = "title"      // Optional title (Teams MessageCard title / Slack header prefix)
	ConfigChannel    = "channel"    // Optional Slack channel override (e.g. "#alerts")
	ConfigUsername   = "username"   // Optional Slack bot display name
	ConfigIconEmoji  = "iconEmoji"  // Optional Slack icon emoji (e.g. ":robot_face:")
	ConfigBlocks     = "blocks"     // Optional Slack Block Kit blocks array
	ConfigThemeColor = "themeColor" // Optional Teams card accent hex color (default: "0076D7")
	ConfigSummary    = "summary"    // Optional Teams card summary (defaults to title or message)
)

const defaultNotifyTimeout = 15 * time.Second

// Response is the JSON output produced by all notification tasks.
type Response struct {
	Provider   string `json:"provider"`
	Sent       bool   `json:"sent"`
	StatusCode int    `json:"statusCode"`
	Response   string `json:"response,omitempty"`
}

var nullJSON = []byte("null")

// Default task functions backed by a standard http.Client.
var (
	WebhookTask workflow.TaskFunc = NewWebhook(nil)
	SlackTask   workflow.TaskFunc = NewSlack(nil)
	TeamsTask   workflow.TaskFunc = NewTeams(nil)
)

// NewWebhook creates a generic JSON webhook notification TaskFunc.
func NewWebhook(client *http.Client) workflow.TaskFunc {
	c := resolveClient(client)
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		var body []byte
		if raw, exists := workflow.GetConfig(ctx, ConfigPayload); exists && raw != nil {
			resolvedPayload := workflow.ResolveValuePlaceholders(ctx, input, raw)
			var err error
			body, err = json.Marshal(resolvedPayload)
			if err != nil {
				return nil, fmt.Errorf("notify.webhook: marshal payload: %w", err)
			}
		} else if trimmed := bytes.TrimSpace(input); len(trimmed) > 0 && !bytes.Equal(trimmed, nullJSON) {
			body = trimmed
		} else {
			body = []byte(`{}`)
		}
		return sendJSONNotification(ctx, c, "webhook", input, body)
	}
}

// NewSlack creates a Slack Incoming Webhook notification TaskFunc.
func NewSlack(client *http.Client) workflow.TaskFunc {
	c := resolveClient(client)
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		msg := resolveMessage(ctx, input)
		title, _ := workflow.GetConfigString(ctx, ConfigTitle)
		title = workflow.ResolvePlaceholders(ctx, input, title)
		if title != "" && msg != "" {
			msg = fmt.Sprintf("*%s*\n%s", title, msg)
		} else if title != "" {
			msg = fmt.Sprintf("*%s*", title)
		}

		payload := make(map[string]any)
		if msg != "" {
			payload["text"] = msg
		}
		if ch, ok := workflow.GetConfigString(ctx, ConfigChannel); ok && ch != "" {
			payload["channel"] = workflow.ResolvePlaceholders(ctx, input, ch)
		}
		if user, ok := workflow.GetConfigString(ctx, ConfigUsername); ok && user != "" {
			payload["username"] = workflow.ResolvePlaceholders(ctx, input, user)
		}
		if emoji, ok := workflow.GetConfigString(ctx, ConfigIconEmoji); ok && emoji != "" {
			payload["icon_emoji"] = workflow.ResolvePlaceholders(ctx, input, emoji)
		}
		if blocks, exists := workflow.GetConfig(ctx, ConfigBlocks); exists && blocks != nil {
			payload["blocks"] = workflow.ResolveValuePlaceholders(ctx, input, blocks)
		}
		if len(payload) == 0 {
			return nil, fmt.Errorf("notify.slack: missing message/text or blocks")
		}

		body, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("notify.slack: marshal payload: %w", err)
		}
		return sendJSONNotification(ctx, c, "slack", input, body)
	}
}

// NewTeams creates a Microsoft Teams Incoming Webhook (MessageCard) notification TaskFunc.
func NewTeams(client *http.Client) workflow.TaskFunc {
	c := resolveClient(client)
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		msg := resolveMessage(ctx, input)
		title, _ := workflow.GetConfigString(ctx, ConfigTitle)
		title = workflow.ResolvePlaceholders(ctx, input, title)
		if msg == "" && title == "" {
			return nil, fmt.Errorf("notify.teams: missing message/text or title")
		}

		themeColor, ok := workflow.GetConfigString(ctx, ConfigThemeColor)
		themeColor = workflow.ResolvePlaceholders(ctx, input, themeColor)
		if !ok || strings.TrimSpace(themeColor) == "" {
			themeColor = "0076D7"
		}
		summary, ok := workflow.GetConfigString(ctx, ConfigSummary)
		summary = workflow.ResolvePlaceholders(ctx, input, summary)
		if !ok || strings.TrimSpace(summary) == "" {
			if title != "" {
				summary = title
			} else {
				summary = msg
			}
		}

		payload := map[string]any{
			"@type":      "MessageCard",
			"@context":   "http://schema.org/extensions",
			"themeColor": themeColor,
			"summary":    summary,
			"title":      title,
			"text":       msg,
		}

		body, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("notify.teams: marshal payload: %w", err)
		}
		return sendJSONNotification(ctx, c, "teams", input, body)
	}
}

func resolveClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return netguard.NewSafeClientFromEnv(defaultNotifyTimeout)
}

func resolveMessage(ctx context.Context, input json.RawMessage) string {
	if m, ok := workflow.GetConfigString(ctx, ConfigMessage); ok && m != "" {
		return workflow.ResolvePlaceholders(ctx, input, m)
	}
	if t, ok := workflow.GetConfigString(ctx, ConfigText); ok && t != "" {
		return workflow.ResolvePlaceholders(ctx, input, t)
	}
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, nullJSON) {
		return string(trimmed)
	}
	return ""
}

func sendJSONNotification(ctx context.Context, client *http.Client, provider string, input json.RawMessage, body []byte) (json.RawMessage, error) {
	targetURL, ok := workflow.GetConfigString(ctx, ConfigURL)
	if !ok || strings.TrimSpace(targetURL) == "" {
		targetURL, ok = workflow.GetConfigString(ctx, ConfigEndpoint)
	}
	targetURL = strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, targetURL))
	if !ok || targetURL == "" {
		return nil, fmt.Errorf("notify.%s: missing required config %q", provider, ConfigURL)
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if sec, hasTimeout := workflow.GetConfigInt(ctx, ConfigTimeoutSec); hasTimeout && sec > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, time.Duration(sec)*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("notify.%s: build request: %w", provider, err)
	}
	req.Header.Set("Content-Type", "application/json")

	if headers, err := parseHeaders(ctx, input); err != nil {
		return nil, fmt.Errorf("notify.%s: %w", provider, err)
	} else {
		for k, v := range headers {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("notify.%s: post %s: %w", provider, targetURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := netguard.ReadBodyLimited(resp.Body, netguard.DefaultMaxResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("notify.%s: read response body: %w", provider, err)
	}
	respText := strings.TrimSpace(string(respBytes))

	// failOnErrorStatus defaults to true for notifications.
	failOnErr := true
	if v, hasFlag := workflow.GetConfigBool(ctx, ConfigFailOnErrorStatus); hasFlag {
		failOnErr = v
	}
	if failOnErr && resp.StatusCode >= 400 {
		return nil, fmt.Errorf("notify.%s: webhook returned status %d: %s", provider, resp.StatusCode, respText)
	}

	out := Response{
		Provider:   provider,
		Sent:       resp.StatusCode < 400,
		StatusCode: resp.StatusCode,
		Response:   respText,
	}
	return json.Marshal(out)
}

func parseHeaders(ctx context.Context, input json.RawMessage) (map[string]string, error) {
	raw, exists := workflow.GetConfig(ctx, ConfigHeaders)
	if !exists || raw == nil {
		return nil, nil
	}
	var out map[string]string
	switch h := raw.(type) {
	case map[string]string:
		out = make(map[string]string, len(h))
		for k, v := range h {
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				out[rk] = workflow.ResolvePlaceholders(ctx, input, v)
			}
		}
	case entity.Json:
		out = make(map[string]string, len(h))
		for k, v := range h {
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				out[rk] = workflow.ResolvePlaceholders(ctx, input, fmt.Sprint(v))
			}
		}
	case map[string]any:
		out = make(map[string]string, len(h))
		for k, v := range h {
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				out[rk] = workflow.ResolvePlaceholders(ctx, input, fmt.Sprint(v))
			}
		}
	case []string:
		out = make(map[string]string, len(h))
		for _, line := range h {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return nil, fmt.Errorf("invalid header %q", line)
			}
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				out[rk] = strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, v))
			}
		}
	case []any:
		out = make(map[string]string, len(h))
		for _, item := range h {
			line := fmt.Sprint(item)
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				return nil, fmt.Errorf("invalid header %q", line)
			}
			rk := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, k))
			if rk != "" {
				out[rk] = strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, v))
			}
		}
	default:
		return nil, fmt.Errorf("unsupported headers type %T", raw)
	}
	return out, nil
}

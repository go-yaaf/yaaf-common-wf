package aitask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/tasks/netguard"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for LLM/AI prompt execution.
const TaskName = "ai.prompt"

// Legacy generic config keys (used only when StepDefinition.AiConfig is nil).
const (
	ConfigProvider     = "provider"
	ConfigEndpoint     = "endpoint"
	ConfigApiKey       = "apiKey"
	ConfigModel        = "model"
	ConfigSystemPrompt = "systemPrompt"
	ConfigUserPrompt   = "userPrompt"
	ConfigTemperature  = "temperature"
	ConfigMaxTokens    = "maxTokens"
	ConfigJsonResponse = "jsonResponse"
	ConfigTimeoutSec   = "timeoutSec"
)

const defaultAITimeout = 60 * time.Second

// Response is the JSON output produced by ai.prompt.
type Response struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Text     string `json:"text"`
	Data     any    `json:"data,omitempty"`
	Usage    any    `json:"usage,omitempty"`
}

// Task executes AI/LLM prompts using an SSRF-hardened http.Client.
var Task workflow.TaskFunc = New(nil)

// New creates an AI/LLM TaskFunc backed by the provided *http.Client.
// If client is nil, an SSRF-hardened client with a 60-second timeout is used.
func New(client *http.Client) workflow.TaskFunc {
	if client == nil {
		client = netguard.NewSafeClientFromEnv(defaultAITimeout)
	}

	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		cfg := resolveAiConfig(ctx)

		provider := strings.ToLower(strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Provider)))
		if provider == "" {
			provider = "openai"
		}
		apiKey := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.ApiKey))
		modelName := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Model))
		systemPrompt := workflow.ResolvePlaceholders(ctx, input, cfg.SystemPrompt)
		userPrompt := workflow.ResolvePlaceholders(ctx, input, cfg.UserPrompt)
		if strings.TrimSpace(userPrompt) == "" {
			return nil, fmt.Errorf("ai task: missing required userPrompt")
		}
		if modelName == "" {
			modelName = defaultModelForProvider(provider)
		}

		endpoint := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Endpoint))
		if endpoint == "" {
			endpoint = defaultEndpointForProvider(provider, modelName)
		}

		reqCtx := ctx
		var cancel context.CancelFunc
		if cfg.TimeoutSec > 0 {
			reqCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.TimeoutSec)*time.Second)
			defer cancel()
		}

		req, err := buildProviderRequest(reqCtx, provider, endpoint, apiKey, modelName, systemPrompt, userPrompt, cfg)
		if err != nil {
			return nil, err
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("ai task: call %s: %w", provider, err)
		}
		defer func() { _ = resp.Body.Close() }()

		rawBody, err := netguard.ReadBodyLimited(resp.Body, netguard.DefaultMaxResponseBytes)
		if err != nil {
			return nil, fmt.Errorf("ai task: read %s response: %w", provider, err)
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("ai task: %s returned status %d: %s", provider, resp.StatusCode, strings.TrimSpace(string(rawBody)))
		}

		text, usage, err := parseProviderResponse(provider, rawBody)
		if err != nil {
			return nil, err
		}

		out := Response{
			Provider: provider,
			Model:    modelName,
			Text:     text,
			Usage:    usage,
		}

		cleaned := stripJSONFences(text)
		if cfg.JsonResponse {
			var parsed any
			if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
				return nil, fmt.Errorf("ai task: jsonResponse enabled, but model output is not valid JSON: %w", err)
			}
			out.Data = parsed
		} else if len(cleaned) > 0 {
			var parsed any
			if err := json.Unmarshal([]byte(cleaned), &parsed); err == nil {
				out.Data = parsed
			}
		}

		return json.Marshal(out)
	}
}

func defaultModelForProvider(provider string) string {
	switch provider {
	case "gemini":
		return "gemini-2.5-flash"
	case "anthropic":
		return "claude-sonnet-4-5"
	case "ollama":
		return "llama3.2"
	default:
		return "gpt-4o-mini"
	}
}

func defaultEndpointForProvider(provider, modelName string) string {
	switch provider {
	case "gemini":
		return fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", modelName)
	case "anthropic":
		return "https://api.anthropic.com/v1/messages"
	case "ollama":
		return "http://localhost:11434/v1/chat/completions"
	default:
		return "https://api.openai.com/v1/chat/completions"
	}
}

func buildProviderRequest(
	ctx context.Context,
	provider, endpoint, apiKey, modelName, systemPrompt, userPrompt string,
	cfg model.AiTaskConfig,
) (*http.Request, error) {
	var bodyObj any
	headers := map[string]string{
		"Content-Type": "application/json",
	}

	switch provider {
	case "gemini":
		if apiKey != "" {
			headers["x-goog-api-key"] = apiKey
		}
		payload := map[string]any{
			"contents": []map[string]any{
				{
					"role":  "user",
					"parts": []map[string]string{{"text": userPrompt}},
				},
			},
		}
		if strings.TrimSpace(systemPrompt) != "" {
			payload["systemInstruction"] = map[string]any{
				"parts": []map[string]string{{"text": systemPrompt}},
			}
		}
		genCfg := map[string]any{}
		if cfg.Temperature > 0 {
			genCfg["temperature"] = cfg.Temperature
		}
		if cfg.MaxTokens > 0 {
			genCfg["maxOutputTokens"] = cfg.MaxTokens
		}
		if cfg.JsonResponse {
			genCfg["responseMimeType"] = "application/json"
		}
		if len(genCfg) > 0 {
			payload["generationConfig"] = genCfg
		}
		bodyObj = payload

	case "anthropic":
		if apiKey != "" {
			headers["x-api-key"] = apiKey
		}
		headers["anthropic-version"] = "2023-06-01"
		maxTokens := cfg.MaxTokens
		if maxTokens <= 0 {
			maxTokens = 1024
		}
		payload := map[string]any{
			"model":      modelName,
			"max_tokens": maxTokens,
			"messages": []map[string]string{
				{"role": "user", "content": userPrompt},
			},
		}
		if strings.TrimSpace(systemPrompt) != "" {
			payload["system"] = systemPrompt
		}
		if cfg.Temperature > 0 {
			payload["temperature"] = cfg.Temperature
		}
		bodyObj = payload

	case "openai", "ollama":
		if apiKey != "" {
			headers["Authorization"] = "Bearer " + apiKey
		}
		msgs := make([]map[string]string, 0, 2)
		if strings.TrimSpace(systemPrompt) != "" {
			msgs = append(msgs, map[string]string{"role": "system", "content": systemPrompt})
		}
		msgs = append(msgs, map[string]string{"role": "user", "content": userPrompt})
		payload := map[string]any{
			"model":    modelName,
			"messages": msgs,
		}
		if cfg.Temperature > 0 {
			payload["temperature"] = cfg.Temperature
		}
		if cfg.MaxTokens > 0 {
			payload["max_tokens"] = cfg.MaxTokens
		}
		if cfg.JsonResponse {
			payload["response_format"] = map[string]string{"type": "json_object"}
		}
		bodyObj = payload

	default:
		return nil, fmt.Errorf("ai task: unsupported provider %q (expected openai, gemini, anthropic, or ollama)", provider)
	}

	encoded, err := json.Marshal(bodyObj)
	if err != nil {
		return nil, fmt.Errorf("ai task: marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("ai task: build request: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func parseProviderResponse(provider string, raw []byte) (string, any, error) {
	switch provider {
	case "gemini":
		var res struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			UsageMetadata any `json:"usageMetadata"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return "", nil, fmt.Errorf("ai task: decode gemini response: %w", err)
		}
		if len(res.Candidates) == 0 || len(res.Candidates[0].Content.Parts) == 0 {
			return "", res.UsageMetadata, fmt.Errorf("ai task: gemini returned no content candidates")
		}
		return res.Candidates[0].Content.Parts[0].Text, res.UsageMetadata, nil

	case "anthropic":
		var res struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			Usage any `json:"usage"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return "", nil, fmt.Errorf("ai task: decode anthropic response: %w", err)
		}
		var sb strings.Builder
		for _, block := range res.Content {
			if block.Text != "" {
				sb.WriteString(block.Text)
			}
		}
		if sb.Len() == 0 {
			return "", res.Usage, fmt.Errorf("ai task: anthropic returned empty content")
		}
		return sb.String(), res.Usage, nil

	default:
		var res struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage any `json:"usage"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return "", nil, fmt.Errorf("ai task: decode %s response: %w", provider, err)
		}
		if len(res.Choices) == 0 {
			return "", res.Usage, fmt.Errorf("ai task: %s returned no choices", provider)
		}
		return res.Choices[0].Message.Content, res.Usage, nil
	}
}

func stripJSONFences(s string) string {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "```") {
		if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 {
			trimmed = trimmed[nl+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end >= 0 {
			trimmed = trimmed[:end]
		}
	}
	return strings.TrimSpace(trimmed)
}

func resolveAiConfig(ctx context.Context) model.AiTaskConfig {
	if step, ok := workflow.StepFromContext(ctx); ok && step.AiConfig != nil {
		return *step.AiConfig
	}
	var cfg model.AiTaskConfig
	if v, ok := workflow.GetConfigString(ctx, ConfigProvider); ok {
		cfg.Provider = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigEndpoint); ok {
		cfg.Endpoint = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigApiKey); ok {
		cfg.ApiKey = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigModel); ok {
		cfg.Model = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigSystemPrompt); ok {
		cfg.SystemPrompt = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigUserPrompt); ok {
		cfg.UserPrompt = v
	}
	if v, ok := workflow.GetConfigFloat(ctx, ConfigTemperature); ok {
		cfg.Temperature = v
	}
	if v, ok := workflow.GetConfigInt(ctx, ConfigMaxTokens); ok {
		cfg.MaxTokens = v
	}
	if v, ok := workflow.GetConfigBool(ctx, ConfigJsonResponse); ok {
		cfg.JsonResponse = v
	}
	if v, ok := workflow.GetConfigInt(ctx, ConfigTimeoutSec); ok {
		cfg.TimeoutSec = v
	}
	return cfg
}

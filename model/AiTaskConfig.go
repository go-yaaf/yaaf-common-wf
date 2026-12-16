package model

// region AI / LLM Task Configuration ----------------------------------------------------------------------------------

// AiTaskConfig model represents the typed configuration for an AI / LLM prompt execution step.
// All string fields support runtime {{...}} placeholders.
// @Data
type AiTaskConfig struct {
	Provider     string  `json:"provider,omitempty"`     // Provider: "openai", "gemini", "anthropic", or "ollama" (default: "openai")
	Endpoint     string  `json:"endpoint,omitempty"`     // Optional custom API endpoint URL (defaults to provider's standard URL)
	ApiKey       string  `json:"apiKey,omitempty"`       // API key / bearer token (e.g. "{{config.aiApiKey}}")
	Model        string  `json:"model"`                  // Model ID (e.g. "gpt-4o-mini", "gemini-2.5-flash", "claude-sonnet-4-5")
	SystemPrompt string  `json:"systemPrompt,omitempty"` // Optional system instructions
	UserPrompt   string  `json:"userPrompt"`             // User prompt template
	Temperature  float64 `json:"temperature,omitempty"`  // Sampling temperature
	MaxTokens    int     `json:"maxTokens,omitempty"`    // Optional max output tokens
	JsonResponse bool    `json:"jsonResponse,omitempty"` // Request structured JSON output and parse response as JSON
	TimeoutSec   int     `json:"timeoutSec,omitempty"`   // Optional HTTP timeout in seconds (default: 60)
}

// endregion

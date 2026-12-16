# AI / LLM Task (`ai.prompt`)

Invokes an LLM prompt (`openai`, `gemini`, `anthropic`, or `ollama`) over HTTP with runtime `{{...}}` placeholder substitution and optional structured JSON output parsing (`data`).

## Configuration (`model.AiTaskConfig`)

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `provider` | `string` | `"openai"` | `"openai"`, `"gemini"`, `"anthropic"`, or `"ollama"`. |
| `endpoint` | `string` | provider URL | Custom REST endpoint URL (defaults per provider when omitted). |
| `apiKey` | `string` | `""` | API key / bearer token (use `{{config.aiApiKey}}`). |
| `model` | `string` | provider default | Model name (e.g. `gpt-4o-mini`, `gemini-2.5-flash`, `claude-sonnet-4-5`, `llama3.2`). |
| `systemPrompt` | `string` | `""` | Optional system instructions (supports `{{...}}`). |
| `userPrompt` | `string` | *(required)* | User prompt template (supports `{{...}}`). |
| `temperature` | `float64` | `0` | Sampling temperature. |
| `maxTokens` | `int` | `0` | Maximum output tokens (`anthropic` defaults to `1024` if `0`). |
| `jsonResponse` | `bool` | `false` | Enables structured JSON mode and parses the output into `data` (fails if invalid JSON). |
| `timeoutSec` | `int` | `60` | Request timeout in seconds. |

## Output JSON

```json
{
  "provider": "openai",
  "model": "gpt-4o-mini",
  "text": "{\"sentiment\":\"positive\"}",
  "data": { "sentiment": "positive" },
  "usage": { "total_tokens": 25 }
}
```

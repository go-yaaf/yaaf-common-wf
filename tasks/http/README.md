# HTTP Task (`http.request`)

Package: `github.com/go-yaaf/yaaf-common-wf/tasks/http` (`httptask`)

Invokes an HTTP/REST endpoint and returns a structured JSON response (`statusCode`, `status`, `headers`, `body`) that downstream steps and conditional transitions can inspect.

## Registration

```go
reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg) // registers "http.request"
// or register with a custom *http.Client:
reg.MustRegister(httptask.TaskName, httptask.New(customClient))
```

## Typed Configuration (`model.HttpTaskConfig`)

Configure the HTTP task using `model.HttpTaskConfig` on `StepDefinition.HttpConfig` (via `workflow.WithHttpConfig(...)` in Go or the dedicated HTTP Configuration panel in the UI):

| Field | JSON Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `Verb` | `verb` | `model.HttpVerb` (`GET`, `POST`, `PUT`, `DELETE`) | No | `GET` |
| `Endpoint` | `endpoint` | `string` | Yes | Target HTTP/REST URL |
| `Headers` | `headers` | `map[string]string` | No | Automatically sets `Content-Type: application/json` for JSON bodies when not provided |
| `Body` | `body` | `string` | No | Request payload; on `POST`/`PUT`, falls back to the previous step's JSON output if omitted |
| `TimeoutSec` | `timeoutSec` | `int` | No | `30` seconds (you can also use step-level `workflow.WithTimeout(...)`) |
| `FailOnErrorStatus` | `failOnErrorStatus` | `bool` | No | `false` — when `true`, HTTP status codes `>= 400` fail the step (enabling step retries) |

### Runtime Placeholders

Every string field in `HttpTaskConfig` (`Verb`, `Endpoint`, header keys and values, and `Body`) supports `{{...}}` placeholders resolved at runtime:

| Syntax | Source |
| --- | --- |
| `{{ctx.path}}` | Shared mutable workflow `Context` (dot-separated nested paths supported) |
| `{{config.path}}` | Read-only global workflow `Config` parameters (`[]Tuple[string, string]`) and step `Config` (alias: `{{cfg.path}}`) |
| `{{step.path}}` / `{{input.path}}` / `{{$.path}}` | Current step JSON input (output of the previous step or workflow input) |
| `{{path}}` | Auto-lookup order: step input → `Context` → `Config` |

If a placeholder cannot be resolved, it is left unchanged.

### Legacy Generic `Config` Fallback

If `StepDefinition.HttpConfig` is `nil`, the task falls back to reading `endpoint` (or `url`), `method`, `body`, `headers`, `timeoutSec`, and `failOnErrorStatus` from merged step/workflow `Config` (also with `{{...}}` placeholder resolution).

## Output JSON Schema

```json
{
  "statusCode": 201,
  "status": "201 Created",
  "headers": {
    "X-Request-Id": "req-123"
  },
  "body": {
    "id": "ord-77",
    "ok": true
  }
}
```

* If the HTTP response body is valid JSON, `body` preserves it as raw JSON so expressions like `statusCode == 201` or `body.ok == true` work in conditional transitions and `WithSetContext("orderId", "$.body.id")`.
* If the response body is plain text, `body` is JSON-encoded as a string.

## Usage Example

```go
def, err := workflow.NewBuilder("create-order", "Create Order").
	Config("apiBaseUrl", "https://api.example.com/v1").
	AddInitial("start", model.TriggerManual).
	AddTask("post-order", httptask.TaskName,
		workflow.WithHttpConfig(model.HttpTaskConfig{
			Verb:     model.HttpVerbs.POST,
			Endpoint: "{{config.apiBaseUrl}}/orders/{{step.orderId}}",
			Headers: map[string]string{
				"Authorization": "Bearer {{ctx.authToken}}",
				"X-Tenant-Id":   "{{tenantId}}",
			},
			Body:              `{"item":"{{step.item}}","qty":{{step.qty}}}`,
			FailOnErrorStatus: true,
		}),
		workflow.WithRetry(3, 500*time.Millisecond),
		workflow.WithTimeout(10*time.Second),
		workflow.WithSetContext("createdOrderId", "$.body.id"),
	).
	AddFinal("end").
	Connect("start", "post-order").
	Connect("post-order", "end").
	Build()
```

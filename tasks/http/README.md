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

## Configuration Variables

All configuration keys can be placed in **step `Config`** or shared across steps in **workflow `Config`** (step-level overrides workflow-level).

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `httptask.ConfigEndpoint` | `endpoint` | `string` | Yes (or `url`) | Target HTTP/REST URL |
| `httptask.ConfigURL` | `url` | `string` | Alias | Alias for `endpoint` |
| `httptask.ConfigMethod` | `method` | `string` | No | `GET` (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`, etc.) |
| `httptask.ConfigBody` | `body` | `string`, `[]byte`, `json.RawMessage`, or JSON object | No | On `POST`/`PUT`/`PATCH`, falls back to the previous step's JSON output if omitted |
| `httptask.ConfigHeaders` | `headers` | `map[string]string`, `entity.Json`, or `[]string` (`"Key: Value"`) | No | Automatically sets `Content-Type: application/json` for JSON bodies when not provided |
| `httptask.ConfigTimeoutSec` | `timeoutSec` | `int` | No | `30` seconds (you can also use step-level `workflow.WithTimeout(...)`) |
| `httptask.ConfigFailOnErrorStatus` | `failOnErrorStatus` | `bool` | No | `false` — when `true`, HTTP status codes `>= 400` fail the step (enabling step retries) |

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
	Config(httptask.ConfigHeaders, entity.Json{
		"Authorization": "Bearer secret-token",
	}).
	AddTask("post-order", httptask.TaskName,
		workflow.WithConfig(httptask.ConfigMethod, "POST"),
		workflow.WithConfig(httptask.ConfigEndpoint, "https://api.example.com/v1/orders"),
		workflow.WithConfig(httptask.ConfigBody, entity.Json{"item": "book", "qty": 2}),
		workflow.WithConfig(httptask.ConfigFailOnErrorStatus, true),
		workflow.WithRetry(3, 500*time.Millisecond),
		workflow.WithTimeout(10*time.Second),
		workflow.WithSetContext("createdOrderId", "$.body.id"),
	).
	Start("post-order").
	Build()
```

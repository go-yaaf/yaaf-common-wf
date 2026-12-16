# Messaging Task (`mq.publish`)

Publishes pub/sub events or pushes queue messages through `github.com/go-yaaf/yaaf-common/messaging.IMessageBus` (supporting RabbitMQ, NATS, Redis, or in-memory message buses).

## Configuration (`model.MessagingTaskConfig`)

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `pattern` | `string` | `"PUBLISH"` | `"PUBLISH"` (topic pub/sub) or `"PUSH"` (work queue). |
| `topic` | `string` | *(required)* | Target topic, channel, or queue name (supports `{{...}}`). |
| `opCode` | `int` | `0` | Optional numeric message operational code. |
| `addressee` | `string` | `""` | Optional recipient / routing key. |
| `sessionId` | `string` | `""` | Optional correlation or session ID. |
| `headers` | `map[string]string` | `{}` | Optional message metadata headers (keys and values support `{{...}}`). |
| `payload` | `string` | step input JSON | Message payload (JSON object/array/scalar or plain text). Defaults to step input JSON if omitted. |

## Host Dependency Injection

```go
reg.MustRegister(messagingtask.TaskName, messagingtask.New(hostMessageBus))
```

If initialized with `messagingtask.New(nil)` (or `tasks.RegisterAll`), a shared in-memory `IMessageBus` is used automatically.

# SMTP Task (`smtp.send`)

Package: `github.com/go-yaaf/yaaf-common-wf/tasks/smtp` (`smtptask`)

Sends RFC 5322 plain-text or HTML emails via SMTP using Go's standard library (`net/smtp` + `crypto/tls`), supporting STARTTLS, implicit TLS (port 465), PLAIN authentication, CC, and BCC.

## Registration

```go
reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg) // registers "smtp.send"
// or register with a custom Sender (e.g. for testing):
reg.MustRegister(smtptask.TaskName, smtptask.New(customSender))
```

## Typed Configuration (`model.SmtpTaskConfig`)

Configure the SMTP task using `model.SmtpTaskConfig` on `StepDefinition.SmtpConfig` (via `workflow.WithSmtpConfig(...)` in Go or the dedicated SMTP Configuration panel in the UI):

| Field | JSON Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `Host` | `host` | `string` | Yes | SMTP server DNS name or IP address |
| `Port` | `port` | `int` | No | `587` (port `465` automatically enables implicit TLS) |
| `User` | `user` | `string` | No | SMTP authentication username |
| `Password` | `password` | `string` | No | SMTP authentication password |
| `UseTLS` | `useTls` | `bool` | No | `false` (`true` for implicit TLS; otherwise upgrades via STARTTLS if supported) |
| `InsecureSkipVerify` | `insecureSkipVerify` | `bool` | No | `false` (skip TLS cert verification for dev/test only) |
| `From` | `from` | `string` | Yes | Sender email address |
| `To` | `to` | `[]string` | Yes | Recipient email addresses (comma-separated in the UI) |
| `Cc` | `cc` | `[]string` | No | CC recipient email addresses |
| `Bcc` | `bcc` | `[]string` | No | BCC recipient email addresses (envelope only, omitted from MIME headers) |
| `Subject` | `subject` | `string` | Yes | Email subject line (supports `{{...}}` placeholders) |
| `Body` | `body` | `string` | No | Email body text/HTML (supports `{{...}}` placeholders; falls back to step JSON input if empty) |
| `ContentType` | `contentType` | `string` | No | `text/plain` (e.g. `text/plain` or `text/html`) |

### Runtime Placeholders

All string fields (`Host`, `User`, `Password`, `From`, `To`, `Cc`, `Bcc`, `Subject`, `Body`, `ContentType`) support `{{...}}` placeholders:
- `{{ctx.path}}` — shared mutable workflow `Context`
- `{{config.path}}` — read-only workflow `Config` parameters (`[]Tuple[string, string]`) / step `Config` (alias: `{{cfg.path}}`)
- `{{step.path}}` / `{{input.path}}` / `{{$.path}}` — step JSON input
- `{{path}}` — auto-lookup: step input → `Context` → `Config`

### Legacy Generic `Config` Fallback

If `StepDefinition.SmtpConfig` is `nil`, the task falls back to reading the legacy `smtpHost`, `smtpPort`, `smtpUsername`, `smtpPassword`, `smtpUseTls`, `smtpInsecureSkipVerify`, `smtpTimeoutSec`, `from`, `to`, `cc`, `bcc`, `subject`, `body`, and `contentType` keys from merged workflow/step `Config`.

## Output JSON Schema

```json
{
  "sent": true,
  "from": "noreply@example.com",
  "recipients": ["alice@example.com", "manager@example.com"],
  "subject": "Order Confirmed"
}
```

## Usage Example

```go
def, err := workflow.NewBuilder("notify-email", "Email Notification").
	Config("smtpHost", "smtp.example.com").
	AddInitial("start", model.TriggerTypeCodes.MANUAL).
	AddTask("send-email", smtptask.TaskName,
		workflow.WithSmtpConfig(model.SmtpTaskConfig{
			Host:        "{{config.smtpHost}}",
			Port:        587,
			User:        "mailer",
			Password:    "{{ctx.smtpPassword}}",
			UseTLS:      false,
			From:        "noreply@example.com",
			To:          []string{"{{step.email}}"},
			Subject:     "Order {{ctx.orderId}} Confirmed",
			Body:        "<h1>Thank you, {{step.name}}!</h1>",
			ContentType: "text/html",
		}),
		workflow.WithRetry(2, time.Second),
	).
	AddFinal("end").
	Chain("start", "send-email", "end").
	Build()
```

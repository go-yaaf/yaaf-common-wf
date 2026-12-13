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

## Configuration Variables

Server credentials and `from` can be shared in **workflow `Config`**, while `to`, `subject`, and `body` are typically set per **step `Config`**.

### Server & Transport

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `smtptask.ConfigHost` | `smtpHost` | `string` | Yes | SMTP server hostname |
| `smtptask.ConfigPort` | `smtpPort` | `int` | No | `587` (port `465` automatically enables implicit TLS) |
| `smtptask.ConfigUsername` | `smtpUsername` | `string` | No | SMTP PLAIN auth username |
| `smtptask.ConfigPassword` | `smtpPassword` | `string` | No | SMTP PLAIN auth password |
| `smtptask.ConfigUseTLS` | `smtpUseTls` | `bool` | No | `true` for implicit TLS; otherwise upgrades via STARTTLS if supported |
| `smtptask.ConfigInsecureSkipVerify` | `smtpInsecureSkipVerify` | `bool` | No | `false` (skip TLS cert verification for local dev servers only) |
| `smtptask.ConfigTimeoutSec` | `smtpTimeoutSec` | `int` | No | `30` seconds |

### Message

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `smtptask.ConfigFrom` | `from` | `string` | Yes | Sender email address |
| `smtptask.ConfigTo` | `to` | `string` or `[]string` | Yes | Comma-separated string or list of recipient addresses |
| `smtptask.ConfigCC` | `cc` | `string` or `[]string` | No | CC recipient address(es) |
| `smtptask.ConfigBCC` | `bcc` | `string` or `[]string` | No | BCC recipient address(es) — added to envelope only, never written to MIME headers |
| `smtptask.ConfigSubject` | `subject` | `string` | Yes | Email subject line |
| `smtptask.ConfigBody` | `body` | `string` | No | Message body; if omitted, falls back to the previous step's JSON output |
| `smtptask.ConfigContentType` | `contentType` | `string` | No | `"text/plain; charset=UTF-8"` (use `"text/html; charset=UTF-8"` for HTML) |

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
	Config(smtptask.ConfigHost, "smtp.example.com").
	Config(smtptask.ConfigPort, 587).
	Config(smtptask.ConfigUsername, "mailer").
	Config(smtptask.ConfigPassword, "secret").
	Config(smtptask.ConfigFrom, "noreply@example.com").
	AddTask("send-email", smtptask.TaskName,
		workflow.WithConfig(smtptask.ConfigTo, []string{"alice@example.com"}),
		workflow.WithConfig(smtptask.ConfigSubject, "Order Confirmed"),
		workflow.WithConfig(smtptask.ConfigBody, "<h1>Thank you!</h1>"),
		workflow.WithConfig(smtptask.ConfigContentType, "text/html; charset=UTF-8"),
		workflow.WithRetry(2, time.Second),
	).
	Start("send-email").
	Build()
```

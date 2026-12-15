# Notification Tasks (`notify.webhook`, `notify.slack`, `notify.teams`)

Package: `github.com/go-yaaf/yaaf-common-wf/tasks/notify` (`notify`)

Provides three ready-to-use notification tasks for posting alerts and status updates to generic JSON webhooks, Slack Incoming Webhooks, and Microsoft Teams Incoming Webhooks.

## Registration

```go
reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg) // registers "notify.webhook", "notify.slack", and "notify.teams"
```

## Configuration Variables

All string fields (`url`, `headers`, `message`, `text`, `title`, `channel`, `username`, `iconEmoji`, `themeColor`, `summary`) support `{{ctx.XXX}}` (shared workflow context), `{{config.XXX}}` (read-only global config parameters / step config), and `{{step.XXX}}` placeholders.

### Common (All Providers)

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `notify.ConfigURL` | `url` | `string` | Yes (or `endpoint`) | Target webhook URL |
| `notify.ConfigEndpoint` | `endpoint` | `string` | Alias | Alias for `url` |
| `notify.ConfigHeaders` | `headers` | `map[string]string`, `entity.Json`, or `[]string` | No | Additional HTTP headers (e.g. `Authorization`, `X-Signature`) |
| `notify.ConfigTimeoutSec` | `timeoutSec` | `int` | No | `15` seconds |
| `notify.ConfigFailOnErrorStatus` | `failOnErrorStatus` | `bool` | No | `true` — returns a step error when HTTP status `>= 400` |

### Generic Webhook (`notify.webhook`)

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `notify.ConfigPayload` | `payload` | any JSON-serializable value | No | Falls back to the previous step's JSON input if omitted |

### Slack (`notify.slack`)

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `notify.ConfigMessage` / `ConfigText` | `message` / `text` | `string` | Yes (or `blocks`) | Message text (falls back to step JSON input if omitted) |
| `notify.ConfigTitle` | `title` | `string` | No | Bold header prepended to `message` |
| `notify.ConfigChannel` | `channel` | `string` | No | Optional Slack channel override (e.g. `"#alerts"`) |
| `notify.ConfigUsername` | `username` | `string` | No | Optional bot display name |
| `notify.ConfigIconEmoji` | `iconEmoji` | `string` | No | Optional emoji icon (e.g. `":rocket:"`) |
| `notify.ConfigBlocks` | `blocks` | `[]any` | No | Slack Block Kit blocks array |

### Microsoft Teams (`notify.teams`)

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `notify.ConfigMessage` / `ConfigText` | `message` / `text` | `string` | Yes (or `title`) | Card body text (falls back to step JSON input if omitted) |
| `notify.ConfigTitle` | `title` | `string` | No | MessageCard title |
| `notify.ConfigThemeColor` | `themeColor` | `string` | No | `"0076D7"` (6-digit hex color) |
| `notify.ConfigSummary` | `summary` | `string` | No | Defaults to `title` or `message` |

## Output JSON Schema

```json
{
  "provider": "slack",
  "sent": true,
  "statusCode": 200,
  "response": "ok"
}
```

## Usage Example

```go
def, err := workflow.NewBuilder("deploy-alert", "Deploy Alert").
	AddFork("notify-all").
	AddTask("slack", notify.TaskSlack,
		workflow.WithConfig(notify.ConfigURL, "https://hooks.slack.com/services/..."),
		workflow.WithConfig(notify.ConfigTitle, "Deployment Complete"),
		workflow.WithConfig(notify.ConfigMessage, "v2.4.0 is live in production."),
		workflow.WithRetry(2, time.Second),
	).
	AddTask("teams", notify.TaskTeams,
		workflow.WithConfig(notify.ConfigURL, "https://outlook.office.com/webhook/..."),
		workflow.WithConfig(notify.ConfigTitle, "Deployment Complete"),
		workflow.WithConfig(notify.ConfigMessage, "v2.4.0 is live in production."),
		workflow.WithConfig(notify.ConfigThemeColor, "2EB886"),
	).
	AddJoin("done").
	Start("notify-all").
	Connect("notify-all", "slack").
	Connect("notify-all", "teams").
	Connect("slack", "done").
	Connect("teams", "done").
	Build()
```

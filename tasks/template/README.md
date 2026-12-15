# Template Render Task (`template.render`)

Package: `github.com/go-yaaf/yaaf-common-wf/tasks/template` (`templatetask`)

Renders a Go `text/template` or `html/template` string using the previous step's JSON input, the workflow's runtime `GlobalContext`, and the merged workflow/step `Config`.

## Registration

```go
reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg) // registers "template.render"
```

## Configuration Variables

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `templatetask.ConfigTemplate` | `template` | `string` | Yes | Go template string |
| `templatetask.ConfigFormat` | `format` | `string` | No | `"text"` (`text/template`) or `"html"` (`html/template` with automatic HTML escaping) |
| `templatetask.ConfigParseJSON` | `parseJson` | `bool` | No | `false` — when `true`, validates and outputs the rendered string directly as raw JSON |
| `templatetask.ConfigOutputField` | `outputField` | `string` | No | `"rendered"` — key name in the output JSON object when `parseJson` is `false` |

## Template Data Model

Templates receive a `TemplateData` struct with three fields, and also support `{{ctx.XXX}}` / `{{config.XXX}}` / `{{step.XXX}}` placeholders:

* `.Input` — parsed JSON input from the previous step (e.g. `{{.Input.orderId}}`)
* `.Context` — snapshot of the shared mutable workflow `Context` (`ctx.XXX`, e.g. `{{.Context.traceId}}` or `{{ctx.traceId}}`)
* `.Config` — merged read-only workflow `Config` parameters (`[]Tuple[string, string]`, `config.XXX`) and step `Config` variables (e.g. `{{.Config.companyName}}` or `{{config.companyName}}`)

## Output JSON

* When `parseJson` is `false` (default): `{"rendered": "<rendered string>"}` (or `{ "<outputField>": "..." }`).
* When `parseJson` is `true`: the rendered JSON value directly (e.g. `{"text": "Order ORD-1 shipped"}`).

## Usage Example

```go
def, err := workflow.NewBuilder("render-email", "Render Email").
	Config("company", "Acme Corp").
	AddTask("render", templatetask.TaskName,
		workflow.WithConfig(templatetask.ConfigFormat, "html"),
		workflow.WithConfig(templatetask.ConfigTemplate,
			"<h1>{{.Config.company}}</h1><p>Order {{.Input.orderId}} confirmed for {{.Input.customer}}.</p>"),
		workflow.WithConfig(templatetask.ConfigOutputField, "body"),
	).
	Start("render").
	Build()
```

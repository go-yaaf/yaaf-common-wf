# JSON Mapper Task (`json.map`)

Package: `github.com/go-yaaf/yaaf-common-wf/tasks/jsonmap` (`jsonmap`)

Reshapes, extracts, renames, and combines fields from the step's JSON input, the workflow's runtime `GlobalContext`, and step/workflow `Config` into a new JSON object for downstream steps.

## Registration

```go
reg := workflow.NewTaskRegistry()
tasks.MustRegisterAll(reg) // registers "json.map"
```

## Configuration Variables

| Constant | Key | Type | Required | Default / Behavior |
| --- | --- | --- | --- | --- |
| `jsonmap.ConfigMapping` | `mapping` | `entity.Json` / `map[string]any` | Yes | Output object template; nested maps and slices are resolved recursively |
| `jsonmap.ConfigIncludeUnmapped` | `includeUnmapped` | `bool` | No | `false` — when `true`, copies all top-level input fields first and overlays mapped keys |

## Expression Syntax

Inside `mapping`, string values with the following prefixes are dynamically resolved; all other values are copied as literals:

| Expression | Source | Example |
| --- | --- | --- |
| `"$"` | Entire parsed step JSON input | `"rawPayload": "$"` |
| `"$.<dot.path>"` | Field in step JSON input | `"orderId": "$.body.id"` |
| `"ctx.<dot.path>"` (or `"$ctx.<dot.path>"`) | Attribute in shared workflow `Context` | `"traceId": "ctx.traceId"` |
| `"config.<dot.path>"` (or `"$cfg.<dot.path>"`) | Read-only global `Config` parameter / step `Config` | `"env": "config.environment"` |
| Any other value | Literal constant (`string`, `int`, `bool`, etc.) | `"source": "workflow"` |

## Usage Example

```go
def, err := workflow.NewBuilder("map-order", "Map Order").
	Config("environment", "production").
	AddTask("reshape", jsonmap.TaskName,
		workflow.WithConfig(jsonmap.ConfigMapping, entity.Json{
			"orderId": "$.body.id",
			"total":   "$.body.amount",
			"traceId": "ctx.traceId",
			"meta": entity.Json{
				"env":    "config.environment",
				"source": "checkout",
			},
		}),
	).
	Start("reshape").
	Build()
```

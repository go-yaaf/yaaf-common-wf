# Database Task (`db.query`)

Executes parameterized SQL queries (`QUERY`) and write commands (`EXEC`) **strictly** against a host-injected `github.com/go-yaaf/yaaf-common/database.IDatabase`.

Arbitrary per-step DSN/driver overrides are intentionally disallowed so workflow definitions can only query the database configured by the host application (`workflow.WithTaskDatabase`, falling back to `workflow.WithDatabase`).

## Configuration (`model.DbTaskConfig`)

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `operation` | `string` | `"QUERY"` | `"QUERY"` (returns `rows` / `row`) or `"EXEC"` (returns `rowsAffected`). |
| `query` | `string` | *(required)* | Parameterized SQL query/command (`$1, $2` or `?` depending on the host `IDatabase`). |
| `params` | `[]string` | `[]` | Positional arguments bound safely via `workflow.ResolveValuePlaceholders` (preserving native numbers/booleans/strings). |
| `singleRow` | `bool` | `false` | When `true`, returns only `row` (first row) instead of the full `rows` slice. |
| `failOnEmpty` | `bool` | `false` | Fail the step if `QUERY` returns 0 rows. |
| `timeoutSec` | `int` | `30` | Optional query timeout setting stored with the step config. |

## Host Dependency Injection

```go
// Recommended: let the engine pass WithTaskDatabase (or fall back to WithDatabase):
reg.MustRegister(dbtask.TaskName, dbtask.Task)

// Or bind a specific host IDatabase directly to the task:
reg.MustRegister(dbtask.TaskName, dbtask.New(hostDatabase))
```

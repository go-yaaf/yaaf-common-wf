# Database Task (`db.query`)

Executes parameterized SQL queries (`QUERY`) and write commands (`EXEC`) against PostgreSQL, SQLite, or an injected `github.com/go-yaaf/yaaf-common/database.IDatabase`.

## Configuration (`model.DbTaskConfig`)

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `driver` | `string` | `"yaaf"` | `"yaaf"` (injected `IDatabase` or default SQLite), `"postgres"`, or `"sqlite"`. |
| `dsn` | `string` | `""` | Database connection string (e.g. `{{config.dbUrl}}`). When omitted and `IDatabase` is not injected, uses a shared in-memory SQLite DB. |
| `operation` | `string` | `"QUERY"` | `"QUERY"` (returns `rows` / `row`) or `"EXEC"` (returns `rowsAffected`). |
| `query` | `string` | *(required)* | Parameterized SQL query/command (`$1, $2` for Postgres; `?` for SQLite). |
| `params` | `[]string` | `[]` | Positional arguments bound safely via `workflow.ResolveValuePlaceholders` (preserving native numbers/booleans/strings). |
| `singleRow` | `bool` | `false` | When `true`, returns only `row` (first row) instead of the full `rows` slice. |
| `failOnEmpty` | `bool` | `false` | Fail the step if `QUERY` returns 0 rows. |
| `timeoutSec` | `int` | `30` | Query execution timeout in seconds. |

## Host Dependency Injection

```go
reg.MustRegister(dbtask.TaskName, dbtask.New(hostDatabase))
// or using a *sql.DB directly:
reg.MustRegister(dbtask.TaskName, dbtask.NewWithSQL(sqlDB))
```

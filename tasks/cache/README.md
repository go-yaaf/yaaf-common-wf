# Cache Task (`cache.op`)

Performs key-value, distributed lock (`SETNX`), and hash operations against `github.com/go-yaaf/yaaf-common/database.IDataCache` (Redis, Aerospike, or InMemoryDataCache).

## Configuration (`model.CacheTaskConfig`)

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `operation` | `string` | `"GET"` | `"GET"`, `"SET"`, `"SETNX"`, `"DELETE"`, `"EXISTS"`, `"HGET"`, `"HSET"`, `"HDEL"`. |
| `key` | `string` | *(required)* | Cache key (supports `{{...}}`). |
| `field` | `string` | `""` | Hash field name (required for `HGET`, `HSET`, `HDEL`). |
| `value` | `string` | step input JSON | Value to store for `SET`, `SETNX`, or `HSET`. Defaults to step input JSON if omitted. |
| `ttlSec` | `int` | `0` | Optional key expiration TTL in seconds (`0` = no expiration). |
| `failOnMiss` | `bool` | `false` | Fail the step when `GET` or `HGET` does not find the key/field. |

## Host Dependency Injection

```go
reg.MustRegister(cachetask.TaskName, cachetask.New(hostDataCache))
```

If initialized with `cachetask.New(nil)` (or `tasks.RegisterAll`), a shared in-memory `IDataCache` is used automatically.

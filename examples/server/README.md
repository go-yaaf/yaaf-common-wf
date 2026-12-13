# Workflow REST Server Example (`examples/server`)

A standalone workflow server backed by `yaaf-common`'s `database.NewInMemoryDatabase()` and `store/yaafdb`, exposing a CORS-enabled REST API (using `yaaf-common/rest` response envelopes) for a frontend to **build**, **validate**, **run**, and **monitor** workflows.

## Running the Server

```bash
go run ./examples/server -port 8080
# or via environment variable:
PORT=8080 go run ./examples/server
```

On startup, the server registers all predefined tasks (`http.request`, `smtp.send`, `json.map`, `template.render`, `notify.webhook`, `notify.slack`, `notify.teams`), demo tasks (`demo.*`), and seeds two sample workflows:
* `sample-math` — sequential pipeline (`demo.double` → `demo.addTen`)
* `sample-order` — conditional routing + parallel fork/join + `json.map` + `template.render`

---

## REST API Reference

All entity/list/action responses follow `github.com/go-yaaf/yaaf-common/rest` envelopes (`EntityResponse`, `EntitiesResponse`, `ActionResponse`, `BaseRestResponse`).

### Health & Task Catalog

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/health` | Server health & version (`ActionResponse`) |
| `GET` | `/api/v1/tasks` | Registered task names, `stepTypes`, and `statusCodes` for frontend builders |

### Workflow Definitions (`/api/v1/workflows`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/workflows?search=&page=1&size=100` | List workflow definitions |
| `GET` | `/api/v1/workflows/{id}` | Get workflow definition by ID |
| `POST` | `/api/v1/workflows` | Create a new workflow definition |
| `PUT` | `/api/v1/workflows/{id}` | Update an existing workflow definition |
| `DELETE` | `/api/v1/workflows/{id}` | Delete a workflow definition |
| `POST` | `/api/v1/workflows/validate` | Validate a draft workflow definition (structure, DAG cycles, task registry) without saving |
| `POST` | `/api/v1/workflows/{id}/run` | Run workflow synchronously; request body is input JSON; returns `WorkflowInstance` |
| `POST` | `/api/v1/workflows/{id}/start` | Start workflow asynchronously; returns `202 Accepted` with `instanceId` in `data` |

### Workflow Instances & Monitoring (`/api/v1/instances`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/instances?workflowId=&status=&page=1&size=100` | List/filter workflow instances (`status`: `1`=PENDING, `2`=RUNNING, `3`=COMPLETED, `4`=FAILED, `5`=CANCELED) |
| `GET` | `/api/v1/instances/{id}` | Get full instance details including `steps` (`[]StepInstance`), `context`, `input`, `output`, and `error` |
| `POST` | `/api/v1/instances/{id}/cancel` | Cancel an actively running workflow instance |
| `DELETE` | `/api/v1/instances/{id}` | Delete an instance record |

---

## Quick `curl` Examples

```bash
# List available tasks & enum codes for the UI builder
curl -s http://localhost:8080/api/v1/tasks | jq

# List seeded workflow definitions
curl -s http://localhost:8080/api/v1/workflows | jq

# Run the seeded sample-order workflow synchronously
curl -s -X POST http://localhost:8080/api/v1/workflows/sample-order/run \
  -H "Content-Type: application/json" \
  -d '{"orderId":"ORD-101","amount":149.99}' | jq

# List completed workflow instances
curl -s "http://localhost:8080/api/v1/instances?workflowId=sample-order&status=3" | jq
```

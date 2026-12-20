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
| `POST` | `/api/v1/workflows/{id}/debug` | Start interactive debug session for workflow `{id}`; returns `DebugSnapshot` |

### Workflow Templates (`/api/v1/templates`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/templates?category=&vendor=&search=&page=1&size=100` | List workflow templates (`category`: `Event`, `Alert`, `Insight`, `Action`) |
| `GET` | `/api/v1/templates/{id}` | Get workflow template by ID |
| `POST` | `/api/v1/templates` | Create a new workflow template |
| `PUT` | `/api/v1/templates/{id}` | Update an existing workflow template |
| `DELETE` | `/api/v1/templates/{id}` | Delete a workflow template |

### Interactive Workflow Debugger (`/api/v1/debug`)

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/v1/debug` | Start a debug session for a draft `definition` or saved `workflowId` |
| `GET` | `/api/v1/debug` | List active and recent debug session snapshots |
| `GET` | `/api/v1/debug/{id}` | Get current debug snapshot (including `pausedStep` and `instance` trace) |
| `POST` | `/api/v1/debug/{id}/step` | Step over paused step (supports optional `input`, `context`, and `mockOutput`/`hasMock`) |
| `POST` | `/api/v1/debug/{id}/continue` | Resume execution until next breakpoint or completion |
| `PUT` | `/api/v1/debug/{id}/breakpoints` | Replace active breakpoints (`{"breakpoints": ["stepId"]}`) |
| `DELETE` | `/api/v1/debug/{id}` | Abort and remove debug session |

### Workflow Instances & Monitoring (`/api/v1/instances`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/instances?workflowId=&status=&page=1&size=100` | List/filter workflow instances (`status`: `1`=PENDING, `2`=RUNNING, `3`=COMPLETED, `4`=FAILED, `5`=CANCELED, `6`=PAUSED) |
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

---

## Configuration & Database Injection

All settings can be injected via environment variables (or CLI flags `-port`, `-ui-dir`, `-db-uri`, `-seed`):

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8080` | HTTP listener port (injected automatically by Google Cloud Run) |
| `UI_DIR` | `examples/ui/dist/yaaf-wf-ui/browser` | Path to built Angular UI assets served at `/` (`/app/ui` inside Docker) |
| `DATABASE_URI` | `""` (in-memory) | Workflow DB URI (`postgresql://user:pass@host:5432/db?sslmode=require`, or empty/`memory` for in-memory) |
| `RDS_INSTANCE_NAME` | `""` | Optional Google Cloud SQL connection name (`project:region:instance`) for Cloud SQL Go Connector |
| `MAX_DB_CONNECTIONS` | `10` | Maximum PostgreSQL connection pool size |
| `DATACACHE_URI` | `""` (in-memory) | Optional Redis URI (`redis://...` or `rediss://...`) for `cache.op` tasks |
| `MESSAGING_URI` | `""` (in-memory) | Optional Redis URI (`redis://...` or `rediss://...`) for `mq.publish` and DB change events |
| `WF_SHARD_KEY` | `""` | Optional tenant/shard key passed to `yaafdb.WithShardKey` |
| `SEED_DATA` | `true` | Idempotently seed starter workflows and templates on startup (`false` disables seeding) |
| `SCHEDULER_ENABLED` | `true` | Enable built-in `TIME` workflow scheduler (`false` if triggering via external Cloud Scheduler) |
| `LOG_LEVEL` | `INFO` | Logger threshold (`DEBUG`, `INFO`, `WARN`, `ERROR`) |
| `LOG_JSON_FORMAT` | `true` | Emit Cloud Run / Cloud Logging structured JSON logs (`severity`, `message`) |

---

## Docker Build & Docker Hub (`examples/server/build`)

The multi-stage [build/Dockerfile](build/Dockerfile) compiles the Angular 21 + PrimeNG 21 frontend, compiles a static `linux/amd64` Go server binary, and packages both into a minimal non-root Alpine container running `/app/yaaf-wf-server` with UI assets at `/app/ui`.

Run commands from the **repository root**:

```bash
# Build a linux/amd64 image compatible with Cloud Run (e.g. from Apple Silicon Mac)
DOCKER_USER=yourdockerhubuser TAG=v1.0.0 ./examples/server/build/build.sh

# Run locally with an external PostgreSQL database
docker run --rm -p 8080:8080 \
  -e DATABASE_URI="postgresql://workflow:secret@host.docker.internal:5432/yaaf_wf?sslmode=disable" \
  yourdockerhubuser/yaaf-wf-server:v1.0.0

# Build and push directly to Docker Hub
docker login
PUSH=true DOCKER_USER=yourdockerhubuser TAG=v1.0.0 ./examples/server/build/build.sh
```

---

## Deploying to Google Cloud Run

Deployment is done by the manually triggered GitHub Actions workflow `.github/workflows/deploy-wf-server-cloudrun.yml` (**Actions → Deploy Workflow Server to Cloud Run → Run workflow**, then enter the image tag, e.g. `1.0.42`). Images are built and pushed by `.github/workflows/docker-build-publish.yml`.

```bash
# Store DATABASE_URI securely in Secret Manager, then set the DB_SECRET_NAME repository variable to its name
printf 'postgresql://workflow:PASSWORD@/yaaf_wf?host=/cloudsql/PROJECT:REGION:INSTANCE&sslmode=disable' | \
  gcloud secrets create yaaf-wf-db-uri --data-file=-
```

Configure these under **Settings → Secrets and variables → Actions** (repository level):

| Name | Kind | Required | Description |
| --- | --- | --- | --- |
| `GCP_PROJECT_ID` | Variable | Yes | Google Cloud project ID |
| `GCP_WORKLOAD_IDENTITY_PROVIDER` + `GCP_SERVICE_ACCOUNT` | Secrets | One auth method | Workload Identity Federation (recommended) |
| `GCP_SA_KEY` | Secret | One auth method | Service account key JSON |
| `GCP_REGION` | Variable | No | Default `us-central1` |
| `CLOUDRUN_SERVICE_NAME` | Variable | No | Default `poc-workflow` |
| `DOCKER_IMAGE` | Variable | No | Default `shieldiot/poc-workflow` (deployed as `docker.io/<image>:<tag>`) |
| `CLOUDRUN_IMAGE_REPO` | Variable | No | Artifact Registry repo mirroring Docker Hub (deployed as `<repo>:<tag>`) |
| `DB_SECRET_NAME` | Variable | No | Secret Manager secret holding `DATABASE_URI` (recommended) |
| `DATABASE_URI` | Secret | No | Plain `DATABASE_URI`, used only when `DB_SECRET_NAME` is empty |
| `RDS_INSTANCE_NAME` | Variable | No | Cloud SQL instance connection name (`project:region:instance`) |
| `TASK_DATABASE_URI`, `DATACACHE_URI`, `MESSAGING_URI` | Secrets | No | Task backends for `db.query`, `cache.op`, `mq.publish` |
| `SEED_DATA`, `SCHEDULER_ENABLED`, `LOG_LEVEL`, `LOG_JSON_FORMAT` | Variables | No | Defaults `true`, `true`, `INFO`, `true` |

Each deploy fully replaces the service's environment variables and secrets with the values above.


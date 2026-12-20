# YAAF Workflow Designer (`examples/ui`)

Visual drag-and-drop workflow designer, validator, debugger, and execution monitor built with Angular 21 + PrimeNG 21 + `@foblex/flow`, served by a dedicated Node.js + Express + `http-proxy-middleware` backend.

## Architecture

- **Angular Client (`src/`)**: Sends all REST requests to relative `/api/v1/*` paths without hardcoding any backend host/port.
- **Dedicated Node.js UI Server (`server.mjs`)**:
  - Serves the built Angular bundle (`dist/yaaf-wf-ui/browser`) with SPA deep-link fallback.
  - Exposes `GET /ui/health` for UI container readiness checks.
  - Proxies `/api/*` (and `/health` + WebSockets) using `http-proxy-middleware` to the workflow server URL injected via `WORKFLOW_SERVICE_URL`.

## Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `WORKFLOW_SERVICE_URL` | `http://localhost:8080` | Base URL of the Go workflow server (`WORKFLOW_API_URL` is also accepted as a fallback alias). |
| `PORT` | `3000` | HTTP port for the Node.js UI server. |
| `HOST` | `0.0.0.0` | Network interface to bind. |
| `UI_DIST_DIR` | `./dist/yaaf-wf-ui/browser` | Path to compiled Angular static assets. |
| `PROXY_TIMEOUT_MS` | `30000` | Proxy request/upstream timeout in milliseconds. |

## Running Locally

1. Start the Go workflow REST server:
   ```bash
   go run ./examples/server -port 8080
   ```
2. Build and start the dedicated Node.js UI backend pointing at the workflow server:
   ```bash
   cd examples/ui
   WORKFLOW_SERVICE_URL=http://localhost:8080 PORT=3000 npm run start:server
   ```
   *(If the Angular UI is already built, run `WORKFLOW_SERVICE_URL=http://localhost:8080 PORT=3000 npm run serve`.)*
3. Open http://localhost:3000.

### Angular Dev Server Mode (`ng serve`)

`proxy.conf.js` reads the same `WORKFLOW_SERVICE_URL` env var when running `ng serve`:
```bash
cd examples/ui
WORKFLOW_SERVICE_URL=http://localhost:8080 npm start
```

## Testing the Node.js Proxy Server

```bash
cd examples/ui
npm run test:server
```

## Docker Usage

Build and run the UI backend independently from the workflow server:
```bash
docker build -t yaaf-wf-ui ./examples/ui
docker run -p 3000:3000 -e WORKFLOW_SERVICE_URL=http://host.docker.internal:8080 yaaf-wf-ui
```

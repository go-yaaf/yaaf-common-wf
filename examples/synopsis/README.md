# Cyber Attack Kill-Chain Synopsis (`examples/synopsis`)

An interactive graphical visualization demonstrating how raw network traffic events and behavioral anomalies are correlated by a `yaaf-common-wf` parallel workflow into an evolving **cybersecurity attack kill chain**.

## What It Demonstrates

1. **Port Scan & Discovery (`Reconnaissance`)**: An external scanner probes a monitored target device (`iot-cam-warehouse-04` at `10.24.8.42`) and discovers open service port `2323/tcp`.
2. **Exploit & Illegal/Rogue DNS (`Initial Access / C2`)**: Exploiting the open port forces the device to bypass corporate DNS (`10.24.1.53`) and query an unapproved external DNS resolver (`91.215.85.19`) for `stage2.cdn-update-sync.xyz`.
3. **Malicious Code Download (`Delivery / Execution`)**: Guided by the rogue DNS response, the device fetches and executes an untrusted ARMv7 ELF payload (`http://45.155.205.88/arm7/bot-loader.elf`).
4. **Behavioral Pattern Shift (`Discovery & Staging`)**: After execution, the device departs from its 30-day RTSP baseline profile—probing internal peers, pulling archival data, and opening a non-standard TLS/JA3 C2 channel.
5. **Data Exfiltration (`Exfiltration`)**: Sustained encrypted outbound transfer (`186.4 MB`) flows to external malicious actor `194.26.135.112:443`.

## Architecture

- **Correlation Workflow ([pipeline.go](file:///Users/mottyc/go/src/github.com/go-yaaf/yaaf-common-wf/examples/synopsis/pipeline.go))**: Uses `yaaf-common-wf` (`workflow.NewBuilder`, `AddFork`, `AddJoin`, `yaafdb.NewStore`, `workflow.Engine`) to execute telemetry ingestion, parallel recon/delivery and behavioral-shift/exfiltration correlation branches, topology graph synthesis, and risk scoring.
- **Built-in Scenarios ([scenarios.go](file:///Users/mottyc/go/src/github.com/go-yaaf/yaaf-common-wf/examples/synopsis/scenarios.go))**: Includes the flagship Edge/IoT compromise, a Corporate Workstation DNS-tunneling/SQL-exfiltration attack, and an early-blocked DMZ port scan.
- **Embedded Interactive UI ([web/](file:///Users/mottyc/go/src/github.com/go-yaaf/yaaf-common-wf/examples/synopsis/web/index.html))**: Served via `//go:embed web/*` with timeline playback (`Play`, `Step Forward`, `Step Back`, scrubber), interactive SVG topology graph, log-scale behavioral baseline vs. observed traffic chart, MITRE ATT&CK & IOC inspector, filterable event log, and a `Workflow Trace` modal showing the live `yaaf-common-wf` execution.

## Running

From the repository root:

```bash
go run ./examples/synopsis
```

Open http://localhost:8090 in your browser (or pass `-port 9090` to change the port).

To run unit tests:

```bash
go test -race -count=1 ./examples/synopsis
```

## Docker

The web UI is embedded in the binary, so the image is a single static server. Build from the repository root (the example imports `model/`, `workflow/` and `store/`):

```bash
docker build -f examples/synopsis/Dockerfile -t yaaf-wf-synopsis .
docker run --rm -p 8090:8090 yaaf-wf-synopsis
```

Open http://localhost:8090. The listening port is taken from the `PORT` environment variable (default `8090`), so the image runs as-is on Google Cloud Run:

```bash
docker run --rm -e PORT=9090 -p 9090:9090 yaaf-wf-synopsis
```

### CI publishing

`.github/workflows/deploy-wf-synopsis-dockerhub.yml` builds and pushes the image to Docker Hub on pushes to `main` and `v*` tags that touch the example or the engine packages, or manually via **Actions → Build and Publish Synopsis docker image to Docker Hub → Run workflow**.

Tags published: `${VERSION_PREFIX}.${run_number}` (e.g. `1.0.42`), `latest` (on `main`), semver tags on `v*` tags, and `sha-<commit>`.

Configure under **Settings → Secrets and variables → Actions** (repository level):

| Name | Kind | Required | Description |
| --- | --- | --- | --- |
| `DOCKERHUB_USERNAME` | Secret | Yes | Docker Hub user or organization |
| `DOCKERHUB_TOKEN` | Secret | Yes | Docker Hub access token with Read & Write scope |
| `SYNOPSIS_DOCKER_IMAGE` | Variable | No | Target image, default `shieldiot/poc-synopsis` |
| `VERSION_PREFIX` | Variable | No | Version prefix, default `1.0` |

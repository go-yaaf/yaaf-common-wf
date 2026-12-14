# YAAF Workflow Designer (Angular 21 + `@foblex/flow`)

Visual drag-and-drop workflow designer, validator, and execution monitor for `examples/server`.

## Running Locally

1. Start the Go workflow REST server:
   ```bash
   go run ./examples/server -port 8080
   ```
2. Start the Angular 21 UI:
   ```bash
   cd examples/ui
   npm start
   ```
3. Open `http://localhost:4200`.

## Features

* **Drag-and-Drop Palette (`fExternalItem`)**: Drag Start triggers, End, `FORK`, `JOIN`, and any registered task (loaded dynamically from `GET /api/v1/tasks`) onto the canvas.
* **Interactive Wiring (`@foblex/flow`)**: Drag from any node's right output port to another node's left input port to create workflow-level `Transition`s. Click an edge to set `condition` expressions (e.g. `amount > 100`) or mark it as `isDefault`.
* **Properties Inspector**: Edit workflow metadata & global `config`, or click any step to configure `task`, `delayMs`, `timeoutMs`, `maxRetries`, `retryDelayMs`, step `config`, `setContext`, and `startStepId`.
* **Layout Persistence**: Node positions are saved in `WorkflowDefinition.props.layout` (using `BaseEntityEx.Props`). Workflows without saved coordinates are automatically arranged via a left-to-right DAG layout.
* **Run & Monitor Drawer**: Execute workflows directly against `POST /api/v1/workflows/{id}/run`, inspect final JSON output and per-step `StepInstance` timings, and see step statuses highlighted on the canvas.

package main

import (
	"context"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/tasks"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Application hosts the in-memory IDatabase, workflow engine, service layer, and REST server.
type Application struct {
	db      database.IDatabase
	store   *yaafdb.Store
	engine  *workflow.Engine
	service *WorkflowService
	server  *RestServer
}

// NewApplication wires all server components and seeds demo tasks and workflows (API only).
func NewApplication() (*Application, error) {
	return NewApplicationWithUI("")
}

// NewApplicationWithUI wires all server components, seeds demo workflows, and optionally
// mounts the compiled Angular UI from uiDir on "/".
func NewApplicationWithUI(uiDir string) (*Application, error) {
	db, err := database.NewInMemoryDatabase()
	if err != nil {
		return nil, err
	}

	wfStore, err := yaafdb.NewStore(db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := wfStore.InitDDL(); err != nil {
		_ = db.Close()
		return nil, err
	}

	reg := workflow.NewTaskRegistry()
	if err := tasks.RegisterAll(reg); err != nil {
		_ = db.Close()
		return nil, err
	}

	engine, err := workflow.NewEngine(reg, wfStore)
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	svc := NewWorkflowService(wfStore, reg, engine)
	if err := seedSampleWorkflows(context.Background(), svc); err != nil {
		_ = db.Close()
		return nil, err
	}

	restSrv := NewRestServer().AddEndpoints(
		NewHealthEndpoint(),
		NewTasksEndpoint(svc),
		NewWorkflowsEndpoint(svc),
		NewInstancesEndpoint(svc),
	).MountStaticUI(uiDir)

	return &Application{
		db:      db,
		store:   wfStore,
		engine:  engine,
		service: svc,
		server:  restSrv,
	}, nil
}

// Start starts the REST server on the given port.
func (app *Application) Start(port int) error {
	return app.server.Start(port)
}

// Close gracefully shuts down the HTTP server and closes the database.
func (app *Application) Close(ctx context.Context) error {
	_ = app.server.Shutdown(ctx)
	return app.db.Close()
}

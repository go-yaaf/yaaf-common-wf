package main

import (
	"context"
	"embed"

	wfserver "github.com/go-yaaf/yaaf-common-wf/server"
)

//go:embed templates/*.json templates/*.png
var embeddedTemplateFS embed.FS

// Application is a minimal host container wrapping the reusable workflow server library
// (github.com/go-yaaf/yaaf-common-wf/server) and a standalone Gin web server.
type Application struct {
	wfServer *wfserver.WorkflowServer
	server   *wfserver.RestServer
}

// NewApplication wires the server with an in-memory database and starter data (API only).
func NewApplication() (*Application, error) {
	return NewApplicationWithUI("")
}

// NewApplicationWithUI wires the server with an in-memory database, starter data,
// and optionally mounts the compiled Angular UI from uiDir on "/".
func NewApplicationWithUI(uiDir string) (*Application, error) {
	return NewApplicationWithConfig(ServerConfig{
		UIDir:           uiDir,
		SeedData:        true,
		EnableScheduler: true,
	})
}

// NewApplicationWithConfig builds the reusable WorkflowServer with this container's embedded
// templates folder and exposes all workflow REST endpoints via Gin / yaaf-common-net/web.
func NewApplicationWithConfig(cfg ServerConfig) (*Application, error) {
	wfSrv, err := wfserver.NewWorkflowServer(wfserver.Config{
		DatabaseURI:           cfg.DatabaseURI,
		InstanceDatabase:      cfg.InstanceDatabase,
		InstanceDatabaseURI:   cfg.InstanceDatabaseURI,
		TaskDatabase:          cfg.TaskDatabase,
		TaskDatabaseURI:       cfg.TaskDatabaseURI,
		TaskMessageBus:        cfg.TaskMessageBus,
		MessagingURI:          cfg.MessagingURI,
		TaskDataCache:         cfg.TaskDataCache,
		DataCacheURI:          cfg.DataCacheURI,
		ShardKey:              cfg.ShardKey,
		SeedWorkflows:         cfg.SeedData,
		SeedTemplates:         cfg.SeedData,
		TemplateFS:            embeddedTemplateFS,
		TemplateDir:           "templates",
		EnableScheduler:       cfg.EnableScheduler,
		EnableTriggerListener: true,
	})
	if err != nil {
		return nil, err
	}

	var restOpts []wfserver.RestServerOption
	if len(cfg.CORSAllowedOrigins) > 0 {
		restOpts = append(restOpts, wfserver.WithAllowedOrigins(cfg.CORSAllowedOrigins...))
	}
	restSrv := wfserver.NewRestServer(restOpts...).
		AddRESTEndpoints(wfserver.NewHealthEndpoint()).
		AddRESTEndpoints(wfserver.NewListOfWorkflowRestEndPoints(wfSrv.Service())...).
		MountStaticUI(cfg.UIDir)

	return &Application{
		wfServer: wfSrv,
		server:   restSrv,
	}, nil
}

// Start starts the Gin web server on the given port.
func (app *Application) Start(port int) error {
	return app.server.Start(port)
}

// Close gracefully shuts down the HTTP server and workflow engine.
func (app *Application) Close(ctx context.Context) error {
	_ = app.server.Shutdown(ctx)
	return app.wfServer.Close(ctx)
}

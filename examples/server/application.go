package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-yaaf/yaaf-common-postgresql/postgresql"
	facilities "github.com/go-yaaf/yaaf-common-redis/redis"
	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/logger"
	"github.com/go-yaaf/yaaf-common/messaging"

	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/tasks"
	aitask "github.com/go-yaaf/yaaf-common-wf/tasks/ai"
	cachetask "github.com/go-yaaf/yaaf-common-wf/tasks/cache"
	dbtask "github.com/go-yaaf/yaaf-common-wf/tasks/database"
	httptask "github.com/go-yaaf/yaaf-common-wf/tasks/http"
	"github.com/go-yaaf/yaaf-common-wf/tasks/jsonmap"
	messagingtask "github.com/go-yaaf/yaaf-common-wf/tasks/messaging"
	"github.com/go-yaaf/yaaf-common-wf/tasks/notify"
	smtptask "github.com/go-yaaf/yaaf-common-wf/tasks/smtp"
	templatetask "github.com/go-yaaf/yaaf-common-wf/tasks/template"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Application hosts the configured IDatabase, workflow engine, service layer, and REST server.
type Application struct {
	db      database.IDatabase
	cache   database.IDataCache
	bus     messaging.IMessageBus
	store   *yaafdb.Store
	engine  *workflow.Engine
	service *WorkflowService
	server  *RestServer
}

// NewApplication wires all server components using an in-memory IDatabase and seeds starter data (API only).
func NewApplication() (*Application, error) {
	return NewApplicationWithUI("")
}

// NewApplicationWithUI wires all server components using an in-memory IDatabase, seeds starter data,
// and optionally mounts the compiled Angular UI from uiDir on "/".
func NewApplicationWithUI(uiDir string) (*Application, error) {
	return NewApplicationWithConfig(ServerConfig{
		UIDir:           uiDir,
		SeedData:        true,
		EnableScheduler: true,
	})
}

// NewApplicationWithConfig wires database, optional cache/messaging adapters, store, workflow engine,
// task catalog, optional starter seeding, and REST/static UI server.
func NewApplicationWithConfig(cfg ServerConfig) (*Application, error) {
	var (
		bus   messaging.IMessageBus
		cache database.IDataCache
		db    database.IDatabase
		err   error
	)

	cleanup := func() {
		if db != nil {
			_ = db.Close()
		}
		if cache != nil {
			_ = cache.Close()
		}
		if bus != nil {
			_ = bus.Close()
		}
	}

	if cfg.MessagingURI != "" {
		bus, err = initMessageBus(cfg.MessagingURI)
		if err != nil {
			cleanup()
			return nil, err
		}
	} else {
		bus, err = messaging.NewInMemoryMessageBus()
		if err != nil {
			cleanup()
			return nil, err
		}
	}

	if cfg.DataCacheURI != "" {
		cache, err = initDataCache(cfg.DataCacheURI)
		if err != nil {
			cleanup()
			return nil, err
		}
	}

	db, err = initDatabase(cfg.DatabaseURI, bus)
	if err != nil {
		cleanup()
		return nil, err
	}

	var storeOpts []yaafdb.Option
	if cfg.ShardKey != "" {
		storeOpts = append(storeOpts, yaafdb.WithShardKey(cfg.ShardKey))
	}
	wfStore, err := yaafdb.NewStore(db, storeOpts...)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := wfStore.InitDDL(); err != nil {
		cleanup()
		return nil, err
	}

	reg := workflow.NewTaskRegistry()
	if err := registerServerTasks(reg, db, cache, bus); err != nil {
		cleanup()
		return nil, err
	}

	engineOpts := []workflow.EngineOption{
		workflow.WithMessageBus(bus),
	}
	if cache != nil {
		engineOpts = append(engineOpts, workflow.WithDataCache(cache))
	}
	if cfg.ShardKey != "" {
		engineOpts = append(engineOpts, workflow.WithTriggerShardKey(cfg.ShardKey))
	}
	engine, err := workflow.NewEngine(reg, wfStore, engineOpts...)
	if err != nil {
		cleanup()
		return nil, err
	}

	svc := NewWorkflowService(wfStore, reg, engine)
	if cfg.SeedData {
		if err := seedSampleWorkflows(context.Background(), svc); err != nil {
			cleanup()
			return nil, err
		}
		if err := seedSampleTemplates(context.Background(), svc); err != nil {
			cleanup()
			return nil, err
		}
	}

	if err := engine.StartTriggerListener(context.Background()); err != nil {
		cleanup()
		return nil, err
	}
	if cfg.EnableScheduler {
		if err := engine.StartScheduler(context.Background()); err != nil {
			cleanup()
			return nil, err
		}
	}

	restSrv := NewRestServer().AddEndpoints(
		NewHealthEndpoint(),
		NewTasksEndpoint(svc),
		NewWorkflowsEndpoint(svc),
		NewTemplatesEndpoint(svc),
		NewInstancesEndpoint(svc),
		NewDebugEndpoint(svc),
	).MountStaticUI(cfg.UIDir)

	return &Application{
		db:      db,
		cache:   cache,
		bus:     bus,
		store:   wfStore,
		engine:  engine,
		service: svc,
		server:  restSrv,
	}, nil
}

func initDatabase(uri string, bus messaging.IMessageBus) (database.IDatabase, error) {
	trimmed := strings.TrimSpace(uri)
	lower := strings.ToLower(trimmed)

	switch {
	case trimmed == "" || lower == "memory" || lower == "inmemory":
		logger.Info("Using in-memory workflow database")
		return database.NewInMemoryDatabase()
	case strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://"):
		logger.Info("Connecting to PostgreSQL workflow database: %s", redactURI(trimmed))
		var (
			db  database.IDatabase
			err error
		)
		if bus != nil {
			db, err = postgresql.NewPostgresDatabaseWithMessageBus(trimmed, bus)
		} else {
			db, err = postgresql.NewPostgresDatabase(trimmed)
		}
		if err != nil {
			return nil, fmt.Errorf("connect postgresql database: %w", err)
		}
		if err := db.Ping(5, 2); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("ping postgresql database: %w", err)
		}
		return db, nil
	default:
		return nil, fmt.Errorf("unsupported DATABASE_URI scheme for %q (expected postgresql://, postgres://, or memory)", redactURI(trimmed))
	}
}

func initDataCache(uri string) (database.IDataCache, error) {
	trimmed := strings.TrimSpace(uri)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "redis://") && !strings.HasPrefix(lower, "rediss://") {
		return nil, fmt.Errorf("unsupported DATACACHE_URI scheme for %q (expected redis:// or rediss://)", redactURI(trimmed))
	}
	logger.Info("Connecting to Redis data cache: %s", redactURI(trimmed))
	cache, err := facilities.NewRedisDataCache(trimmed)
	if err != nil {
		return nil, fmt.Errorf("connect redis data cache: %w", err)
	}
	if err := cache.Ping(5, 2); err != nil {
		_ = cache.Close()
		return nil, fmt.Errorf("ping redis data cache: %w", err)
	}
	return cache, nil
}

func initMessageBus(uri string) (messaging.IMessageBus, error) {
	trimmed := strings.TrimSpace(uri)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "redis://") && !strings.HasPrefix(lower, "rediss://") {
		return nil, fmt.Errorf("unsupported MESSAGING_URI scheme for %q (expected redis:// or rediss://)", redactURI(trimmed))
	}
	logger.Info("Connecting to Redis message bus: %s", redactURI(trimmed))
	bus, err := facilities.NewRedisMessageBus(trimmed)
	if err != nil {
		return nil, fmt.Errorf("connect redis message bus: %w", err)
	}
	if err := bus.Ping(5, 2); err != nil {
		_ = bus.Close()
		return nil, fmt.Errorf("ping redis message bus: %w", err)
	}
	return bus, nil
}

func registerServerTasks(reg *workflow.TaskRegistry, db database.IDatabase, cache database.IDataCache, bus messaging.IMessageBus) error {
	mqTask := messagingtask.Task
	if bus != nil {
		mqTask = messagingtask.New(bus)
	}
	dbTask := dbtask.New(db)
	cacheTask := cachetask.Task
	if cache != nil {
		cacheTask = cachetask.New(cache)
	}

	entries := []struct {
		name string
		fn   workflow.TaskFunc
	}{
		{tasks.TaskHTTP, httptask.Task},
		{tasks.TaskSMTP, smtptask.Task},
		{tasks.TaskMessaging, mqTask},
		{tasks.TaskDatabase, dbTask},
		{tasks.TaskCache, cacheTask},
		{tasks.TaskAI, aitask.Task},
		{tasks.TaskJSONMap, jsonmap.Task},
		{tasks.TaskTemplate, templatetask.Task},
		{tasks.TaskWebhook, notify.WebhookTask},
		{tasks.TaskSlack, notify.SlackTask},
		{tasks.TaskTeams, notify.TeamsTask},
	}
	for _, e := range entries {
		if err := reg.Register(e.name, e.fn); err != nil {
			return err
		}
	}
	return nil
}

// Start starts the REST server on the given port.
func (app *Application) Start(port int) error {
	return app.server.Start(port)
}

// Close gracefully shuts down the HTTP server, stops scheduler and trigger listeners, cancels active workflows/debuggers, and closes adapters.
func (app *Application) Close(ctx context.Context) error {
	app.engine.StopScheduler()
	app.engine.StopTriggerListener()
	app.engine.CancelAll()
	_ = app.server.Shutdown(ctx)
	var firstErr error
	if app.db != nil {
		if err := app.db.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if app.cache != nil {
		if err := app.cache.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if app.bus != nil {
		if err := app.bus.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

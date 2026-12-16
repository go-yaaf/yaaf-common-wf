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
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Application hosts the configured IDatabase, workflow engine, service layer, and REST server.
type Application struct {
	db           database.IDatabase
	bus          messaging.IMessageBus
	taskDB       database.IDatabase
	taskBus      messaging.IMessageBus
	taskCache    database.IDataCache
	ownTaskDB    bool
	ownTaskBus   bool
	ownTaskCache bool
	store        *yaafdb.Store
	engine       *workflow.Engine
	service      *WorkflowService
	server       *RestServer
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

// NewApplicationWithConfig wires database, optional cache/messaging/task adapters, store, workflow engine,
// task catalog, optional starter seeding, and REST/static UI server.
func NewApplicationWithConfig(cfg ServerConfig) (*Application, error) {
	var (
		triggerBus   messaging.IMessageBus
		db           database.IDatabase
		taskDB       database.IDatabase
		taskBus      messaging.IMessageBus
		taskCache    database.IDataCache
		ownTaskDB    bool
		ownTaskBus   bool
		ownTaskCache bool
		err          error
	)

	cleanup := func() {
		if ownTaskDB && taskDB != nil {
			_ = taskDB.Close()
		}
		if ownTaskCache && taskCache != nil {
			_ = taskCache.Close()
		}
		if ownTaskBus && taskBus != nil {
			_ = taskBus.Close()
		}
		if db != nil {
			_ = db.Close()
		}
		if triggerBus != nil {
			_ = triggerBus.Close()
		}
	}

	if cfg.TaskMessageBus != nil {
		taskBus = cfg.TaskMessageBus
	} else if strings.TrimSpace(cfg.MessagingURI) != "" {
		taskBus, err = initMessageBus(cfg.MessagingURI)
		if err != nil {
			cleanup()
			return nil, err
		}
		ownTaskBus = true
	}

	// Engine trigger/DB-notification bus: reuse taskBus when available, otherwise use an internal in-memory bus.
	if taskBus != nil {
		triggerBus = taskBus
	} else {
		triggerBus, err = messaging.NewInMemoryMessageBus()
		if err != nil {
			cleanup()
			return nil, err
		}
	}

	if cfg.TaskDataCache != nil {
		taskCache = cfg.TaskDataCache
	} else if strings.TrimSpace(cfg.DataCacheURI) != "" {
		taskCache, err = initDataCache(cfg.DataCacheURI)
		if err != nil {
			cleanup()
			return nil, err
		}
		ownTaskCache = true
	}

	if cfg.TaskDatabase != nil {
		taskDB = cfg.TaskDatabase
	} else if strings.TrimSpace(cfg.TaskDatabaseURI) != "" {
		taskDB, err = initDatabase(cfg.TaskDatabaseURI, taskBus)
		if err != nil {
			cleanup()
			return nil, err
		}
		ownTaskDB = true
	}

	db, err = initDatabase(cfg.DatabaseURI, triggerBus)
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
	if err := tasks.RegisterAll(reg); err != nil {
		cleanup()
		return nil, err
	}

	engineOpts := []workflow.EngineOption{
		workflow.WithMessageBus(triggerBus),
	}
	if taskCache != nil {
		engineOpts = append(engineOpts, workflow.WithDataCache(taskCache), workflow.WithTaskDataCache(taskCache))
	}
	if taskDB != nil {
		engineOpts = append(engineOpts, workflow.WithTaskDatabase(taskDB))
	}
	if taskBus != nil {
		engineOpts = append(engineOpts, workflow.WithTaskMessageBus(taskBus))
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

	var ownedTriggerBus messaging.IMessageBus
	if !ownTaskBus && taskBus == nil {
		ownedTriggerBus = triggerBus
	}

	return &Application{
		db:           db,
		bus:          ownedTriggerBus,
		taskDB:       taskDB,
		taskBus:      taskBus,
		taskCache:    taskCache,
		ownTaskDB:    ownTaskDB,
		ownTaskBus:   ownTaskBus,
		ownTaskCache: ownTaskCache,
		store:        wfStore,
		engine:       engine,
		service:      svc,
		server:       restSrv,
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
	if lower == "memory" || lower == "inmemory" {
		logger.Info("Using in-memory TaskDataCache")
		return database.NewInMemoryDataCache()
	}
	if !strings.HasPrefix(lower, "redis://") && !strings.HasPrefix(lower, "rediss://") {
		return nil, fmt.Errorf("unsupported DATACACHE_URI scheme for %q (expected redis://, rediss://, or memory)", redactURI(trimmed))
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
	if lower == "memory" || lower == "inmemory" {
		logger.Info("Using in-memory TaskMessageBus")
		return messaging.NewInMemoryMessageBus()
	}
	if !strings.HasPrefix(lower, "redis://") && !strings.HasPrefix(lower, "rediss://") {
		return nil, fmt.Errorf("unsupported MESSAGING_URI scheme for %q (expected redis://, rediss://, or memory)", redactURI(trimmed))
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
	if app.ownTaskDB && app.taskDB != nil {
		if err := app.taskDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if app.ownTaskCache && app.taskCache != nil {
		if err := app.taskCache.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if app.ownTaskBus && app.taskBus != nil {
		if err := app.taskBus.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if app.db != nil {
		if err := app.db.Close(); err != nil && firstErr == nil {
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

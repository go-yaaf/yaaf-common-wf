package server

import (
	"context"
	"strings"

	"github.com/go-yaaf/yaaf-common-net/web"
	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/messaging"

	"github.com/go-yaaf/yaaf-common-wf/tasks"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// WorkflowServer wires the workflow engine, database/bus/cache adapters, task registry,
// seeding helpers, and WorkflowService so host applications (including yaaf-common-net/web
// Gin containers) can mount workflow REST endpoints in a few lines of code.
type WorkflowServer struct {
	db           database.IDatabase
	ownDB        bool
	instanceDB   database.IDatabase
	ownInstDB    bool
	taskDB       database.IDatabase
	ownTaskDB    bool
	bus          messaging.IMessageBus
	ownBus       bool
	taskBus      messaging.IMessageBus
	ownTaskBus   bool
	taskCache    database.IDataCache
	ownTaskCache bool

	registry *workflow.TaskRegistry
	engine   *workflow.Engine
	service  *WorkflowService
}

// NewWorkflowServer initializes a WorkflowServer from cfg.
// Only resources opened internally by NewWorkflowServer (via URI fields or default in-memory DB/bus)
// are closed by Close(); externally injected adapters remain owned by the caller.
func NewWorkflowServer(cfg Config) (*WorkflowServer, error) {
	ws := &WorkflowServer{}
	cleanup := func() {
		_ = ws.Close(context.Background())
	}

	initCtx := context.Background()
	var err error

	// 1. Task message bus (optional)
	if cfg.TaskMessageBus != nil {
		ws.taskBus = cfg.TaskMessageBus
	} else if strings.TrimSpace(cfg.MessagingURI) != "" {
		ws.taskBus, err = InitMessageBus(initCtx, cfg.MessagingURI)
		if err != nil {
			cleanup()
			return nil, err
		}
		ws.ownTaskBus = true
	}

	// 2. Engine trigger/entity-change message bus
	if cfg.MessageBus != nil {
		ws.bus = cfg.MessageBus
	} else if ws.taskBus != nil {
		ws.bus = ws.taskBus
	} else if cfg.EnableTriggerListener {
		ws.bus, err = messaging.NewInMemoryMessageBus()
		if err != nil {
			cleanup()
			return nil, err
		}
		ws.ownBus = true
	}

	// 3. Task data cache (optional)
	if cfg.TaskDataCache != nil {
		ws.taskCache = cfg.TaskDataCache
	} else if strings.TrimSpace(cfg.DataCacheURI) != "" {
		ws.taskCache, err = InitDataCache(initCtx, cfg.DataCacheURI)
		if err != nil {
			cleanup()
			return nil, err
		}
		ws.ownTaskCache = true
	}

	// 4. Optional separate instance database
	if cfg.InstanceDatabase != nil {
		ws.instanceDB = cfg.InstanceDatabase
	} else if strings.TrimSpace(cfg.InstanceDatabaseURI) != "" {
		ws.instanceDB, err = InitDatabase(initCtx, cfg.InstanceDatabaseURI, ws.bus)
		if err != nil {
			cleanup()
			return nil, err
		}
		ws.ownInstDB = true
	}

	// 5. Optional separate task database
	if cfg.TaskDatabase != nil {
		ws.taskDB = cfg.TaskDatabase
	} else if strings.TrimSpace(cfg.TaskDatabaseURI) != "" {
		ws.taskDB, err = InitDatabase(initCtx, cfg.TaskDatabaseURI, ws.taskBus)
		if err != nil {
			cleanup()
			return nil, err
		}
		ws.ownTaskDB = true
	}

	// 6. Main workflow database (required; defaults to in-memory when omitted)
	if cfg.Database != nil {
		ws.db = cfg.Database
	} else {
		ws.db, err = InitDatabase(initCtx, cfg.DatabaseURI, ws.bus)
		if err != nil {
			cleanup()
			return nil, err
		}
		ws.ownDB = true
	}

	// 7. Task registry
	reg := workflow.NewTaskRegistry()
	if err := tasks.RegisterAll(reg); err != nil {
		cleanup()
		return nil, err
	}
	if cfg.ExtraTasks != nil {
		if err := cfg.ExtraTasks(reg); err != nil {
			cleanup()
			return nil, err
		}
	}
	ws.registry = reg

	// 8. Workflow engine
	engineOpts := []workflow.EngineOption{
		workflow.WithDatabase(ws.db),
	}
	if ws.bus != nil {
		engineOpts = append(engineOpts, workflow.WithMessageBus(ws.bus))
	}
	if ws.instanceDB != nil {
		engineOpts = append(engineOpts, workflow.WithInstanceDatabase(ws.instanceDB))
	}
	if ws.taskDB != nil {
		engineOpts = append(engineOpts, workflow.WithTaskDatabase(ws.taskDB))
	}
	if ws.taskCache != nil {
		engineOpts = append(engineOpts, workflow.WithDataCache(ws.taskCache), workflow.WithTaskDataCache(ws.taskCache))
	}
	if ws.taskBus != nil {
		engineOpts = append(engineOpts, workflow.WithTaskMessageBus(ws.taskBus))
	}
	if cfg.ShardKey != "" {
		engineOpts = append(engineOpts, workflow.WithShardKey(cfg.ShardKey), workflow.WithTriggerShardKey(cfg.ShardKey))
	}
	if cfg.SecretResolver != nil {
		engineOpts = append(engineOpts, workflow.WithSecretResolver(cfg.SecretResolver))
	}

	engine, err := workflow.NewEngine(reg, engineOpts...)
	if err != nil {
		cleanup()
		return nil, err
	}
	ws.engine = engine

	// 9. Workflow service
	templateDir := strings.Trim(strings.TrimSpace(cfg.TemplateDir), "/")
	if templateDir == "" {
		templateDir = "templates"
	}
	var svcOpts []ServiceOption
	if cfg.TemplateFS != nil {
		svcOpts = append(svcOpts, WithTemplateFS(cfg.TemplateFS, templateDir))
	}
	ws.service = NewWorkflowService(engine.Store(), reg, engine, svcOpts...)

	// 10. Optional seeding
	ctx := context.Background()
	if cfg.SeedWorkflows {
		if err := SeedSampleWorkflows(ctx, ws.service); err != nil {
			cleanup()
			return nil, err
		}
	}
	if cfg.SeedTemplates && cfg.TemplateFS != nil {
		if err := SeedTemplatesFromFS(ctx, ws.service, cfg.TemplateFS, templateDir+"/*.json"); err != nil {
			cleanup()
			return nil, err
		}
	}

	// 11. Optional background listeners
	if cfg.EnableTriggerListener {
		if err := ws.engine.StartTriggerListener(ctx); err != nil {
			cleanup()
			return nil, err
		}
	}
	if cfg.EnableScheduler {
		if err := ws.engine.StartScheduler(ctx); err != nil {
			cleanup()
			return nil, err
		}
	}

	return ws, nil
}

// Service returns the underlying WorkflowService.
func (ws *WorkflowServer) Service() *WorkflowService {
	if ws == nil {
		return nil
	}
	return ws.service
}

// Engine returns the underlying workflow.Engine.
func (ws *WorkflowServer) Engine() *workflow.Engine {
	if ws == nil {
		return nil
	}
	return ws.engine
}

// Registry returns the underlying workflow.TaskRegistry.
func (ws *WorkflowServer) Registry() *workflow.TaskRegistry {
	if ws == nil {
		return nil
	}
	return ws.registry
}

// Database returns the main database.IDatabase used by the workflow engine.
func (ws *WorkflowServer) Database() database.IDatabase {
	if ws == nil {
		return nil
	}
	return ws.db
}

// MessageBus returns the message bus used for ENTITY_CHANGE triggers, if configured.
func (ws *WorkflowServer) MessageBus() messaging.IMessageBus {
	if ws == nil {
		return nil
	}
	return ws.bus
}

// Endpoints returns the slice of yaaf-common-net/web RestEndpoints for this WorkflowServer.
func (ws *WorkflowServer) Endpoints(opts ...EndpointOption) []web.RestEndpoint {
	return NewListOfWorkflowRestEndPoints(ws.service, opts...)
}

// Close stops background listeners, cancels running workflows/debuggers, and closes internally owned adapters.
func (ws *WorkflowServer) Close(_ context.Context) error {
	if ws == nil {
		return nil
	}
	if ws.engine != nil {
		ws.engine.StopScheduler()
		ws.engine.StopTriggerListener()
		ws.engine.CancelAll()
	}
	var firstErr error
	recordErr := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if ws.ownInstDB && ws.instanceDB != nil {
		recordErr(ws.instanceDB.Close())
	}
	if ws.ownTaskDB && ws.taskDB != nil {
		recordErr(ws.taskDB.Close())
	}
	if ws.ownTaskCache && ws.taskCache != nil {
		recordErr(ws.taskCache.Close())
	}
	if ws.ownTaskBus && ws.taskBus != nil {
		recordErr(ws.taskBus.Close())
	}
	if ws.ownDB && ws.db != nil {
		recordErr(ws.db.Close())
	}
	if ws.ownBus && ws.bus != nil {
		recordErr(ws.bus.Close())
	}
	return firstErr
}

package server

import (
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/go-yaaf/yaaf-common-postgresql/postgresql"
	facilities "github.com/go-yaaf/yaaf-common-redis/redis"
	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/logger"
	"github.com/go-yaaf/yaaf-common/messaging"

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Config configures a reusable WorkflowServer instance.
// Hosts can supply concrete yaaf-common adapters (Database, InstanceDatabase, TaskDatabase,
// MessageBus, TaskMessageBus, TaskDataCache) or connection URIs that NewWorkflowServer opens and manages.
type Config struct {
	// Main workflow database (definitions & templates; also fallback for instances and tasks).
	Database    database.IDatabase
	DatabaseURI string

	// Optional dedicated workflow instances database (falls back to Database when nil/empty).
	InstanceDatabase    database.IDatabase
	InstanceDatabaseURI string

	// Optional dedicated database for "db.query" tasks (falls back to Database when nil/empty).
	TaskDatabase    database.IDatabase
	TaskDatabaseURI string

	// Optional message bus for ENTITY_CHANGE triggers.
	// When omitted, reuses TaskMessageBus if provided, otherwise creates an in-memory bus when EnableTriggerListener is true.
	MessageBus messaging.IMessageBus

	// Optional message bus for "mq.publish" tasks (and fallback trigger bus).
	TaskMessageBus messaging.IMessageBus
	MessagingURI   string

	// Optional data cache for "cache.op" tasks and TIME scheduler multi-replica deduplication.
	TaskDataCache database.IDataCache
	DataCacheURI  string

	// Optional tenant/shard key passed to workflow.WithShardKey and workflow.WithTriggerShardKey.
	ShardKey string

	// Optional seeding controls.
	SeedWorkflows bool
	SeedTemplates bool
	TemplateFS    fs.FS  // Optional embedded/virtual FS holding templates/*.json and template logo images.
	TemplateDir   string // Directory inside TemplateFS containing template files/images (default: "templates").

	// Optional background runtime controls.
	EnableScheduler       bool
	EnableTriggerListener bool

	// Optional hook to register additional host-specific tasks or conditions before seeding/starting.
	ExtraTasks func(reg *workflow.TaskRegistry) error
}

// InitDatabase opens an in-memory or PostgreSQL database.IDatabase for the given URI.
// When bus is non-nil and URI is PostgreSQL, NewPostgresDatabaseWithMessageBus is used so entity
// mutations emit ENTITY-{table}-{key} events for ENTITY_CHANGE triggers.
func InitDatabase(uri string, bus messaging.IMessageBus) (database.IDatabase, error) {
	trimmed := strings.TrimSpace(uri)
	lower := strings.ToLower(trimmed)

	switch {
	case trimmed == "" || lower == "memory" || lower == "inmemory":
		logger.Info("Using in-memory workflow database")
		return database.NewInMemoryDatabase()
	case strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://"):
		logger.Info("Connecting to PostgreSQL workflow database: %s", RedactURI(trimmed))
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
		return nil, fmt.Errorf("unsupported database URI scheme for %q (expected postgresql://, postgres://, or memory)", RedactURI(trimmed))
	}
}

// InitDataCache opens an in-memory or Redis database.IDataCache for the given URI.
func InitDataCache(uri string) (database.IDataCache, error) {
	trimmed := strings.TrimSpace(uri)
	lower := strings.ToLower(trimmed)
	if lower == "memory" || lower == "inmemory" {
		logger.Info("Using in-memory TaskDataCache")
		return database.NewInMemoryDataCache()
	}
	if !strings.HasPrefix(lower, "redis://") && !strings.HasPrefix(lower, "rediss://") {
		return nil, fmt.Errorf("unsupported data cache URI scheme for %q (expected redis://, rediss://, or memory)", RedactURI(trimmed))
	}
	logger.Info("Connecting to Redis data cache: %s", RedactURI(trimmed))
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

// InitMessageBus opens an in-memory or Redis messaging.IMessageBus for the given URI.
func InitMessageBus(uri string) (messaging.IMessageBus, error) {
	trimmed := strings.TrimSpace(uri)
	lower := strings.ToLower(trimmed)
	if lower == "memory" || lower == "inmemory" {
		logger.Info("Using in-memory TaskMessageBus")
		return messaging.NewInMemoryMessageBus()
	}
	if !strings.HasPrefix(lower, "redis://") && !strings.HasPrefix(lower, "rediss://") {
		return nil, fmt.Errorf("unsupported messaging URI scheme for %q (expected redis://, rediss://, or memory)", RedactURI(trimmed))
	}
	logger.Info("Connecting to Redis message bus: %s", RedactURI(trimmed))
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

// RedactURI masks any password component inside a connection URI so credentials never leak into logs.
func RedactURI(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "<redacted>"
	}
	if parsed.User != nil {
		if _, hasPassword := parsed.User.Password(); hasPassword {
			parsed.User = url.UserPassword(parsed.User.Username(), "xxxxx")
		}
	}
	return parsed.String()
}

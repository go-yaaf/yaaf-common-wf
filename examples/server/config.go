package main

import (
	"os"
	"strconv"
	"strings"

	yaafconfig "github.com/go-yaaf/yaaf-common/config"
	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/messaging"

	wfserver "github.com/go-yaaf/yaaf-common-wf/server"
)

// ServerConfig holds runtime configuration injected via environment variables, CLI flags,
// or programmatically when embedding the server in a host application.
type ServerConfig struct {
	Port                int
	UIDir               string
	DatabaseURI         string                // Main workflow persistence DB URI: empty / "memory" -> in-memory IDatabase; postgresql://... -> PostgresDatabase
	InstanceDatabaseURI string                // Optional InstanceDatabase URI for workflow instances (falls back to main DB when empty)
	TaskDatabaseURI     string                // Optional TaskDatabase URI for db.query tasks (falls back to main DB when empty)
	DataCacheURI        string                // Optional TaskDataCache URI for cache.op tasks (redis://..., rediss://..., or "memory")
	MessagingURI        string                // Optional TaskMessageBus URI for mq.publish tasks & DB change events (redis://..., rediss://..., or "memory")
	InstanceDatabase    database.IDatabase    // Optional concrete InstanceDatabase injected programmatically
	TaskDatabase        database.IDatabase    // Optional concrete TaskDatabase injected programmatically
	TaskMessageBus      messaging.IMessageBus // Optional concrete TaskMessageBus injected programmatically
	TaskDataCache       database.IDataCache   // Optional concrete TaskDataCache injected programmatically
	ShardKey            string                // Optional tenant/shard key passed to workflow.WithShardKey
	SeedData            bool                  // Seed starter workflows & templates if absent (default: true)
	EnableScheduler     bool                  // Enable built-in TIME trigger scheduler (default: true)
	CORSAllowedOrigins  []string              // Optional CORS allowed origins (env: CORS_ALLOWED_ORIGINS, comma-separated)
	LogLevel            string                // Log level: DEBUG, INFO, WARN, ERROR (default: INFO)
	LogJSONFormat       bool                  // Emit Cloud Run / GCP compatible JSON logs (default: true)
}

// LoadServerConfigFromEnv builds a ServerConfig from environment variables with Cloud Run-friendly defaults.
func LoadServerConfigFromEnv() ServerConfig {
	cfg := ServerConfig{
		Port:                8080,
		UIDir:               "examples/ui/dist/yaaf-wf-ui/browser",
		DatabaseURI:         firstNonEmptyEnv("DATABASE_URI", "WF_DATABASE_URI"),
		InstanceDatabaseURI: firstNonEmptyEnv("INSTANCE_DATABASE_URI", "WF_INSTANCE_DATABASE_URI"),
		TaskDatabaseURI:     firstNonEmptyEnv("TASK_DATABASE_URI"),
		DataCacheURI:        firstNonEmptyEnv("TASK_DATACACHE_URI", "DATACACHE_URI", "WF_DATACACHE_URI"),
		MessagingURI:        firstNonEmptyEnv("TASK_MESSAGING_URI", "MESSAGING_URI", "WF_MESSAGING_URI"),
		ShardKey:            strings.TrimSpace(os.Getenv("WF_SHARD_KEY")),
		SeedData:            parseBoolEnv("SEED_DATA", true),
		EnableScheduler:     parseBoolEnv("SCHEDULER_ENABLED", true),
		LogLevel:            strings.ToUpper(strings.TrimSpace(os.Getenv("LOG_LEVEL"))),
		LogJSONFormat:       parseBoolEnv("LOG_JSON_FORMAT", true),
	}

	if envPort := strings.TrimSpace(os.Getenv("PORT")); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil && p > 0 {
			cfg.Port = p
		}
	}
	if envUI, ok := os.LookupEnv("UI_DIR"); ok {
		cfg.UIDir = strings.TrimSpace(envUI)
	}
	if envCORS := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")); envCORS != "" {
		for _, part := range strings.Split(envCORS, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				cfg.CORSAllowedOrigins = append(cfg.CORSAllowedOrigins, trimmed)
			}
		}
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "INFO"
	}

	// Ensure yaaf-common base config singleton stays in sync (used by yaaf-common-postgresql for RDS_INSTANCE_NAME & MAX_DB_CONNECTIONS).
	yc := yaafconfig.Get()
	yc.ScanEnvVariables()
	if cfg.DatabaseURI != "" {
		yc.AddConfigVar(yaafconfig.CfgDatabaseUri, cfg.DatabaseURI)
	}
	if cfg.DataCacheURI != "" {
		yc.AddConfigVar(yaafconfig.CfgDataCacheUri, cfg.DataCacheURI)
	}
	if cfg.MessagingURI != "" {
		yc.AddConfigVar(yaafconfig.CfgMessagingUri, cfg.MessagingURI)
	}

	return cfg
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func parseBoolEnv(key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if raw == "" {
		return fallback
	}
	switch raw {
	case "true", "1", "yes", "y", "on":
		return true
	case "false", "0", "no", "n", "off":
		return false
	default:
		return fallback
	}
}

// redactURI masks any password component inside a connection URI so credentials never leak into logs.
func redactURI(raw string) string {
	return wfserver.RedactURI(raw)
}

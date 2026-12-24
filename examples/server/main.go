package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-yaaf/yaaf-common/logger"
)

func main() {
	cfg := LoadServerConfigFromEnv()

	port := flag.Int("port", cfg.Port, "HTTP port to listen on (env: PORT)")
	uiDir := flag.String("ui-dir", cfg.UIDir, "Path to built Angular UI directory to serve on / (env: UI_DIR)")
	dbURI := flag.String("db-uri", cfg.DatabaseURI, "Main workflow database URI (e.g. postgresql://... or empty for in-memory; env: DATABASE_URI)")
	instDBURI := flag.String("instance-db-uri", cfg.InstanceDatabaseURI, "Optional InstanceDatabase URI for workflow instances (falls back to main DB; env: INSTANCE_DATABASE_URI)")
	taskDBURI := flag.String("task-db-uri", cfg.TaskDatabaseURI, "Optional TaskDatabase URI for db.query tasks (falls back to main DB; env: TASK_DATABASE_URI)")
	taskCacheURI := flag.String("task-cache-uri", cfg.DataCacheURI, "TaskDataCache URI for cache.op tasks (env: TASK_DATACACHE_URI / DATACACHE_URI)")
	taskMQURI := flag.String("task-mq-uri", cfg.MessagingURI, "TaskMessageBus URI for mq.publish tasks (env: TASK_MESSAGING_URI / MESSAGING_URI)")
	seed := flag.Bool("seed", cfg.SeedData, "Seed sample workflows and templates when absent (env: SEED_DATA)")
	scheduler := flag.Bool("scheduler", cfg.EnableScheduler, "Enable built-in TIME workflow scheduler (env: SCHEDULER_ENABLED)")
	flag.Parse()

	cfg.Port = *port
	cfg.UIDir = *uiDir
	cfg.DatabaseURI = *dbURI
	cfg.InstanceDatabaseURI = *instDBURI
	cfg.TaskDatabaseURI = *taskDBURI
	cfg.DataCacheURI = *taskCacheURI
	cfg.MessagingURI = *taskMQURI
	cfg.SeedData = *seed
	cfg.EnableScheduler = *scheduler

	logger.SetLevel(cfg.LogLevel)
	logger.EnableJsonFormat(cfg.LogJSONFormat)

	app, err := NewApplicationWithConfig(cfg)
	if err != nil {
		logger.Fatal("failed to initialize application: %s", err.Error())
		return
	}

	// Listen for SIGINT/SIGTERM for graceful shutdown (Cloud Run allows 10s after SIGTERM).
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := app.Start(cfg.Port); err != nil {
			logger.Fatal("REST server error: %s", err.Error())
		}
	}()

	<-stop
	logger.Info("Shutting down Workflow REST server...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Close(ctx); err != nil {
		logger.Error("shutdown error: %s", err.Error())
	}
}

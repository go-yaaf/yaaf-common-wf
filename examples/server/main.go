package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-yaaf/yaaf-common/logger"
)

func main() {
	defaultPort := 8080
	if envPort := os.Getenv("PORT"); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil && p > 0 {
			defaultPort = p
		}
	}
	defaultUIDir := "examples/ui/dist/yaaf-wf-ui/browser"
	if envUI := os.Getenv("UI_DIR"); envUI != "" {
		defaultUIDir = envUI
	}
	port := flag.Int("port", defaultPort, "HTTP port to listen on")
	uiDir := flag.String("ui-dir", defaultUIDir, "Path to built Angular UI directory to serve on /")
	flag.Parse()

	app, err := NewApplicationWithUI(*uiDir)
	if err != nil {
		logger.Fatal("failed to initialize application: %s", err.Error())
		return
	}

	// Listen for SIGINT/SIGTERM for graceful shutdown.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := app.Start(*port); err != nil {
			logger.Fatal("REST server error: %s", err.Error())
		}
	}()

	<-stop
	logger.Info("Shutting down Workflow REST server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := app.Close(ctx); err != nil {
		logger.Error("shutdown error: %s", err.Error())
	}
}

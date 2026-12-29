package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	port := flag.Int("port", 8090, "HTTP port to listen on")
	flag.Parse()

	correlator, err := NewCorrelator()
	if err != nil {
		log.Fatalf("failed to initialize kill-chain correlator: %v", err)
	}
	defer func() { _ = correlator.Close() }()

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", *port),
		Handler:           NewServerHandler(correlator),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("Cyber Kill-Chain Synopsis example listening on http://localhost:%d", *port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	<-stop
	log.Println("Shutting down Cyber Kill-Chain Synopsis server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
}

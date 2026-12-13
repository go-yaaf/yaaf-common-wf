package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common/logger"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"
)

const apiBasePath = "/api/v1"

// RestEntry binds an HTTP method and path suffix to a handler function.
type RestEntry struct {
	Method  string
	Path    string
	Handler http.HandlerFunc
}

// RestEndpoint mirrors the goox-api endpoint contract: each resource group
// exposes a base Path and a slice of RestEntry handlers.
type RestEndpoint interface {
	Path() string
	RestEntries() []RestEntry
}

// RestServer hosts all registered RestEndpoints with CORS, recovery, and JSON helpers.
type RestServer struct {
	mux     *http.ServeMux
	httpSrv *http.Server
}

// NewRestServer creates a new RestServer.
func NewRestServer() *RestServer {
	return &RestServer{
		mux: http.NewServeMux(),
	}
}

// AddEndpoints registers one or more RestEndpoints on the server mux.
func (s *RestServer) AddEndpoints(endpoints ...RestEndpoint) *RestServer {
	for _, ep := range endpoints {
		base := strings.TrimRight(ep.Path(), "/")
		for _, entry := range ep.RestEntries() {
			fullPath := base + entry.Path
			if fullPath == "" {
				fullPath = "/"
			}
			pattern := fmt.Sprintf("%s %s", entry.Method, fullPath)
			s.mux.HandleFunc(pattern, entry.Handler)
		}
	}
	return s
}

// MountStaticUI serves a built Single-Page Application (e.g. Angular dist/browser) at "/"
// with automatic fallback to index.html for client-side routes.
// API routes (/api/v1/...) and /health take precedence.
func (s *RestServer) MountStaticUI(dir string) *RestServer {
	if dir == "" {
		return s
	}
	indexPath := filepath.Join(dir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		logger.Warn("UI directory %q not found (or missing index.html); serving REST API only", dir)
		return s
	}

	logger.Info("Serving workflow designer UI from %s", dir)
	fileServer := http.FileServer(http.Dir(dir))
	s.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, apiBasePath) || r.URL.Path == "/health" {
			http.NotFound(w, r)
			return
		}
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		candidate := filepath.Join(dir, clean)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, indexPath)
	})
	return s
}

// Handler returns the wrapped http.Handler with CORS, no-cache, and panic recovery middleware.
func (s *RestServer) Handler() http.Handler {
	return recoveryMiddleware(corsMiddleware(noCacheMiddleware(s.mux)))
}

// Start listens on the given port until Shutdown is called.
func (s *RestServer) Start(port int) error {
	s.httpSrv = &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	logger.Info("Starting Workflow REST server on port %d", port)
	if err := s.httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Shutdown gracefully stops the HTTP server.
func (s *RestServer) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

// region Middleware ---------------------------------------------------------------------------------------------------

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD")
		w.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-API-KEY")
		w.Header().Set("Access-Control-Max-Age", "43200")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func noCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("HTTP handler panic: %v", rec)
				writeJSON(w, http.StatusInternalServerError, yaafrest.NewErrorResponseWithCode(
					http.StatusInternalServerError, fmt.Errorf("internal server error: %v", rec),
				))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// endregion

// region HTTP JSON helpers --------------------------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, yaafrest.NewErrorResponseWithCode(status, err))
}

func queryString(r *http.Request, key, fallback string) string {
	if v := r.URL.Query().Get(key); v != "" {
		return v
	}
	return fallback
}

func queryInt(r *http.Request, key string, fallback int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

// endregion

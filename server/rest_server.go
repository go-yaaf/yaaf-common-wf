package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	"github.com/go-yaaf/yaaf-common/logger"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"
)

// EnvCORSAllowedOrigins configures a comma-separated list of allowed CORS origins for RestServer.
// When unset and WithAllowedOrigins is not passed, cross-origin requests do not receive
// Access-Control-Allow-Origin headers (strict same-origin default).
const EnvCORSAllowedOrigins = "CORS_ALLOWED_ORIGINS"

// RestServerOption configures a RestServer.
type RestServerOption func(*RestServer)

// WithAllowedOrigins configures allowed CORS origins (exact origins or "*" to allow all).
func WithAllowedOrigins(origins ...string) RestServerOption {
	return func(s *RestServer) {
		s.corsConfigured = true
		s.allowedOrigins, s.allowAnyOrigin = parseAllowedOrigins(origins)
	}
}

// RestServer is a standalone Gin-backed HTTP server for hosting workflow web.RestEndpoints
// and an optional built Single-Page Application (e.g. Angular dist/browser) with configurable CORS,
// no-cache headers, and JSON panic recovery.
type RestServer struct {
	engine         *gin.Engine
	mu             sync.Mutex
	httpSrv        *http.Server
	apiBase        string
	corsConfigured bool
	allowedOrigins []string
	allowAnyOrigin bool
}

// NewRestServer creates a new standalone Gin RestServer.
func NewRestServer(opts ...RestServerOption) *RestServer {
	s := &RestServer{
		apiBase: DefaultAPIBasePath,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if !s.corsConfigured {
		if raw := strings.TrimSpace(os.Getenv(EnvCORSAllowedOrigins)); raw != "" {
			s.allowedOrigins, s.allowAnyOrigin = parseAllowedOrigins(strings.Split(raw, ","))
		}
	}

	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(
		ginRecoveryMiddleware(),
		ginCORSMiddleware(s.allowAnyOrigin, s.allowedOrigins),
		ginNoCacheMiddleware(),
	)
	s.engine = engine
	return s
}

// Engine returns the underlying *gin.Engine.
func (s *RestServer) Engine() *gin.Engine {
	return s.engine
}

// AddRESTEndpoints registers one or more yaaf-common-net/web RestEndpoints on the Gin engine.
func (s *RestServer) AddRESTEndpoints(endpoints ...web.RestEndpoint) *RestServer {
	RegisterEndpoints(s.engine, endpoints...)
	return s
}

// MountStaticUI serves a built Single-Page Application (e.g. Angular dist/browser) at "/"
// with automatic fallback to index.html for client-side routes.
// API routes (/api/v1/...) and /health take precedence and return 404 when unmatched.
func (s *RestServer) MountStaticUI(dir string) *RestServer {
	if dir == "" {
		return s
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		logger.Warn("UI directory %q cannot be resolved: %s; serving REST API only", dir, err.Error())
		return s
	}
	indexPath := filepath.Join(absDir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		logger.Warn("UI directory %q not found (or missing index.html); serving REST API only", dir)
		return s
	}

	logger.Info("Serving workflow designer UI from %s", absDir)
	fileServer := http.FileServer(http.Dir(absDir))
	s.engine.NoRoute(func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Status(http.StatusNotFound)
			return
		}
		p := c.Request.URL.Path
		if strings.HasPrefix(p, s.apiBase) || p == "/health" {
			c.Status(http.StatusNotFound)
			return
		}
		clean := filepath.Clean("/" + p)
		if clean != "/" {
			candidate := filepath.Join(absDir, strings.TrimPrefix(clean, "/"))
			rel, err := filepath.Rel(absDir, candidate)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
			}
		}
		c.File(indexPath)
	})
	return s
}

// Handler returns the underlying http.Handler.
func (s *RestServer) Handler() http.Handler {
	return s.engine
}

// Start listens on the given port until Shutdown is called.
func (s *RestServer) Start(port int) error {
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           s.engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	s.mu.Lock()
	s.httpSrv = srv
	s.mu.Unlock()
	logger.Info("Starting Workflow REST server on port %d", port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown gracefully stops the HTTP server.
func (s *RestServer) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpSrv
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}

func parseAllowedOrigins(origins []string) ([]string, bool) {
	var out []string
	allowAny := false
	for _, raw := range origins {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if trimmed == "*" {
			allowAny = true
			continue
		}
		out = append(out, trimmed)
	}
	return out, allowAny
}

func ginCORSMiddleware(allowAny bool, allowed []string) gin.HandlerFunc {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, origin := range allowed {
		allowedSet[origin] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		matched := false
		if allowAny {
			c.Header("Access-Control-Allow-Origin", "*")
			matched = true
		} else if origin != "" && len(allowedSet) > 0 {
			if _, ok := allowedSet[origin]; ok {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Writer.Header().Add("Vary", "Origin")
				matched = true
			}
		}
		if matched {
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD")
			c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-API-KEY, X-ACCESS-TOKEN")
			c.Header("Access-Control-Max-Age", "43200")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func ginNoCacheMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	}
}

func ginRecoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("HTTP handler panic: %v", rec)
				writeError(c, http.StatusInternalServerError, errors.New("internal server error"))
				c.Abort()
			}
		}()
		c.Next()
	}
}

func writeJSON(c *gin.Context, status int, payload any) {
	c.JSON(status, payload)
}

func writeError(c *gin.Context, status int, err error) {
	c.JSON(status, yaafrest.NewErrorResponseWithCode(status, err))
}

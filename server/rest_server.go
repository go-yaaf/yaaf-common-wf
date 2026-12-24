package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	"github.com/go-yaaf/yaaf-common/logger"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"
)

// RestServer is a standalone Gin-backed HTTP server for hosting workflow web.RestEndpoints
// and an optional built Single-Page Application (e.g. Angular dist/browser) with CORS,
// no-cache headers, and JSON panic recovery.
type RestServer struct {
	engine  *gin.Engine
	httpSrv *http.Server
	apiBase string
}

// NewRestServer creates a new standalone Gin RestServer.
func NewRestServer() *RestServer {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(
		ginRecoveryMiddleware(),
		ginCORSMiddleware(),
		ginNoCacheMiddleware(),
	)
	return &RestServer{
		engine:  engine,
		apiBase: DefaultAPIBasePath,
	}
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
	indexPath := filepath.Join(dir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		logger.Warn("UI directory %q not found (or missing index.html); serving REST API only", dir)
		return s
	}

	logger.Info("Serving workflow designer UI from %s", dir)
	fileServer := http.FileServer(http.Dir(dir))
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
		clean := filepath.Clean(strings.TrimPrefix(p, "/"))
		candidate := filepath.Join(dir, clean)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(c.Writer, c.Request)
			return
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
	s.httpSrv = &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           s.engine,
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

func ginCORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD")
		c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-API-KEY, X-ACCESS-TOKEN")
		c.Header("Access-Control-Max-Age", "43200")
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
				writeError(c, http.StatusInternalServerError, fmt.Errorf("internal server error: %v", rec))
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

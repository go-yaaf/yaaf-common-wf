package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
)

const maxRequestBodyBytes int64 = 10 << 20 // 10 MiB

// DefaultAPIBasePath is the default URL prefix for workflow REST endpoints.
const DefaultAPIBasePath = "/api/v1"

// EndpointOption configures shared path, auth skip flags, and role flags on workflow RestEndpoints.
type EndpointOption func(*endpointConfig)

type endpointConfig struct {
	basePath string
	skip     int
	role     int
}

func defaultEndpointConfig(opts ...EndpointOption) endpointConfig {
	cfg := endpointConfig{
		basePath: DefaultAPIBasePath,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	cfg.basePath = strings.TrimRight(strings.TrimSpace(cfg.basePath), "/")
	return cfg
}

// WithBasePath overrides the base path prefix (default: "/api/v1") for workflow endpoints.
func WithBasePath(basePath string) EndpointOption {
	return func(c *endpointConfig) {
		c.basePath = basePath
	}
}

// WithSkipValidation sets yaaf-common-net/web RestEntry.Skip flags (e.g. web.APIKEY, web.TOKEN) on generated entries.
func WithSkipValidation(skip int) EndpointOption {
	return func(c *endpointConfig) {
		c.skip = skip
	}
}

// WithRole sets yaaf-common-net/web RestEntry.Role flags on generated entries.
func WithRole(role int) EndpointOption {
	return func(c *endpointConfig) {
		c.role = role
	}
}

// NewListOfWorkflowRestEndPoints returns all workflow resource endpoints implementing yaaf-common-net/web.RestEndpoint,
// ready to register with web.NewWebServer().AddRESTEndpoints(...) or server.RegisterEndpoints(ginRouter, ...).
// HealthEndpoint is intentionally excluded so it does not collide with the host container's own /health route;
// register NewHealthEndpoint() explicitly when hosting standalone.
func NewListOfWorkflowRestEndPoints(svc *WorkflowService, opts ...EndpointOption) []web.RestEndpoint {
	return []web.RestEndpoint{
		NewTasksEndpoint(svc, opts...),
		NewWorkflowsEndpoint(svc, opts...),
		NewTemplatesEndpoint(svc, opts...),
		NewInstancesEndpoint(svc, opts...),
		NewDebugEndpoint(svc, opts...),
	}
}

// RegisterEndpoints mounts one or more yaaf-common-net/web.RestEndpoint implementations onto any Gin router or group.
func RegisterEndpoints(router gin.IRouter, endpoints ...web.RestEndpoint) {
	for _, ep := range endpoints {
		if ep == nil {
			continue
		}
		var group gin.IRouter
		if p := ep.Path(); len(p) > 0 {
			group = router.Group(p)
		} else {
			group = router
		}
		for _, entry := range ep.RestEntries() {
			group.Handle(entry.Method, entry.Path, entry.Handler)
		}
	}
}

func readLimitedBody(c *gin.Context) ([]byte, error) {
	reader := http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
	return io.ReadAll(reader)
}

func decodeJSONBody(c *gin.Context, dst any) error {
	reader := http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
	return json.NewDecoder(reader).Decode(dst)
}

func bodyReadStatus(err error) int {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func readRawJSONBody(c *gin.Context) (json.RawMessage, error) {
	body, err := readLimitedBody(c)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid(body) {
		return nil, &json.SyntaxError{}
	}
	return json.RawMessage(body), nil
}

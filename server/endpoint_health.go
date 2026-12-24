package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"
)

const serverVersion = "1.0.0"

// HealthEndpoint exposes health and version check routes.
// @Service: HealthService
// @Path: /
type HealthEndpoint struct {
	web.BaseEndPoint
	skip int
	role int
}

// NewHealthEndpoint creates a new HealthEndpoint with token validation skipped by default.
func NewHealthEndpoint(opts ...EndpointOption) web.RestEndpoint {
	cfg := defaultEndpointConfig(opts...)
	skip := cfg.skip
	if skip == 0 {
		skip = web.APIKEY | web.TOKEN
	}
	return &HealthEndpoint{
		skip: skip,
		role: cfg.role,
	}
}

func (h *HealthEndpoint) Path() string { return "" }

func (h *HealthEndpoint) RestEntries() []web.RestEntry {
	return []web.RestEntry{
		{Method: http.MethodGet, Path: "/health", Handler: h.health, Skip: h.skip, Role: h.role},
	}
}

func (h *HealthEndpoint) health(c *gin.Context) {
	writeJSON(c, http.StatusOK, yaafrest.NewActionResponse("yaaf-wf-server", serverVersion))
}

package main

import (
	"net/http"

	yaafrest "github.com/go-yaaf/yaaf-common/rest"
)

const serverVersion = "1.0.0"

// HealthEndpoint exposes health and version check routes.
// @Service: HealthService
// @Path: /
type HealthEndpoint struct{}

// NewHealthEndpoint creates a new HealthEndpoint.
func NewHealthEndpoint() RestEndpoint {
	return &HealthEndpoint{}
}

func (h *HealthEndpoint) Path() string { return "" }

func (h *HealthEndpoint) RestEntries() []RestEntry {
	return []RestEntry{
		{Method: http.MethodGet, Path: "/health", Handler: h.health},
	}
}

// @Http: GET /health
// @Return: ActionResponse
func (h *HealthEndpoint) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, yaafrest.NewActionResponse("yaaf-wf-server", serverVersion))
}

package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
)

// TasksEndpoint exposes the catalog of registered tasks and enum codes for frontend workflow builders.
// @Service: TasksService
// @Path: /api/v1/tasks
// @ResourceGroup: Task Catalog
type TasksEndpoint struct {
	web.BaseEndPoint
	service  *WorkflowService
	basePath string
	skip     int
	role     int
}

// NewTasksEndpoint creates a new TasksEndpoint.
func NewTasksEndpoint(service *WorkflowService, opts ...EndpointOption) web.RestEndpoint {
	cfg := defaultEndpointConfig(opts...)
	return &TasksEndpoint{
		service:  service,
		basePath: cfg.basePath,
		skip:     cfg.skip,
		role:     cfg.role,
	}
}

func (h *TasksEndpoint) Path() string { return h.basePath + "/tasks" }

func (h *TasksEndpoint) RestEntries() []web.RestEntry {
	return []web.RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.catalog, Skip: h.skip, Role: h.role},
	}
}

func (h *TasksEndpoint) catalog(c *gin.Context) {
	writeJSON(c, http.StatusOK, h.service.GetCatalog())
}

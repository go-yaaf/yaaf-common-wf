package main

import (
	"net/http"
)

// TasksEndpoint exposes the catalog of registered tasks and enum codes for frontend workflow builders.
// @Service: TasksService
// @Path: /api/v1/tasks
// @ResourceGroup: Task Catalog
type TasksEndpoint struct {
	service *WorkflowService
}

// NewTasksEndpoint creates a new TasksEndpoint.
func NewTasksEndpoint(service *WorkflowService) RestEndpoint {
	return &TasksEndpoint{service: service}
}

func (h *TasksEndpoint) Path() string { return apiBasePath + "/tasks" }

func (h *TasksEndpoint) RestEntries() []RestEntry {
	return []RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.catalog},
	}
}

// Get registered tasks and enum code metadata
// @Http: GET /api/v1/tasks
// @Return: TaskCatalog
func (h *TasksEndpoint) catalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.service.GetCatalog())
}

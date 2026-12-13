package main

import (
	"errors"
	"net/http"

	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// InstancesEndpoint exposes REST routes for monitoring and controlling workflow instances.
// @Service: InstancesService
// @Path: /api/v1/instances
// @ResourceGroup: Workflow Instances
type InstancesEndpoint struct {
	service *WorkflowService
}

// NewInstancesEndpoint creates a new InstancesEndpoint.
func NewInstancesEndpoint(service *WorkflowService) RestEndpoint {
	return &InstancesEndpoint{service: service}
}

func (h *InstancesEndpoint) Path() string { return apiBasePath + "/instances" }

func (h *InstancesEndpoint) RestEntries() []RestEntry {
	return []RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.list},
		{Method: http.MethodGet, Path: "/{id}", Handler: h.get},
		{Method: http.MethodPost, Path: "/{id}/cancel", Handler: h.cancel},
		{Method: http.MethodDelete, Path: "/{id}", Handler: h.delete},
	}
}

// List workflow instances with optional workflowId & status filters
// @Http: GET /api/v1/instances
// @QueryParam: workflowId | string | filter by workflow definition ID
// @QueryParam: status     | int    | filter by WorkflowStatusCode (1=PENDING..5=CANCELED)
// @QueryParam: page       | int    | page number (1-based)
// @QueryParam: size       | int    | items per page
// @Return: EntitiesResponse<WorkflowInstance>
func (h *InstancesEndpoint) list(w http.ResponseWriter, r *http.Request) {
	workflowID := queryString(r, "workflowId", "")
	status := model.WorkflowStatusCode(queryInt(r, "status", 0))
	page := queryInt(r, "page", 1)
	size := queryInt(r, "size", 100)

	list, total, err := h.service.ListInstances(r.Context(), workflowID, status, page, size)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntitiesResponse(list, page, size, total))
}

// Get a single workflow instance with full step execution history and runtime context
// @Http: GET /api/v1/instances/{id}
// @PathParam: id | string | workflow instance ID
// @Return: EntityResponse<WorkflowInstance>
func (h *InstancesEndpoint) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inst, err := h.service.GetInstance(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(inst))
}

// Cancel an actively running workflow instance
// @Http: POST /api/v1/instances/{id}/cancel
// @PathParam: id | string | workflow instance ID
// @Return: ActionResponse
func (h *InstancesEndpoint) cancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.CancelInstance(id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, workflow.ErrInstanceNotRunning) {
			status = http.StatusConflict
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewActionResponse("canceled", id))
}

// Delete a workflow instance record
// @Http: DELETE /api/v1/instances/{id}
// @PathParam: id | string | workflow instance ID
// @Return: ActionResponse
func (h *InstancesEndpoint) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteInstance(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewActionResponse("deleted", id))
}

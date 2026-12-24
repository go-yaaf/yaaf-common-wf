package server

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// InstancesEndpoint exposes REST routes for monitoring and controlling workflow instances.
// @Service: InstancesService
// @Path: /api/v1/instances
// @ResourceGroup: Workflow Instances
type InstancesEndpoint struct {
	web.BaseEndPoint
	service  *WorkflowService
	basePath string
	skip     int
	role     int
}

// NewInstancesEndpoint creates a new InstancesEndpoint.
func NewInstancesEndpoint(service *WorkflowService, opts ...EndpointOption) web.RestEndpoint {
	cfg := defaultEndpointConfig(opts...)
	return &InstancesEndpoint{
		service:  service,
		basePath: cfg.basePath,
		skip:     cfg.skip,
		role:     cfg.role,
	}
}

func (h *InstancesEndpoint) Path() string { return h.basePath + "/instances" }

func (h *InstancesEndpoint) RestEntries() []web.RestEntry {
	return []web.RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.list, Skip: h.skip, Role: h.role},
		{Method: http.MethodGet, Path: "/:id", Handler: h.get, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/:id/cancel", Handler: h.cancel, Skip: h.skip, Role: h.role},
		{Method: http.MethodDelete, Path: "/:id", Handler: h.delete, Skip: h.skip, Role: h.role},
	}
}

func (h *InstancesEndpoint) list(c *gin.Context) {
	workflowID := h.GetParamAsString(c, "workflowId", "")
	status := model.WorkflowStatusCode(h.GetParamAsInt(c, "status", 0))
	page := h.GetParamAsInt(c, "page", 1)
	size := h.GetParamAsInt(c, "size", 100)

	list, total, err := h.service.ListInstances(c.Request.Context(), workflowID, status, page, size)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntitiesResponse(list, page, size, total))
}

func (h *InstancesEndpoint) get(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	inst, err := h.service.GetInstance(c.Request.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(inst))
}

func (h *InstancesEndpoint) cancel(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	if err := h.service.CancelInstance(id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, workflow.ErrInstanceNotRunning) {
			status = http.StatusConflict
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewActionResponse("canceled", id))
}

func (h *InstancesEndpoint) delete(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	if err := h.service.DeleteInstance(c.Request.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewActionResponse("deleted", id))
}

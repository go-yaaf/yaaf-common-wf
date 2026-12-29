package server

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// WorkflowsEndpoint exposes REST routes for building, validating, managing, and running workflows.
// @Service: WorkflowsService
// @Path: /api/v1/workflows
// @ResourceGroup: Workflow Definitions
type WorkflowsEndpoint struct {
	web.BaseEndPoint
	service  *WorkflowService
	basePath string
	skip     int
	role     int
}

// NewWorkflowsEndpoint creates a new WorkflowsEndpoint.
func NewWorkflowsEndpoint(service *WorkflowService, opts ...EndpointOption) web.RestEndpoint {
	cfg := defaultEndpointConfig(opts...)
	return &WorkflowsEndpoint{
		service:  service,
		basePath: cfg.basePath,
		skip:     cfg.skip,
		role:     cfg.role,
	}
}

func (h *WorkflowsEndpoint) Path() string { return h.basePath + "/workflows" }

func (h *WorkflowsEndpoint) RestEntries() []web.RestEntry {
	return []web.RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.list, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "", Handler: h.create, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/validate", Handler: h.validate, Skip: h.skip, Role: h.role},
		{Method: http.MethodGet, Path: "/:id", Handler: h.get, Skip: h.skip, Role: h.role},
		{Method: http.MethodPut, Path: "/:id", Handler: h.update, Skip: h.skip, Role: h.role},
		{Method: http.MethodDelete, Path: "/:id", Handler: h.delete, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/:id/run", Handler: h.run, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/:id/start", Handler: h.start, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/:id/debug", Handler: h.debug, Skip: h.skip, Role: h.role},
	}
}

func (h *WorkflowsEndpoint) list(c *gin.Context) {
	search := h.GetParamAsString(c, "search", "")
	page := h.GetParamAsInt(c, "page", 1)
	size := h.GetParamAsInt(c, "size", 100)

	defs, total, err := h.service.ListDefinitions(c.Request.Context(), search, page, size)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntitiesResponse(defs, page, size, total))
}

func (h *WorkflowsEndpoint) get(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	def, err := h.service.GetDefinition(c.Request.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(def))
}

func (h *WorkflowsEndpoint) create(c *gin.Context) {
	var def model.WorkflowDefinition
	if err := decodeJSONBody(c, &def); err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	created, err := h.service.CreateDefinition(c.Request.Context(), &def)
	if err != nil {
		status := http.StatusBadRequest
		if isConflictErr(err) {
			status = http.StatusConflict
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusCreated, yaafrest.NewEntityResponse(created))
}

func (h *WorkflowsEndpoint) update(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	var def model.WorkflowDefinition
	if err := decodeJSONBody(c, &def); err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	updated, err := h.service.UpdateDefinition(c.Request.Context(), id, &def)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(updated))
}

func (h *WorkflowsEndpoint) delete(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	if err := h.service.DeleteDefinition(c.Request.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewActionResponse("deleted", id))
}

func (h *WorkflowsEndpoint) validate(c *gin.Context) {
	var def model.WorkflowDefinition
	if err := decodeJSONBody(c, &def); err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	if err := h.service.ValidateDefinition(&def); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewActionResponse("valid", def.Id))
}

func (h *WorkflowsEndpoint) run(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	input, err := readRawJSONBody(c)
	if err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	inst, err := h.service.RunWorkflow(c.Request.Context(), id, input)
	if err != nil {
		if inst != nil {
			writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(inst))
			return
		}
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(inst))
}

func (h *WorkflowsEndpoint) start(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	input, err := readRawJSONBody(c)
	if err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	instanceID, err := h.service.StartWorkflow(c.Request.Context(), id, input)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusAccepted, yaafrest.NewActionResponse("started", instanceID))
}

func (h *WorkflowsEndpoint) debug(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	raw, err := readRawJSONBody(c)
	if err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}

	req := StartDebugRequest{
		WorkflowId: id,
		Input:      raw,
	}

	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) == nil && obj != nil {
		_, hasInput := obj["input"]
		_, hasBP := obj["breakpoints"]
		_, hasDef := obj["definition"]
		_, hasRunToBP := obj["runToBreakpoint"]
		if hasInput || hasBP || hasDef || hasRunToBP {
			var parsed StartDebugRequest
			if err := json.Unmarshal(raw, &parsed); err != nil {
				writeError(c, http.StatusBadRequest, err)
				return
			}
			if parsed.WorkflowId == "" {
				parsed.WorkflowId = id
			}
			req = parsed
		}
	}

	snap, err := h.service.StartDebug(c.Request.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

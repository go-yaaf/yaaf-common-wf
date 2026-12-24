package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// DebugEndpoint exposes REST routes for interactive step-by-step workflow debugging.
// @Service: DebugService
// @Path: /api/v1/debug
// @ResourceGroup: Workflow Debugger
type DebugEndpoint struct {
	web.BaseEndPoint
	service  *WorkflowService
	basePath string
	skip     int
	role     int
}

// NewDebugEndpoint creates a new DebugEndpoint.
func NewDebugEndpoint(service *WorkflowService, opts ...EndpointOption) web.RestEndpoint {
	cfg := defaultEndpointConfig(opts...)
	return &DebugEndpoint{
		service:  service,
		basePath: cfg.basePath,
		skip:     cfg.skip,
		role:     cfg.role,
	}
}

func (h *DebugEndpoint) Path() string { return h.basePath + "/debug" }

func (h *DebugEndpoint) RestEntries() []web.RestEntry {
	return []web.RestEntry{
		{Method: http.MethodPost, Path: "", Handler: h.start, Skip: h.skip, Role: h.role},
		{Method: http.MethodGet, Path: "", Handler: h.list, Skip: h.skip, Role: h.role},
		{Method: http.MethodGet, Path: "/:id", Handler: h.get, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/:id/step", Handler: h.step, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "/:id/continue", Handler: h.cont, Skip: h.skip, Role: h.role},
		{Method: http.MethodPut, Path: "/:id/breakpoints", Handler: h.breakpoints, Skip: h.skip, Role: h.role},
		{Method: http.MethodDelete, Path: "/:id", Handler: h.stop, Skip: h.skip, Role: h.role},
	}
}

func (h *DebugEndpoint) start(c *gin.Context) {
	var req StartDebugRequest
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(c, http.StatusBadRequest, err)
			return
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

func (h *DebugEndpoint) list(c *gin.Context) {
	page := h.GetParamAsInt(c, "page", 1)
	size := h.GetParamAsInt(c, "size", 100)
	all := h.service.ListDebugSessions()
	writeJSON(c, http.StatusOK, yaafrest.NewEntitiesResponse(paginateSlice(all, page, size), page, size, len(all)))
}

func (h *DebugEndpoint) get(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	snap, err := h.service.GetDebugSession(id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

func (h *DebugEndpoint) step(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	var req workflow.DebugStepInput
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(c, http.StatusBadRequest, err)
			return
		}
	}
	snap, err := h.service.StepDebugSession(c.Request.Context(), id, req)
	if err != nil {
		status := debugErrStatus(err)
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

func (h *DebugEndpoint) cont(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	snap, err := h.service.ContinueDebugSession(c.Request.Context(), id)
	if err != nil {
		status := debugErrStatus(err)
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

func (h *DebugEndpoint) breakpoints(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	var body struct {
		Breakpoints []string `json:"breakpoints"`
	}
	if err := json.NewDecoder(c.Request.Body).Decode(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	snap, err := h.service.UpdateDebugBreakpoints(id, body.Breakpoints)
	if err != nil {
		status := debugErrStatus(err)
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

func (h *DebugEndpoint) stop(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	snap, err := h.service.StopDebugSession(id)
	if err != nil {
		status := debugErrStatus(err)
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

func debugErrStatus(err error) int {
	if isNotFoundErr(err) {
		return http.StatusNotFound
	}
	if errors.Is(err, workflow.ErrDebugSessionFinished) || errors.Is(err, workflow.ErrDebugSessionNotPaused) {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

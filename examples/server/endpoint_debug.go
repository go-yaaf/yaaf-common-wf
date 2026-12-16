package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// DebugEndpoint exposes REST routes for interactive step-by-step workflow debugging.
// @Service: DebugService
// @Path: /api/v1/debug
// @ResourceGroup: Workflow Debugger
type DebugEndpoint struct {
	service *WorkflowService
}

// NewDebugEndpoint creates a new DebugEndpoint.
func NewDebugEndpoint(service *WorkflowService) RestEndpoint {
	return &DebugEndpoint{service: service}
}

func (h *DebugEndpoint) Path() string { return apiBasePath + "/debug" }

func (h *DebugEndpoint) RestEntries() []RestEntry {
	return []RestEntry{
		{Method: http.MethodPost, Path: "", Handler: h.start},
		{Method: http.MethodGet, Path: "", Handler: h.list},
		{Method: http.MethodGet, Path: "/{id}", Handler: h.get},
		{Method: http.MethodPost, Path: "/{id}/step", Handler: h.step},
		{Method: http.MethodPost, Path: "/{id}/continue", Handler: h.cont},
		{Method: http.MethodPut, Path: "/{id}/breakpoints", Handler: h.breakpoints},
		{Method: http.MethodDelete, Path: "/{id}", Handler: h.stop},
	}
}

// Start a new interactive debug session for a draft definition or stored workflow ID
// @Http: POST /api/v1/debug
// @BodyParam: body | StartDebugRequest | workflowId or draft definition, input JSON, breakpoints
// @Return: EntityResponse<DebugSnapshot>
func (h *DebugEndpoint) start(w http.ResponseWriter, r *http.Request) {
	var req StartDebugRequest
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	snap, err := h.service.StartDebug(r.Context(), req)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

// List tracked debug sessions
// @Http: GET /api/v1/debug
// @QueryParam: page | int | page number (1-based)
// @QueryParam: size | int | items per page
// @Return: EntitiesResponse<DebugSnapshot>
func (h *DebugEndpoint) list(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 1)
	size := queryInt(r, "size", 100)
	all := h.service.ListDebugSessions()
	writeJSON(w, http.StatusOK, yaafrest.NewEntitiesResponse(paginateSlice(all, page, size), page, size, len(all)))
}

// Get current debug session state
// @Http: GET /api/v1/debug/{id}
// @PathParam: id | string | debug session ID
// @Return: EntityResponse<DebugSnapshot>
func (h *DebugEndpoint) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, err := h.service.GetDebugSession(id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

// Execute the next paused step (with optional input, context, or mock output overrides)
// @Http: POST /api/v1/debug/{id}/step
// @PathParam: id | string | debug session ID
// @BodyParam: body | DebugStepInput | optional input/context overrides or mock output
// @Return: EntityResponse<DebugSnapshot>
func (h *DebugEndpoint) step(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req workflow.DebugStepInput
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	snap, err := h.service.StepDebugSession(r.Context(), id, req)
	if err != nil {
		status := debugErrStatus(err)
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

// Resume execution until the next breakpoint or completion
// @Http: POST /api/v1/debug/{id}/continue
// @PathParam: id | string | debug session ID
// @Return: EntityResponse<DebugSnapshot>
func (h *DebugEndpoint) cont(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, err := h.service.ContinueDebugSession(r.Context(), id)
	if err != nil {
		status := debugErrStatus(err)
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

// Replace active breakpoints for a debug session
// @Http: PUT /api/v1/debug/{id}/breakpoints
// @PathParam: id | string | debug session ID
// @BodyParam: body | object | {"breakpoints":["step1","step2"]}
// @Return: EntityResponse<DebugSnapshot>
func (h *DebugEndpoint) breakpoints(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Breakpoints []string `json:"breakpoints"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	snap, err := h.service.UpdateDebugBreakpoints(id, body.Breakpoints)
	if err != nil {
		status := debugErrStatus(err)
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(snap))
}

// Abort and remove a debug session
// @Http: DELETE /api/v1/debug/{id}
// @PathParam: id | string | debug session ID
// @Return: EntityResponse<DebugSnapshot>
func (h *DebugEndpoint) stop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, err := h.service.StopDebugSession(id)
	if err != nil {
		status := debugErrStatus(err)
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(snap))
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

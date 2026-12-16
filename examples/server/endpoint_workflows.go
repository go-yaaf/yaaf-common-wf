package main

import (
	"encoding/json"
	"io"
	"net/http"

	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// WorkflowsEndpoint exposes REST routes for building, validating, managing, and running workflows.
// @Service: WorkflowsService
// @Path: /api/v1/workflows
// @ResourceGroup: Workflow Definitions
type WorkflowsEndpoint struct {
	service *WorkflowService
}

// NewWorkflowsEndpoint creates a new WorkflowsEndpoint.
func NewWorkflowsEndpoint(service *WorkflowService) RestEndpoint {
	return &WorkflowsEndpoint{service: service}
}

func (h *WorkflowsEndpoint) Path() string { return apiBasePath + "/workflows" }

func (h *WorkflowsEndpoint) RestEntries() []RestEntry {
	return []RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.list},
		{Method: http.MethodPost, Path: "", Handler: h.create},
		{Method: http.MethodPost, Path: "/validate", Handler: h.validate},
		{Method: http.MethodGet, Path: "/{id}", Handler: h.get},
		{Method: http.MethodPut, Path: "/{id}", Handler: h.update},
		{Method: http.MethodDelete, Path: "/{id}", Handler: h.delete},
		{Method: http.MethodPost, Path: "/{id}/run", Handler: h.run},
		{Method: http.MethodPost, Path: "/{id}/start", Handler: h.start},
		{Method: http.MethodPost, Path: "/{id}/debug", Handler: h.debug},
	}
}

// List workflow definitions
// @Http: GET /api/v1/workflows
// @QueryParam: search | string | filter by id, name, or description
// @QueryParam: page   | int    | page number (1-based)
// @QueryParam: size   | int    | items per page
// @Return: EntitiesResponse<WorkflowDefinition>
func (h *WorkflowsEndpoint) list(w http.ResponseWriter, r *http.Request) {
	search := queryString(r, "search", "")
	page := queryInt(r, "page", 1)
	size := queryInt(r, "size", 100)

	defs, total, err := h.service.ListDefinitions(r.Context(), search, page, size)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntitiesResponse(defs, page, size, total))
}

// Get a single workflow definition by ID
// @Http: GET /api/v1/workflows/{id}
// @PathParam: id | string | workflow definition ID
// @Return: EntityResponse<WorkflowDefinition>
func (h *WorkflowsEndpoint) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	def, err := h.service.GetDefinition(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(def))
}

// Create a new workflow definition
// @Http: POST /api/v1/workflows
// @BodyParam: body | WorkflowDefinition | workflow definition JSON
// @Return: EntityResponse<WorkflowDefinition>
func (h *WorkflowsEndpoint) create(w http.ResponseWriter, r *http.Request) {
	var def model.WorkflowDefinition
	if err := json.NewDecoder(r.Body).Decode(&def); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	created, err := h.service.CreateDefinition(r.Context(), &def)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, yaafrest.NewEntityResponse(created))
}

// Update an existing workflow definition
// @Http: PUT /api/v1/workflows/{id}
// @PathParam: id | string | workflow definition ID
// @BodyParam: body | WorkflowDefinition | updated workflow definition JSON
// @Return: EntityResponse<WorkflowDefinition>
func (h *WorkflowsEndpoint) update(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var def model.WorkflowDefinition
	if err := json.NewDecoder(r.Body).Decode(&def); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	updated, err := h.service.UpdateDefinition(r.Context(), id, &def)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(updated))
}

// Delete a workflow definition
// @Http: DELETE /api/v1/workflows/{id}
// @PathParam: id | string | workflow definition ID
// @Return: ActionResponse
func (h *WorkflowsEndpoint) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteDefinition(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewActionResponse("deleted", id))
}

// Validate a draft workflow definition without saving it
// @Http: POST /api/v1/workflows/validate
// @BodyParam: body | WorkflowDefinition | draft workflow definition JSON
// @Return: ActionResponse
func (h *WorkflowsEndpoint) validate(w http.ResponseWriter, r *http.Request) {
	var def model.WorkflowDefinition
	if err := json.NewDecoder(r.Body).Decode(&def); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.service.ValidateDefinition(&def); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewActionResponse("valid", def.Id))
}

// Run a workflow synchronously and return the completed WorkflowInstance
// @Http: POST /api/v1/workflows/{id}/run
// @PathParam: id | string | workflow definition ID
// @BodyParam: body | json | initial workflow input JSON
// @Return: EntityResponse<WorkflowInstance>
func (h *WorkflowsEndpoint) run(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	input, err := readRawJSONBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	inst, err := h.service.RunWorkflow(r.Context(), id, input)
	if err != nil {
		if inst != nil {
			// Return the persisted failed/canceled instance so the UI can inspect per-step errors.
			writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(inst))
			return
		}
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(inst))
}

// Start a workflow asynchronously and return its instance ID immediately
// @Http: POST /api/v1/workflows/{id}/start
// @PathParam: id | string | workflow definition ID
// @BodyParam: body | json | initial workflow input JSON
// @Return: ActionResponse
func (h *WorkflowsEndpoint) start(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	input, err := readRawJSONBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	instanceID, err := h.service.StartWorkflow(r.Context(), id, input)
	if err != nil {
		status := http.StatusBadRequest
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusAccepted, yaafrest.NewActionResponse("started", instanceID))
}

// Start an interactive step-by-step debug session for a workflow by ID
// @Http: POST /api/v1/workflows/{id}/debug
// @PathParam: id | string | workflow definition ID
// @BodyParam: body | json | either StartDebugRequest or raw initial workflow input JSON
// @Return: EntityResponse<DebugSnapshot>
func (h *WorkflowsEndpoint) debug(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	raw, err := readRawJSONBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	req := StartDebugRequest{
		WorkflowId: id,
		Input:      raw,
	}

	// Support either raw input JSON or a structured StartDebugRequest body.
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) == nil && obj != nil {
		_, hasInput := obj["input"]
		_, hasBP := obj["breakpoints"]
		_, hasDef := obj["definition"]
		_, hasRunToBP := obj["runToBreakpoint"]
		if hasInput || hasBP || hasDef || hasRunToBP {
			var parsed StartDebugRequest
			if err := json.Unmarshal(raw, &parsed); err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
			if parsed.WorkflowId == "" {
				parsed.WorkflowId = id
			}
			req = parsed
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

func readRawJSONBody(r *http.Request) (json.RawMessage, error) {
	body, err := io.ReadAll(r.Body)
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

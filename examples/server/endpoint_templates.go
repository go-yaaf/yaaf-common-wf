package main

import (
	"encoding/json"
	"fmt"
	"net/http"

	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// TemplatesEndpoint exposes REST routes for listing, creating, updating, and deleting workflow templates.
// @Service: TemplatesService
// @Path: /api/v1/templates
// @ResourceGroup: Workflow Templates
type TemplatesEndpoint struct {
	service *WorkflowService
}

// NewTemplatesEndpoint creates a new TemplatesEndpoint.
func NewTemplatesEndpoint(service *WorkflowService) RestEndpoint {
	return &TemplatesEndpoint{service: service}
}

func (h *TemplatesEndpoint) Path() string { return apiBasePath + "/templates" }

func (h *TemplatesEndpoint) RestEntries() []RestEntry {
	return []RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.list},
		{Method: http.MethodPost, Path: "", Handler: h.create},
		{Method: http.MethodGet, Path: "/{id}/image", Handler: h.image},
		{Method: http.MethodGet, Path: "/{id}", Handler: h.get},
		{Method: http.MethodPut, Path: "/{id}", Handler: h.update},
		{Method: http.MethodDelete, Path: "/{id}", Handler: h.delete},
	}
}

// List stored workflow templates
// @Http: GET /api/v1/templates
// @QueryParam: category | string | filter by category (Event, Alert, Insight, Action)
// @QueryParam: vendor   | string | filter by vendor name
// @QueryParam: search   | string | filter by name, description, vendor, or config keys
// @QueryParam: page     | int    | page number (1-based)
// @QueryParam: size     | int    | items per page
// @Return: EntitiesResponse<WorkflowTemplate>
func (h *TemplatesEndpoint) list(w http.ResponseWriter, r *http.Request) {
	category := queryString(r, "category", "")
	vendor := queryString(r, "vendor", "")
	search := queryString(r, "search", "")
	page := queryInt(r, "page", 1)
	size := queryInt(r, "size", 100)

	tmpls, total, err := h.service.ListTemplates(r.Context(), category, vendor, search, page, size)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntitiesResponse(tmpls, page, size, total))
}

// Get a single workflow template by ID
// @Http: GET /api/v1/templates/{id}
// @PathParam: id | string | workflow template ID
// @Return: EntityResponse<WorkflowTemplate>
func (h *TemplatesEndpoint) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tmpl, err := h.service.GetTemplate(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewEntityResponse(tmpl))
}

// Get the embedded image for a workflow template by ID
// @Http: GET /api/v1/templates/{id}/image
// @PathParam: id | string | workflow template ID
func (h *TemplatesEndpoint) image(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	data, contentType, ok := loadEmbeddedTemplateImage(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Errorf("template image not found for %q", id))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// Create a new workflow template
// @Http: POST /api/v1/templates
// @BodyParam: body | WorkflowTemplate | workflow template JSON
// @Return: EntityResponse<WorkflowTemplate>
func (h *TemplatesEndpoint) create(w http.ResponseWriter, r *http.Request) {
	var tmpl model.WorkflowTemplate
	if err := json.NewDecoder(r.Body).Decode(&tmpl); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	created, err := h.service.CreateTemplate(r.Context(), &tmpl)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, yaafrest.NewEntityResponse(created))
}

// Update an existing workflow template
// @Http: PUT /api/v1/templates/{id}
// @PathParam: id | string | workflow template ID
// @BodyParam: body | WorkflowTemplate | updated workflow template JSON
// @Return: EntityResponse<WorkflowTemplate>
func (h *TemplatesEndpoint) update(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var tmpl model.WorkflowTemplate
	if err := json.NewDecoder(r.Body).Decode(&tmpl); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	updated, err := h.service.UpdateTemplate(r.Context(), id, &tmpl)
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

// Delete a workflow template
// @Http: DELETE /api/v1/templates/{id}
// @PathParam: id | string | workflow template ID
// @Return: ActionResponse
func (h *TemplatesEndpoint) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteTemplate(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, yaafrest.NewActionResponse("deleted", id))
}

package server

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-yaaf/yaaf-common-net/web"
	yaafrest "github.com/go-yaaf/yaaf-common/rest"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// TemplatesEndpoint exposes REST routes for listing, creating, updating, deleting workflow templates,
// and serving embedded/configured template logo images.
// @Service: TemplatesService
// @Path: /api/v1/templates
// @ResourceGroup: Workflow Templates
type TemplatesEndpoint struct {
	web.BaseEndPoint
	service  *WorkflowService
	basePath string
	skip     int
	role     int
}

// NewTemplatesEndpoint creates a new TemplatesEndpoint.
func NewTemplatesEndpoint(service *WorkflowService, opts ...EndpointOption) web.RestEndpoint {
	cfg := defaultEndpointConfig(opts...)
	return &TemplatesEndpoint{
		service:  service,
		basePath: cfg.basePath,
		skip:     cfg.skip,
		role:     cfg.role,
	}
}

func (h *TemplatesEndpoint) Path() string { return h.basePath + "/templates" }

func (h *TemplatesEndpoint) RestEntries() []web.RestEntry {
	imageSkip := h.skip
	if imageSkip == 0 {
		imageSkip = web.APIKEY | web.TOKEN
	}
	return []web.RestEntry{
		{Method: http.MethodGet, Path: "", Handler: h.list, Skip: h.skip, Role: h.role},
		{Method: http.MethodPost, Path: "", Handler: h.create, Skip: h.skip, Role: h.role},
		{Method: http.MethodGet, Path: "/:id/image", Handler: h.image, Skip: imageSkip, Role: h.role},
		{Method: http.MethodGet, Path: "/:id", Handler: h.get, Skip: h.skip, Role: h.role},
		{Method: http.MethodPut, Path: "/:id", Handler: h.update, Skip: h.skip, Role: h.role},
		{Method: http.MethodDelete, Path: "/:id", Handler: h.delete, Skip: h.skip, Role: h.role},
	}
}

func (h *TemplatesEndpoint) list(c *gin.Context) {
	category := h.GetParamAsString(c, "category", "")
	vendor := h.GetParamAsString(c, "vendor", "")
	search := h.GetParamAsString(c, "search", "")
	page := h.GetParamAsInt(c, "page", 1)
	size := h.GetParamAsInt(c, "size", 100)

	tmpls, total, err := h.service.ListTemplates(c.Request.Context(), category, vendor, search, page, size)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntitiesResponse(tmpls, page, size, total))
}

func (h *TemplatesEndpoint) get(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	tmpl, err := h.service.GetTemplate(c.Request.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewEntityResponse(tmpl))
}

func (h *TemplatesEndpoint) image(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	data, contentType, ok := h.service.LoadTemplateImage(id)
	if !ok {
		writeError(c, http.StatusNotFound, fmt.Errorf("template image not found for %q", id))
		return
	}
	c.Data(http.StatusOK, contentType, data)
}

func (h *TemplatesEndpoint) create(c *gin.Context) {
	var tmpl model.WorkflowTemplate
	if err := decodeJSONBody(c, &tmpl); err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	created, err := h.service.CreateTemplate(c.Request.Context(), &tmpl)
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

func (h *TemplatesEndpoint) update(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	var tmpl model.WorkflowTemplate
	if err := decodeJSONBody(c, &tmpl); err != nil {
		writeError(c, bodyReadStatus(err), err)
		return
	}
	updated, err := h.service.UpdateTemplate(c.Request.Context(), id, &tmpl)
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

func (h *TemplatesEndpoint) delete(c *gin.Context) {
	id := h.GetPathParamAsString(c, "id", "")
	if err := h.service.DeleteTemplate(c.Request.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if isNotFoundErr(err) {
			status = http.StatusNotFound
		}
		writeError(c, status, err)
		return
	}
	writeJSON(c, http.StatusOK, yaafrest.NewActionResponse("deleted", id))
}

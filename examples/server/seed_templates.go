package main

import (
	"context"
	"embed"
	"io/fs"
	"strings"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

//go:embed templates/*.json templates/*.png
var embeddedTemplateFS embed.FS

// seedSampleTemplates populates the database from embedded JSON template files
// under examples/server/templates/*.json when not already present.
func seedSampleTemplates(ctx context.Context, svc *WorkflowService) error {
	templates, err := buildSampleTemplates()
	if err != nil {
		return err
	}
	for _, tmpl := range templates {
		if _, err := svc.GetTemplate(ctx, tmpl.Id); err == nil {
			continue
		}
		if _, err := svc.CreateTemplate(ctx, tmpl); err != nil {
			return err
		}
	}
	return nil
}

func buildSampleTemplates() ([]*model.WorkflowTemplate, error) {
	return workflow.LoadTemplatesFromFS(embeddedTemplateFS, "templates/*.json")
}

// loadEmbeddedTemplateImage reads the embedded image matching a template ID (e.g. "checkpoint-quantum.png").
func loadEmbeddedTemplateImage(id string) ([]byte, string, bool) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" || strings.ContainsAny(cleanID, `/\`) || strings.Contains(cleanID, "..") {
		return nil, "", false
	}

	candidates := []struct {
		ext         string
		contentType string
	}{
		{".png", "image/png"},
		{".svg", "image/svg+xml"},
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".webp", "image/webp"},
	}

	for _, c := range candidates {
		data, err := fs.ReadFile(embeddedTemplateFS, "templates/"+cleanID+c.ext)
		if err == nil && len(data) > 0 {
			return data, c.contentType, true
		}
	}
	return nil, "", false
}

package workflow

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// ToJSON serializes a workflow definition to indented JSON after validating it.
func ToJSON(d *model.WorkflowDefinition) ([]byte, error) {
	if err := ValidateDefinition(d); err != nil {
		return nil, err
	}
	return json.MarshalIndent(d, "", "  ")
}

// FromJSON deserializes a workflow definition from JSON and validates it.
func FromJSON(data []byte) (*model.WorkflowDefinition, error) {
	var def model.WorkflowDefinition
	if err := json.Unmarshal(data, &def); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
	}
	if err := ValidateDefinition(&def); err != nil {
		return nil, err
	}
	return &def, nil
}

// SaveToFile writes the workflow definition as formatted JSON to the given file path.
func SaveToFile(d *model.WorkflowDefinition, path string) error {
	data, err := ToJSON(d)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadFromFile reads and validates a workflow definition from a JSON file.
func LoadFromFile(path string) (*model.WorkflowDefinition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return FromJSON(data)
}

// TemplateToJSON serializes a WorkflowTemplate to indented JSON after validating it.
func TemplateToJSON(t *model.WorkflowTemplate) ([]byte, error) {
	if err := ValidateTemplate(t); err != nil {
		return nil, err
	}
	return json.MarshalIndent(t, "", "  ")
}

// TemplateFromJSON deserializes a WorkflowTemplate from JSON, applies sensible metadata defaults,
// and validates its structure and category.
func TemplateFromJSON(data []byte) (*model.WorkflowTemplate, error) {
	var tmpl model.WorkflowTemplate
	if err := json.Unmarshal(data, &tmpl); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidTemplate, err)
	}
	if normCat, ok := model.TemplateCategories.Normalize(tmpl.Category); ok {
		tmpl.Category = normCat
	}
	if strings.TrimSpace(tmpl.Version) == "" {
		tmpl.Version = "1.0"
	}
	now := entity.Now()
	if tmpl.CreatedOn == 0 {
		tmpl.CreatedOn = now
	}
	if tmpl.UpdatedOn == 0 {
		tmpl.UpdatedOn = now
	}
	if tmpl.Props == nil {
		tmpl.Props = make(entity.Json)
	}
	if err := ValidateTemplate(&tmpl); err != nil {
		return nil, err
	}
	return &tmpl, nil
}

// LoadTemplatesFromFS reads, parses, and validates all WorkflowTemplate JSON files matching pattern in fsys.
// Matching file paths are processed in deterministic sorted order.
func LoadTemplatesFromFS(fsys fs.FS, pattern string) ([]*model.WorkflowTemplate, error) {
	if fsys == nil {
		return nil, fmt.Errorf("%w: filesystem is nil", ErrInvalidTemplate)
	}
	paths, err := fs.Glob(fsys, pattern)
	if err != nil {
		return nil, fmt.Errorf("glob template files %q: %w", pattern, err)
	}
	sort.Strings(paths)

	out := make([]*model.WorkflowTemplate, 0, len(paths))
	for _, p := range paths {
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, fmt.Errorf("read template %q: %w", p, err)
		}
		tmpl, err := TemplateFromJSON(raw)
		if err != nil {
			return nil, fmt.Errorf("load template %q: %w", p, err)
		}
		out = append(out, tmpl)
	}
	return out, nil
}

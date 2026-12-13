package workflow

import (
	"encoding/json"
	"fmt"
	"os"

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

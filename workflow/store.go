package workflow

import (
	"context"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// Store combines InstanceStore, DefinitionStore, and TemplateStore for unified workflow persistence.
type Store interface {
	InstanceStore
	DefinitionStore
	TemplateStore
}

// InstanceStore defines persistence operations for tracking workflow instances.
type InstanceStore interface {
	SaveInstance(ctx context.Context, inst *model.WorkflowInstance) error
	GetInstance(ctx context.Context, id string) (*model.WorkflowInstance, error)
	ListInstances(ctx context.Context, filter model.InstanceFilter) ([]*model.WorkflowInstance, error)
	DeleteInstance(ctx context.Context, id string) error
}

// DefinitionStore defines persistence operations for workflow definitions.
type DefinitionStore interface {
	SaveDefinition(ctx context.Context, def *model.WorkflowDefinition) error
	GetDefinition(ctx context.Context, id string) (*model.WorkflowDefinition, error)
	ListDefinitions(ctx context.Context) ([]*model.WorkflowDefinition, error)
	DeleteDefinition(ctx context.Context, id string) error
}

// TemplateStore defines persistence operations for workflow templates.
type TemplateStore interface {
	SaveTemplate(ctx context.Context, tmpl *model.WorkflowTemplate) error
	GetTemplate(ctx context.Context, id string) (*model.WorkflowTemplate, error)
	ListTemplates(ctx context.Context, filter model.TemplateFilter) ([]*model.WorkflowTemplate, error)
	DeleteTemplate(ctx context.Context, id string) error
}

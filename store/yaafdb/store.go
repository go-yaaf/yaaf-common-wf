package yaafdb

import (
	"context"
	"fmt"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Option configures a yaafdb Store.
type Option func(*storeConfig)

type storeConfig struct {
	shardKey string
}

// WithShardKey sets an optional yaaf-common sharding/tenant key for all queries and writes.
func WithShardKey(key string) Option {
	return func(c *storeConfig) {
		c.shardKey = key
	}
}

// Store implements workflow.InstanceStore, workflow.DefinitionStore, and workflow.TemplateStore
// by delegating to workflow.DBStore backed by a yaaf-common database.IDatabase.
type Store struct {
	inner *workflow.DBStore
}

var (
	_ workflow.InstanceStore   = (*Store)(nil)
	_ workflow.DefinitionStore = (*Store)(nil)
	_ workflow.TemplateStore   = (*Store)(nil)
)

// NewStore creates a new yaaf-common IDatabase-backed workflow store.
func NewStore(db database.IDatabase, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("yaafdb: database cannot be nil")
	}
	var cfg storeConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	inner, err := workflow.NewDBStore(db, db, cfg.shardKey)
	if err != nil {
		return nil, err
	}
	return &Store{inner: inner}, nil
}

// InitDDL creates the workflow tables and indexes via IDatabase.ExecuteDDL.
func (s *Store) InitDDL(ctx context.Context) error {
	return s.inner.InitDDL(ctx)
}

// SaveInstance inserts or updates a model.WorkflowInstance in the database.
func (s *Store) SaveInstance(ctx context.Context, inst *model.WorkflowInstance) error {
	return s.inner.SaveInstance(ctx, inst)
}

// GetInstance retrieves a model.WorkflowInstance by ID.
func (s *Store) GetInstance(ctx context.Context, id string) (*model.WorkflowInstance, error) {
	return s.inner.GetInstance(ctx, id)
}

// ListInstances queries workflow instances matching the provided filter, ordered newest-first.
func (s *Store) ListInstances(ctx context.Context, filter model.InstanceFilter) ([]*model.WorkflowInstance, error) {
	return s.inner.ListInstances(ctx, filter)
}

// DeleteInstance deletes a model.WorkflowInstance by ID.
func (s *Store) DeleteInstance(ctx context.Context, id string) error {
	return s.inner.DeleteInstance(ctx, id)
}

// SaveDefinition validates and upserts a model.WorkflowDefinition in the database.
func (s *Store) SaveDefinition(ctx context.Context, def *model.WorkflowDefinition) error {
	return s.inner.SaveDefinition(ctx, def)
}

// GetDefinition retrieves a model.WorkflowDefinition by ID.
func (s *Store) GetDefinition(ctx context.Context, id string) (*model.WorkflowDefinition, error) {
	return s.inner.GetDefinition(ctx, id)
}

// ListDefinitions returns all stored model.WorkflowDefinition entities sorted by ID.
func (s *Store) ListDefinitions(ctx context.Context) ([]*model.WorkflowDefinition, error) {
	return s.inner.ListDefinitions(ctx)
}

// DeleteDefinition deletes a model.WorkflowDefinition by ID.
func (s *Store) DeleteDefinition(ctx context.Context, id string) error {
	return s.inner.DeleteDefinition(ctx, id)
}

// SaveTemplate validates and upserts a model.WorkflowTemplate in the database.
func (s *Store) SaveTemplate(ctx context.Context, tmpl *model.WorkflowTemplate) error {
	return s.inner.SaveTemplate(ctx, tmpl)
}

// GetTemplate retrieves a model.WorkflowTemplate by ID.
func (s *Store) GetTemplate(ctx context.Context, id string) (*model.WorkflowTemplate, error) {
	return s.inner.GetTemplate(ctx, id)
}

// ListTemplates queries model.WorkflowTemplate entities matching filter criteria, sorted by Name then Id.
func (s *Store) ListTemplates(ctx context.Context, filter model.TemplateFilter) ([]*model.WorkflowTemplate, error) {
	return s.inner.ListTemplates(ctx, filter)
}

// DeleteTemplate deletes a model.WorkflowTemplate by ID.
func (s *Store) DeleteTemplate(ctx context.Context, id string) error {
	return s.inner.DeleteTemplate(ctx, id)
}

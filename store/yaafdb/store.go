package yaafdb

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Option configures a yaafdb Store.
type Option func(*Store)

// WithShardKey sets an optional yaaf-common sharding/tenant key for all queries and writes.
func WithShardKey(key string) Option {
	return func(s *Store) {
		s.shardKey = key
	}
}

// Store implements workflow.InstanceStore, workflow.DefinitionStore, and workflow.TemplateStore
// backed directly by a yaaf-common database.IDatabase.
type Store struct {
	mu       sync.RWMutex
	db       database.IDatabase
	shardKey string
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
	s := &Store{db: db}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// InitDDL creates the workflow tables and indexes via IDatabase.ExecuteDDL.
func (s *Store) InitDDL() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	instTable := model.NewWorkflowInstance().TABLE()
	defTable := model.NewWorkflowDefinition().TABLE()
	tmplTable := model.NewWorkflowTemplate().TABLE()
	ddl := map[string][]string{
		instTable: {"workflowId", "status", "startedOn"},
		defTable:  {"name", "version"},
		tmplTable: {"name", "category", "vendor"},
	}
	return s.db.ExecuteDDL(ddl)
}

func (s *Store) keys() []string {
	if s.shardKey == "" {
		return nil
	}
	return []string{s.shardKey}
}

// SaveInstance inserts or updates a model.WorkflowInstance in the database.
func (s *Store) SaveInstance(_ context.Context, inst *model.WorkflowInstance) error {
	if inst == nil || inst.Id == "" {
		return fmt.Errorf("yaafdb: instance id is required")
	}
	cp := inst.Clone()
	if cp.CreatedOn == 0 {
		cp.CreatedOn = entity.Now()
	}
	cp.UpdatedOn = entity.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Upsert(cp)
	if err != nil {
		return fmt.Errorf("yaafdb: upsert instance %q: %w", inst.Id, err)
	}
	return nil
}

// GetInstance retrieves a model.WorkflowInstance by ID.
func (s *Store) GetInstance(_ context.Context, id string) (*model.WorkflowInstance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exists, err := s.db.Exists(model.NewWorkflowInstance, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: check instance %q: %w", id, err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", workflow.ErrInstanceNotFound, id)
	}

	ent, err := s.db.Get(model.NewWorkflowInstance, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: get instance %q: %w", id, err)
	}
	inst, ok := ent.(*model.WorkflowInstance)
	if !ok || inst == nil {
		return nil, fmt.Errorf("%w: %s", workflow.ErrInstanceNotFound, id)
	}
	return inst.Clone(), nil
}

// ListInstances queries workflow instances matching the provided filter, ordered newest-first.
func (s *Store) ListInstances(_ context.Context, filter model.InstanceFilter) ([]*model.WorkflowInstance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := s.db.Query(model.NewWorkflowInstance)
	if filter.WorkflowId != "" {
		q = q.Filter(database.F("workflowId").Eq(filter.WorkflowId))
	}
	if filter.Status != model.WorkflowStatusCodes.UNDEFINED {
		q = q.Filter(database.F("status").Eq(filter.Status))
	}
	q = q.Sort("startedOn-")

	entities, _, err := q.Find(s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: list instances: %w", err)
	}

	results := make([]*model.WorkflowInstance, 0, len(entities))
	for _, ent := range entities {
		inst, ok := ent.(*model.WorkflowInstance)
		if !ok || inst == nil {
			continue
		}
		results = append(results, inst.Clone())
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].StartedOn == results[j].StartedOn {
			return results[i].Id < results[j].Id
		}
		return results[i].StartedOn > results[j].StartedOn
	})

	if filter.Offset > 0 {
		if filter.Offset >= len(results) {
			return []*model.WorkflowInstance{}, nil
		}
		results = results[filter.Offset:]
	}
	if filter.Limit > 0 && filter.Limit < len(results) {
		results = results[:filter.Limit]
	}

	return results, nil
}

// DeleteInstance deletes a model.WorkflowInstance by ID.
func (s *Store) DeleteInstance(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exists, err := s.db.Exists(model.NewWorkflowInstance, id, s.keys()...)
	if err != nil {
		return fmt.Errorf("yaafdb: check instance %q: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", workflow.ErrInstanceNotFound, id)
	}
	if err := s.db.Delete(model.NewWorkflowInstance, id, s.keys()...); err != nil {
		return fmt.Errorf("yaafdb: delete instance %q: %w", id, err)
	}
	return nil
}

// SaveDefinition validates and upserts a model.WorkflowDefinition in the database.
func (s *Store) SaveDefinition(_ context.Context, def *model.WorkflowDefinition) error {
	if err := workflow.ValidateDefinition(def); err != nil {
		return err
	}
	cp := *def
	cp.Config = append([]entity.Tuple[string, string](nil), def.Config...)
	if def.Context != nil {
		cpCtx := make(entity.Json, len(def.Context))
		for k, v := range def.Context {
			cpCtx[k] = v
		}
		cp.Context = cpCtx
	}
	if cp.CreatedOn == 0 {
		cp.CreatedOn = entity.Now()
	}
	cp.UpdatedOn = entity.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Upsert(&cp)
	if err != nil {
		return fmt.Errorf("yaafdb: upsert definition %q: %w", def.Id, err)
	}
	return nil
}

// GetDefinition retrieves a model.WorkflowDefinition by ID.
func (s *Store) GetDefinition(_ context.Context, id string) (*model.WorkflowDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exists, err := s.db.Exists(model.NewWorkflowDefinition, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: check definition %q: %w", id, err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", workflow.ErrDefinitionNotFound, id)
	}

	ent, err := s.db.Get(model.NewWorkflowDefinition, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: get definition %q: %w", id, err)
	}
	def, ok := ent.(*model.WorkflowDefinition)
	if !ok || def == nil {
		return nil, fmt.Errorf("%w: %s", workflow.ErrDefinitionNotFound, id)
	}
	return def, nil
}

// ListDefinitions returns all stored model.WorkflowDefinition entities sorted by ID.
func (s *Store) ListDefinitions(_ context.Context) ([]*model.WorkflowDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entities, _, err := s.db.Query(model.NewWorkflowDefinition).Find(s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: list definitions: %w", err)
	}

	defs := make([]*model.WorkflowDefinition, 0, len(entities))
	for _, ent := range entities {
		def, ok := ent.(*model.WorkflowDefinition)
		if !ok || def == nil {
			continue
		}
		defs = append(defs, def)
	}
	sort.Slice(defs, func(i, j int) bool {
		return defs[i].Id < defs[j].Id
	})
	return defs, nil
}

// DeleteDefinition deletes a model.WorkflowDefinition by ID.
func (s *Store) DeleteDefinition(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exists, err := s.db.Exists(model.NewWorkflowDefinition, id, s.keys()...)
	if err != nil {
		return fmt.Errorf("yaafdb: check definition %q: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", workflow.ErrDefinitionNotFound, id)
	}
	if err := s.db.Delete(model.NewWorkflowDefinition, id, s.keys()...); err != nil {
		return fmt.Errorf("yaafdb: delete definition %q: %w", id, err)
	}
	return nil
}

// SaveTemplate validates and upserts a model.WorkflowTemplate in the database.
func (s *Store) SaveTemplate(_ context.Context, tmpl *model.WorkflowTemplate) error {
	if err := workflow.ValidateTemplate(tmpl); err != nil {
		return err
	}
	cp := *tmpl
	if normCat, ok := model.TemplateCategories.Normalize(cp.Category); ok {
		cp.Category = normCat
	}
	cp.Config = append([]entity.Tuple[string, string](nil), tmpl.Config...)
	if tmpl.Context != nil {
		cpCtx := make(entity.Json, len(tmpl.Context))
		for k, v := range tmpl.Context {
			cpCtx[k] = v
		}
		cp.Context = cpCtx
	}
	if cp.CreatedOn == 0 {
		cp.CreatedOn = entity.Now()
	}
	cp.UpdatedOn = entity.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Upsert(&cp)
	if err != nil {
		return fmt.Errorf("yaafdb: upsert template %q: %w", tmpl.Id, err)
	}
	return nil
}

// GetTemplate retrieves a model.WorkflowTemplate by ID.
func (s *Store) GetTemplate(_ context.Context, id string) (*model.WorkflowTemplate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exists, err := s.db.Exists(model.NewWorkflowTemplate, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: check template %q: %w", id, err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", workflow.ErrTemplateNotFound, id)
	}

	ent, err := s.db.Get(model.NewWorkflowTemplate, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: get template %q: %w", id, err)
	}
	tmpl, ok := ent.(*model.WorkflowTemplate)
	if !ok || tmpl == nil {
		return nil, fmt.Errorf("%w: %s", workflow.ErrTemplateNotFound, id)
	}
	return tmpl, nil
}

// ListTemplates queries model.WorkflowTemplate entities matching filter criteria, sorted by Name then Id.
func (s *Store) ListTemplates(_ context.Context, filter model.TemplateFilter) ([]*model.WorkflowTemplate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entities, _, err := s.db.Query(model.NewWorkflowTemplate).Find(s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("yaafdb: list templates: %w", err)
	}

	catFilter := strings.ToLower(strings.TrimSpace(filter.Category))
	vendorFilter := strings.ToLower(strings.TrimSpace(filter.Vendor))
	searchFilter := strings.ToLower(strings.TrimSpace(filter.Search))

	results := make([]*model.WorkflowTemplate, 0, len(entities))
	for _, ent := range entities {
		tmpl, ok := ent.(*model.WorkflowTemplate)
		if !ok || tmpl == nil {
			continue
		}
		if catFilter != "" && strings.ToLower(strings.TrimSpace(tmpl.Category)) != catFilter {
			continue
		}
		if vendorFilter != "" && !strings.Contains(strings.ToLower(tmpl.Vendor), vendorFilter) {
			continue
		}
		if searchFilter != "" && !templateMatchesSearch(tmpl, searchFilter) {
			continue
		}
		results = append(results, tmpl)
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Name == results[j].Name {
			return results[i].Id < results[j].Id
		}
		return results[i].Name < results[j].Name
	})

	if filter.Offset > 0 {
		if filter.Offset >= len(results) {
			return []*model.WorkflowTemplate{}, nil
		}
		results = results[filter.Offset:]
	}
	if filter.Limit > 0 && filter.Limit < len(results) {
		results = results[:filter.Limit]
	}

	return results, nil
}

func templateMatchesSearch(tmpl *model.WorkflowTemplate, q string) bool {
	if strings.Contains(strings.ToLower(tmpl.Id), q) ||
		strings.Contains(strings.ToLower(tmpl.Name), q) ||
		strings.Contains(strings.ToLower(tmpl.Description), q) ||
		strings.Contains(strings.ToLower(tmpl.Category), q) ||
		strings.Contains(strings.ToLower(tmpl.Vendor), q) {
		return true
	}
	for _, cfg := range tmpl.Config {
		if strings.Contains(strings.ToLower(cfg.Key), q) {
			return true
		}
	}
	return false
}

// DeleteTemplate deletes a model.WorkflowTemplate by ID.
func (s *Store) DeleteTemplate(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exists, err := s.db.Exists(model.NewWorkflowTemplate, id, s.keys()...)
	if err != nil {
		return fmt.Errorf("yaafdb: check template %q: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", workflow.ErrTemplateNotFound, id)
	}
	if err := s.db.Delete(model.NewWorkflowTemplate, id, s.keys()...); err != nil {
		return fmt.Errorf("yaafdb: delete template %q: %w", id, err)
	}
	return nil
}

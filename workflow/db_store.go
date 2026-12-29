package workflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
)

// DBStore implements Store backed by two yaaf-common database.IDatabase handles:
// mainDB stores definitions (wf_def) and templates (wf_tmpl), and instanceDB stores
// workflow instances (wf_inst). When instanceDB is nil it defaults to mainDB.
type DBStore struct {
	mu         sync.RWMutex
	mainDB     database.IDatabase
	instanceDB database.IDatabase
	shardKey   string
}

var _ Store = (*DBStore)(nil)

// NewDBStore creates a DBStore backed by mainDB and optional instanceDB (which defaults to mainDB when nil).
func NewDBStore(mainDB, instanceDB database.IDatabase, shardKey string) (*DBStore, error) {
	if !isConcreteNonNil(mainDB) {
		return nil, fmt.Errorf("workflow: main database cannot be nil")
	}
	if !isConcreteNonNil(instanceDB) {
		instanceDB = mainDB
	}
	return &DBStore{
		mainDB:     mainDB,
		instanceDB: instanceDB,
		shardKey:   shardKey,
	}, nil
}

// InitDDL creates workflow tables and indexes via IDatabase.ExecuteDDL.
// When instanceDB is separate from mainDB, instance DDL runs on instanceDB and
// definition/template DDL runs on mainDB.
func (s *DBStore) InitDDL(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	instTable := model.NewWorkflowInstance().TABLE()
	defTable := model.NewWorkflowDefinition().TABLE()
	tmplTable := model.NewWorkflowTemplate().TABLE()

	if s.instanceDB == s.mainDB {
		ddl := map[string][]string{
			instTable: {"workflowId", "status", "startedOn"},
			defTable:  {"name", "version"},
			tmplTable: {"name", "category", "vendor"},
		}
		return s.mainDB.ExecuteDDL(ctx, ddl)
	}

	mainDDL := map[string][]string{
		defTable:  {"name", "version"},
		tmplTable: {"name", "category", "vendor"},
	}
	if err := s.mainDB.ExecuteDDL(ctx, mainDDL); err != nil {
		return fmt.Errorf("workflow: init main db ddl: %w", err)
	}
	instDDL := map[string][]string{
		instTable: {"workflowId", "status", "startedOn"},
	}
	if err := s.instanceDB.ExecuteDDL(ctx, instDDL); err != nil {
		return fmt.Errorf("workflow: init instance db ddl: %w", err)
	}
	return nil
}

func (s *DBStore) keys() []string {
	if s.shardKey == "" {
		return nil
	}
	return []string{s.shardKey}
}

// SaveInstance inserts or updates a model.WorkflowInstance in instanceDB.
func (s *DBStore) SaveInstance(ctx context.Context, inst *model.WorkflowInstance) error {
	if inst == nil || inst.Id == "" {
		return fmt.Errorf("workflow: instance id is required")
	}
	cp := inst.Clone()
	if cp.CreatedOn == 0 {
		cp.CreatedOn = entity.Now()
	}
	cp.UpdatedOn = entity.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.instanceDB.Upsert(ctx, cp); err != nil {
		return fmt.Errorf("workflow: upsert instance %q: %w", inst.Id, err)
	}
	return nil
}

// GetInstance retrieves a model.WorkflowInstance by ID from instanceDB.
func (s *DBStore) GetInstance(ctx context.Context, id string) (*model.WorkflowInstance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exists, err := s.instanceDB.Exists(ctx, model.NewWorkflowInstance, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: check instance %q: %w", id, err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrInstanceNotFound, id)
	}

	ent, err := s.instanceDB.Get(ctx, model.NewWorkflowInstance, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: get instance %q: %w", id, err)
	}
	inst, ok := ent.(*model.WorkflowInstance)
	if !ok || inst == nil {
		return nil, fmt.Errorf("%w: %s", ErrInstanceNotFound, id)
	}
	return inst.Clone(), nil
}

// ListInstances queries workflow instances from instanceDB matching filter, ordered newest-first.
func (s *DBStore) ListInstances(ctx context.Context, filter model.InstanceFilter) ([]*model.WorkflowInstance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := s.instanceDB.Query(model.NewWorkflowInstance)
	if filter.WorkflowId != "" {
		q = q.Filter(database.F("workflowId").Eq(filter.WorkflowId))
	}
	if filter.Status != model.WorkflowStatusCodes.UNDEFINED {
		q = q.Filter(database.F("status").Eq(filter.Status))
	}
	q = q.Sort("startedOn-")

	entities, _, err := q.Find(ctx, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: list instances: %w", err)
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

// DeleteInstance deletes a model.WorkflowInstance by ID from instanceDB.
func (s *DBStore) DeleteInstance(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exists, err := s.instanceDB.Exists(ctx, model.NewWorkflowInstance, id, s.keys()...)
	if err != nil {
		return fmt.Errorf("workflow: check instance %q: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrInstanceNotFound, id)
	}
	if err := s.instanceDB.Delete(ctx, model.NewWorkflowInstance, id, s.keys()...); err != nil {
		return fmt.Errorf("workflow: delete instance %q: %w", id, err)
	}
	return nil
}

// SaveDefinition validates and upserts a model.WorkflowDefinition in mainDB.
func (s *DBStore) SaveDefinition(ctx context.Context, def *model.WorkflowDefinition) error {
	if err := ValidateDefinition(def); err != nil {
		return err
	}
	cp := *def
	cp.Config = append([]entity.Tuple[string, string](nil), def.Config...)
	cp.Context = deepCloneJsonMap(def.Context)
	if cp.CreatedOn == 0 {
		cp.CreatedOn = entity.Now()
	}
	cp.UpdatedOn = entity.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.mainDB.Upsert(ctx, &cp); err != nil {
		return fmt.Errorf("workflow: upsert definition %q: %w", def.Id, err)
	}
	return nil
}

// GetDefinition retrieves a model.WorkflowDefinition by ID from mainDB.
func (s *DBStore) GetDefinition(ctx context.Context, id string) (*model.WorkflowDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exists, err := s.mainDB.Exists(ctx, model.NewWorkflowDefinition, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: check definition %q: %w", id, err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrDefinitionNotFound, id)
	}

	ent, err := s.mainDB.Get(ctx, model.NewWorkflowDefinition, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: get definition %q: %w", id, err)
	}
	def, ok := ent.(*model.WorkflowDefinition)
	if !ok || def == nil {
		return nil, fmt.Errorf("%w: %s", ErrDefinitionNotFound, id)
	}
	return def, nil
}

// ListDefinitions returns all stored model.WorkflowDefinition entities from mainDB sorted by ID.
func (s *DBStore) ListDefinitions(ctx context.Context) ([]*model.WorkflowDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entities, _, err := s.mainDB.Query(model.NewWorkflowDefinition).Find(ctx, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: list definitions: %w", err)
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

// DeleteDefinition deletes a model.WorkflowDefinition by ID from mainDB.
func (s *DBStore) DeleteDefinition(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exists, err := s.mainDB.Exists(ctx, model.NewWorkflowDefinition, id, s.keys()...)
	if err != nil {
		return fmt.Errorf("workflow: check definition %q: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrDefinitionNotFound, id)
	}
	if err := s.mainDB.Delete(ctx, model.NewWorkflowDefinition, id, s.keys()...); err != nil {
		return fmt.Errorf("workflow: delete definition %q: %w", id, err)
	}
	return nil
}

// SaveTemplate validates and upserts a model.WorkflowTemplate in mainDB.
func (s *DBStore) SaveTemplate(ctx context.Context, tmpl *model.WorkflowTemplate) error {
	if err := ValidateTemplate(tmpl); err != nil {
		return err
	}
	cp := *tmpl
	if normCat, ok := model.TemplateCategories.Normalize(cp.Category); ok {
		cp.Category = normCat
	}
	cp.Config = append([]entity.Tuple[string, string](nil), tmpl.Config...)
	cp.Context = deepCloneJsonMap(tmpl.Context)
	if cp.CreatedOn == 0 {
		cp.CreatedOn = entity.Now()
	}
	cp.UpdatedOn = entity.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.mainDB.Upsert(ctx, &cp); err != nil {
		return fmt.Errorf("workflow: upsert template %q: %w", tmpl.Id, err)
	}
	return nil
}

// GetTemplate retrieves a model.WorkflowTemplate by ID from mainDB.
func (s *DBStore) GetTemplate(ctx context.Context, id string) (*model.WorkflowTemplate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exists, err := s.mainDB.Exists(ctx, model.NewWorkflowTemplate, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: check template %q: %w", id, err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrTemplateNotFound, id)
	}

	ent, err := s.mainDB.Get(ctx, model.NewWorkflowTemplate, id, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: get template %q: %w", id, err)
	}
	tmpl, ok := ent.(*model.WorkflowTemplate)
	if !ok || tmpl == nil {
		return nil, fmt.Errorf("%w: %s", ErrTemplateNotFound, id)
	}
	return tmpl, nil
}

// ListTemplates queries model.WorkflowTemplate entities from mainDB matching filter criteria, sorted by Name then Id.
func (s *DBStore) ListTemplates(ctx context.Context, filter model.TemplateFilter) ([]*model.WorkflowTemplate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entities, _, err := s.mainDB.Query(model.NewWorkflowTemplate).Find(ctx, s.keys()...)
	if err != nil {
		return nil, fmt.Errorf("workflow: list templates: %w", err)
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

// DeleteTemplate deletes a model.WorkflowTemplate by ID from mainDB.
func (s *DBStore) DeleteTemplate(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exists, err := s.mainDB.Exists(ctx, model.NewWorkflowTemplate, id, s.keys()...)
	if err != nil {
		return fmt.Errorf("workflow: check template %q: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrTemplateNotFound, id)
	}
	if err := s.mainDB.Delete(ctx, model.NewWorkflowTemplate, id, s.keys()...); err != nil {
		return fmt.Errorf("workflow: delete template %q: %w", id, err)
	}
	return nil
}

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/logger"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// ServiceOption configures optional behavior on WorkflowService.
type ServiceOption func(*WorkflowService)

// WithTemplateFS configures the filesystem and directory used by LoadTemplateImage
// to serve workflow template logo images (default dir: "templates").
func WithTemplateFS(fsys fs.FS, dir string) ServiceOption {
	return func(s *WorkflowService) {
		s.templateFS = fsys
		if clean := strings.Trim(strings.TrimSpace(dir), "/"); clean != "" {
			s.templateDir = clean
		}
	}
}

// WorkflowService encapsulates business logic for managing workflow definitions,
// workflow templates, running/canceling workflow instances, debugging, and task catalog queries.
type WorkflowService struct {
	store       workflow.Store
	registry    *workflow.TaskRegistry
	engine      *workflow.Engine
	templateFS  fs.FS
	templateDir string
}

// NewWorkflowService creates a new WorkflowService.
func NewWorkflowService(store workflow.Store, registry *workflow.TaskRegistry, engine *workflow.Engine, opts ...ServiceOption) *WorkflowService {
	svc := &WorkflowService{
		store:       store,
		registry:    registry,
		engine:      engine,
		templateDir: "templates",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// LoadTemplateImage loads an embedded/virtual template image matching id from the configured TemplateFS.
func (s *WorkflowService) LoadTemplateImage(id string) ([]byte, string, bool) {
	return LoadTemplateImageFromFS(s.templateFS, s.templateDir, id)
}

// region Definition operations ----------------------------------------------------------------------------------------

// ListDefinitions returns workflow definitions filtered by optional search text and paginated.
func (s *WorkflowService) ListDefinitions(ctx context.Context, search string, page, size int) ([]*model.WorkflowDefinition, int, error) {
	all, err := s.store.ListDefinitions(ctx)
	if err != nil {
		return nil, 0, err
	}

	q := strings.ToLower(strings.TrimSpace(search))
	filtered := make([]*model.WorkflowDefinition, 0, len(all))
	for _, def := range all {
		if q != "" &&
			!strings.Contains(strings.ToLower(def.Id), q) &&
			!strings.Contains(strings.ToLower(def.Name), q) &&
			!strings.Contains(strings.ToLower(def.Description), q) {
			continue
		}
		filtered = append(filtered, workflow.RedactDefinitionSecrets(def))
	}

	total := len(filtered)
	return paginateSlice(filtered, page, size), total, nil
}

// GetDefinition fetches a single workflow definition by ID with literal secrets redacted.
func (s *WorkflowService) GetDefinition(ctx context.Context, id string) (*model.WorkflowDefinition, error) {
	def, err := s.store.GetDefinition(ctx, id)
	if err != nil {
		return nil, err
	}
	return workflow.RedactDefinitionSecrets(def), nil
}

// CreateDefinition validates and creates a new workflow definition.
func (s *WorkflowService) CreateDefinition(ctx context.Context, def *model.WorkflowDefinition) (*model.WorkflowDefinition, error) {
	if def == nil {
		return nil, fmt.Errorf("%w: request body is empty", workflow.ErrInvalidDefinition)
	}
	if strings.TrimSpace(def.Id) == "" {
		def.Id = entity.GUID()
	}
	if def.StartStepId == "" && len(def.Steps) > 0 {
		def.StartStepId = def.Steps[0].Id
	}
	if strings.TrimSpace(def.Version) == "" {
		def.Version = "1.0"
	}
	if err := workflow.ValidateDefinition(def); err != nil {
		return nil, err
	}
	if _, err := s.store.GetDefinition(ctx, def.Id); err == nil {
		return nil, fmt.Errorf("%w: %s", workflow.ErrDefinitionAlreadyExists, def.Id)
	}
	if err := s.store.SaveDefinition(ctx, def); err != nil {
		return nil, err
	}
	if err := s.engine.SyncEntityChangeTriggers(ctx); err != nil {
		logger.Warn("failed to sync entity change triggers after creating definition %q: %s", def.Id, err.Error())
	}
	return s.GetDefinition(ctx, def.Id)
}

// UpdateDefinition validates and updates an existing workflow definition.
// Masked secret placeholders (workflow.RedactedPlaceholder) preserve the previously stored values.
func (s *WorkflowService) UpdateDefinition(ctx context.Context, id string, def *model.WorkflowDefinition) (*model.WorkflowDefinition, error) {
	if def == nil {
		return nil, fmt.Errorf("%w: request body is empty", workflow.ErrInvalidDefinition)
	}
	if id != "" {
		def.Id = id
	}
	existing, err := s.store.GetDefinition(ctx, def.Id)
	if err != nil {
		return nil, err
	}
	def.CreatedOn = existing.CreatedOn
	if strings.TrimSpace(def.Version) == "" {
		def.Version = "1.0"
	}
	workflow.RestoreRedactedDefinitionSecrets(def, existing)
	if err := workflow.ValidateDefinition(def); err != nil {
		return nil, err
	}
	if err := s.store.SaveDefinition(ctx, def); err != nil {
		return nil, err
	}
	if err := s.engine.SyncEntityChangeTriggers(ctx); err != nil {
		logger.Warn("failed to sync entity change triggers after updating definition %q: %s", def.Id, err.Error())
	}
	return s.GetDefinition(ctx, def.Id)
}

// DeleteDefinition removes a workflow definition by ID.
func (s *WorkflowService) DeleteDefinition(ctx context.Context, id string) error {
	return s.store.DeleteDefinition(ctx, id)
}

// ValidateDefinition checks structural integrity and whether all referenced tasks are registered
// and have any required concrete dependencies injected.
func (s *WorkflowService) ValidateDefinition(def *model.WorkflowDefinition) error {
	return s.engine.ValidateDefinition(def)
}

// endregion

// region Template operations ------------------------------------------------------------------------------------------

// ListTemplates returns workflow templates filtered by optional category, vendor, and search text, paginated.
func (s *WorkflowService) ListTemplates(ctx context.Context, category, vendor, search string, page, size int) ([]*model.WorkflowTemplate, int, error) {
	all, err := s.store.ListTemplates(ctx, model.TemplateFilter{
		Category: category,
		Vendor:   vendor,
		Search:   search,
	})
	if err != nil {
		return nil, 0, err
	}
	total := len(all)
	paged := paginateSlice(all, page, size)
	out := make([]*model.WorkflowTemplate, len(paged))
	for i, tmpl := range paged {
		out[i] = workflow.RedactTemplateSecrets(tmpl)
	}
	return out, total, nil
}

// GetTemplate fetches a single workflow template by ID with literal secrets redacted.
func (s *WorkflowService) GetTemplate(ctx context.Context, id string) (*model.WorkflowTemplate, error) {
	tmpl, err := s.store.GetTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	return workflow.RedactTemplateSecrets(tmpl), nil
}

// CreateTemplate validates and persists a new workflow template.
func (s *WorkflowService) CreateTemplate(ctx context.Context, tmpl *model.WorkflowTemplate) (*model.WorkflowTemplate, error) {
	if tmpl == nil {
		return nil, fmt.Errorf("%w: request body is empty", workflow.ErrInvalidTemplate)
	}
	if strings.TrimSpace(tmpl.Id) == "" {
		tmpl.Id = entity.GUID()
	}
	if tmpl.StartStepId == "" && len(tmpl.Steps) > 0 {
		tmpl.StartStepId = tmpl.Steps[0].Id
	}
	if strings.TrimSpace(tmpl.Version) == "" {
		tmpl.Version = "1.0"
	}
	if normCat, ok := model.TemplateCategories.Normalize(tmpl.Category); ok {
		tmpl.Category = normCat
	}
	if err := workflow.ValidateTemplateTasks(tmpl, s.registry); err != nil {
		return nil, err
	}
	if _, err := s.store.GetTemplate(ctx, tmpl.Id); err == nil {
		return nil, fmt.Errorf("%w: %s", workflow.ErrTemplateAlreadyExists, tmpl.Id)
	}
	if err := s.store.SaveTemplate(ctx, tmpl); err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, tmpl.Id)
}

// UpdateTemplate validates and updates an existing workflow template.
// Masked secret placeholders (workflow.RedactedPlaceholder) preserve the previously stored values.
func (s *WorkflowService) UpdateTemplate(ctx context.Context, id string, tmpl *model.WorkflowTemplate) (*model.WorkflowTemplate, error) {
	if tmpl == nil {
		return nil, fmt.Errorf("%w: request body is empty", workflow.ErrInvalidTemplate)
	}
	if id != "" {
		tmpl.Id = id
	}
	existing, err := s.store.GetTemplate(ctx, tmpl.Id)
	if err != nil {
		return nil, err
	}
	tmpl.CreatedOn = existing.CreatedOn
	if strings.TrimSpace(tmpl.Version) == "" {
		tmpl.Version = "1.0"
	}
	if normCat, ok := model.TemplateCategories.Normalize(tmpl.Category); ok {
		tmpl.Category = normCat
	}
	workflow.RestoreRedactedTemplateSecrets(tmpl, existing)
	if err := workflow.ValidateTemplateTasks(tmpl, s.registry); err != nil {
		return nil, err
	}
	if err := s.store.SaveTemplate(ctx, tmpl); err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, tmpl.Id)
}

// DeleteTemplate removes a workflow template by ID.
func (s *WorkflowService) DeleteTemplate(ctx context.Context, id string) error {
	return s.store.DeleteTemplate(ctx, id)
}

// endregion

// region Execution & Instance operations ------------------------------------------------------------------------------

// RunWorkflow executes a workflow definition synchronously and returns the final instance.
func (s *WorkflowService) RunWorkflow(ctx context.Context, definitionID string, input json.RawMessage) (*model.WorkflowInstance, error) {
	inst, err := s.engine.RunByID(ctx, definitionID, input)
	if err != nil {
		if inst != nil {
			return inst, err
		}
		return nil, err
	}
	return inst, nil
}

// StartWorkflow launches a workflow definition asynchronously and returns its instance ID.
func (s *WorkflowService) StartWorkflow(ctx context.Context, definitionID string, input json.RawMessage) (string, error) {
	def, err := s.store.GetDefinition(ctx, definitionID)
	if err != nil {
		return "", err
	}
	return s.engine.Start(context.WithoutCancel(ctx), def, input)
}

// ListInstances returns workflow instances filtered by workflowId/status and paginated.
func (s *WorkflowService) ListInstances(ctx context.Context, workflowID string, status model.WorkflowStatusCode, page, size int) ([]*model.WorkflowInstance, int, error) {
	all, err := s.store.ListInstances(ctx, model.InstanceFilter{
		WorkflowId: workflowID,
		Status:     status,
	})
	if err != nil {
		return nil, 0, err
	}
	total := len(all)
	return paginateSlice(all, page, size), total, nil
}

// GetInstance fetches a single workflow instance by ID.
func (s *WorkflowService) GetInstance(ctx context.Context, id string) (*model.WorkflowInstance, error) {
	return s.engine.GetInstance(ctx, id)
}

// CancelInstance requests cancellation of a running workflow instance.
func (s *WorkflowService) CancelInstance(id string) error {
	return s.engine.Cancel(id)
}

// StartDebugRequest configures a new interactive workflow debug session for a draft or stored workflow.
type StartDebugRequest struct {
	WorkflowId      string                    `json:"workflowId,omitempty"`
	Definition      *model.WorkflowDefinition `json:"definition,omitempty"`
	Input           json.RawMessage           `json:"input,omitempty"`
	Breakpoints     []string                  `json:"breakpoints,omitempty"`
	RunToBreakpoint bool                      `json:"runToBreakpoint,omitempty"`
}

// StartDebug starts an interactive step-by-step debug session for a draft Definition or stored WorkflowId.
func (s *WorkflowService) StartDebug(ctx context.Context, req StartDebugRequest) (*model.DebugSnapshot, error) {
	opts := []workflow.DebugOption{
		workflow.WithBreakpoints(req.Breakpoints...),
		workflow.WithPauseImmediately(!req.RunToBreakpoint),
	}
	input := req.Input
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}

	var (
		session *workflow.DebugSession
		err     error
	)
	if req.Definition != nil {
		session, err = s.engine.StartDebug(ctx, req.Definition, input, opts...)
	} else if strings.TrimSpace(req.WorkflowId) != "" {
		session, err = s.engine.StartDebugByID(ctx, req.WorkflowId, input, opts...)
	} else {
		return nil, fmt.Errorf("%w: either workflowId or definition is required", workflow.ErrInvalidDefinition)
	}
	if err != nil {
		return nil, err
	}
	return session.Snapshot(), nil
}

// ListDebugSessions lists active and recently finished debug session snapshots.
func (s *WorkflowService) ListDebugSessions() []*model.DebugSnapshot {
	return s.engine.ListDebugSessions()
}

// GetDebugSession returns the snapshot of a tracked debug session.
func (s *WorkflowService) GetDebugSession(sessionID string) (*model.DebugSnapshot, error) {
	session, err := s.engine.GetDebugSession(sessionID)
	if err != nil {
		return nil, err
	}
	return session.Snapshot(), nil
}

// StepDebugSession executes the next paused step of a debug session.
func (s *WorkflowService) StepDebugSession(ctx context.Context, sessionID string, input workflow.DebugStepInput) (*model.DebugSnapshot, error) {
	session, err := s.engine.GetDebugSession(sessionID)
	if err != nil {
		return nil, err
	}
	return session.StepNext(ctx, input)
}

// ContinueDebugSession resumes a paused debug session until the next breakpoint or completion.
func (s *WorkflowService) ContinueDebugSession(ctx context.Context, sessionID string) (*model.DebugSnapshot, error) {
	session, err := s.engine.GetDebugSession(sessionID)
	if err != nil {
		return nil, err
	}
	return session.Continue(ctx)
}

// UpdateDebugBreakpoints replaces the active breakpoints on a debug session.
func (s *WorkflowService) UpdateDebugBreakpoints(sessionID string, breakpoints []string) (*model.DebugSnapshot, error) {
	session, err := s.engine.GetDebugSession(sessionID)
	if err != nil {
		return nil, err
	}
	return session.SetBreakpoints(breakpoints), nil
}

// StopDebugSession aborts and removes a tracked debug session.
func (s *WorkflowService) StopDebugSession(sessionID string) (*model.DebugSnapshot, error) {
	return s.engine.RemoveDebugSession(sessionID)
}

// DeleteInstance removes a workflow instance record from storage.
func (s *WorkflowService) DeleteInstance(ctx context.Context, id string) error {
	return s.store.DeleteInstance(ctx, id)
}

// endregion

// region Task Catalog -------------------------------------------------------------------------------------------------

// TaskCatalog describes registered tasks and enum codes for frontend workflow builders.
type TaskCatalog struct {
	Tasks              []string       `json:"tasks"`
	StepTypes          map[string]int `json:"stepTypes"`
	TriggerTypes       map[string]int `json:"triggerTypes"`
	StatusCodes        map[string]int `json:"statusCodes"`
	TemplateCategories []string       `json:"templateCategories"`
}

// GetCatalog returns available tasks (filtered by engine dependencies) and enum code mappings.
func (s *WorkflowService) GetCatalog() TaskCatalog {
	return TaskCatalog{
		Tasks: s.engine.AvailableTasks(),
		StepTypes: map[string]int{
			"TASK":    model.StepTypeCodes.TASK,
			"FORK":    model.StepTypeCodes.FORK,
			"JOIN":    model.StepTypeCodes.JOIN,
			"INITIAL": model.StepTypeCodes.INITIAL,
			"FINAL":   model.StepTypeCodes.FINAL,
		},
		TriggerTypes: map[string]int{
			"MANUAL":        model.TriggerTypeCodes.MANUAL,
			"ENTITY_CHANGE": model.TriggerTypeCodes.ENTITY_CHANGE,
			"TIME":          model.TriggerTypeCodes.TIME,
		},
		StatusCodes: map[string]int{
			"PENDING":   model.WorkflowStatusCodes.PENDING,
			"RUNNING":   model.WorkflowStatusCodes.RUNNING,
			"COMPLETED": model.WorkflowStatusCodes.COMPLETED,
			"FAILED":    model.WorkflowStatusCodes.FAILED,
			"CANCELED":  model.WorkflowStatusCodes.CANCELED,
			"PAUSED":    model.WorkflowStatusCodes.PAUSED,
		},
		TemplateCategories: []string{
			model.TemplateCategories.EVENT,
			model.TemplateCategories.ALERT,
			model.TemplateCategories.INSIGHT,
			model.TemplateCategories.ACTION,
		},
	}
}

// endregion

func paginateSlice[T any](items []T, page, size int) []T {
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 100
	}
	start := (page - 1) * size
	if start >= len(items) {
		return []T{}
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

func isNotFoundErr(err error) bool {
	return errors.Is(err, workflow.ErrDefinitionNotFound) ||
		errors.Is(err, workflow.ErrTemplateNotFound) ||
		errors.Is(err, workflow.ErrInstanceNotFound) ||
		errors.Is(err, workflow.ErrDebugSessionNotFound)
}

func isConflictErr(err error) bool {
	return errors.Is(err, workflow.ErrDefinitionAlreadyExists) ||
		errors.Is(err, workflow.ErrTemplateAlreadyExists)
}

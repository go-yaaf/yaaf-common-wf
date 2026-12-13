package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// region Service structure and factory method -------------------------------------------------------------------------

// WorkflowService encapsulates business logic for managing workflow definitions,
// running/canceling workflow instances, and querying the task catalog.
type WorkflowService struct {
	store    workflow.Store
	registry *workflow.TaskRegistry
	engine   *workflow.Engine
}

// NewWorkflowService creates a new WorkflowService.
func NewWorkflowService(store workflow.Store, registry *workflow.TaskRegistry, engine *workflow.Engine) *WorkflowService {
	return &WorkflowService{
		store:    store,
		registry: registry,
		engine:   engine,
	}
}

// endregion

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
		filtered = append(filtered, def)
	}

	total := len(filtered)
	return paginateSlice(filtered, page, size), total, nil
}

// GetDefinition fetches a single workflow definition by ID.
func (s *WorkflowService) GetDefinition(ctx context.Context, id string) (*model.WorkflowDefinition, error) {
	return s.store.GetDefinition(ctx, id)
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
	if err := workflow.ValidateDefinition(def); err != nil {
		return nil, err
	}
	if _, err := s.store.GetDefinition(ctx, def.Id); err == nil {
		return nil, fmt.Errorf("workflow definition %q already exists", def.Id)
	}
	if err := s.store.SaveDefinition(ctx, def); err != nil {
		return nil, err
	}
	return s.store.GetDefinition(ctx, def.Id)
}

// UpdateDefinition validates and updates an existing workflow definition.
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
	if err := workflow.ValidateDefinition(def); err != nil {
		return nil, err
	}
	if err := s.store.SaveDefinition(ctx, def); err != nil {
		return nil, err
	}
	return s.store.GetDefinition(ctx, def.Id)
}

// DeleteDefinition removes a workflow definition by ID.
func (s *WorkflowService) DeleteDefinition(ctx context.Context, id string) error {
	return s.store.DeleteDefinition(ctx, id)
}

// ValidateDefinition checks structural integrity and whether all referenced tasks are registered.
func (s *WorkflowService) ValidateDefinition(def *model.WorkflowDefinition) error {
	return workflow.ValidateDefinitionTasks(def, s.registry)
}

// endregion

// region Execution & Instance operations ------------------------------------------------------------------------------

// RunWorkflow executes a workflow definition synchronously and returns the final instance.
func (s *WorkflowService) RunWorkflow(ctx context.Context, definitionID string, input json.RawMessage) (*model.WorkflowInstance, error) {
	inst, err := s.engine.RunByID(ctx, definitionID, input)
	if err != nil {
		// If the workflow ran and failed during execution, still return the tracked instance alongside the error.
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

// DeleteInstance removes a workflow instance record from storage.
func (s *WorkflowService) DeleteInstance(ctx context.Context, id string) error {
	return s.store.DeleteInstance(ctx, id)
}

// endregion

// region Task Catalog -------------------------------------------------------------------------------------------------

// TaskCatalog describes registered tasks and enum codes for frontend workflow builders.
type TaskCatalog struct {
	Tasks        []string       `json:"tasks"`
	StepTypes    map[string]int `json:"stepTypes"`
	TriggerTypes map[string]int `json:"triggerTypes"`
	StatusCodes  map[string]int `json:"statusCodes"`
}

// GetCatalog returns registered tasks and enum code mappings.
func (s *WorkflowService) GetCatalog() TaskCatalog {
	return TaskCatalog{
		Tasks: s.registry.List(),
		StepTypes: map[string]int{
			"TASK":      model.StepTypeCodes.TASK,
			"FORK":      model.StepTypeCodes.FORK,
			"JOIN":      model.StepTypeCodes.JOIN,
			"CONDITION": model.StepTypeCodes.CONDITION,
			"INITIAL":   model.StepTypeCodes.INITIAL,
			"FINAL":     model.StepTypeCodes.FINAL,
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
	return errors.Is(err, workflow.ErrDefinitionNotFound) || errors.Is(err, workflow.ErrInstanceNotFound)
}

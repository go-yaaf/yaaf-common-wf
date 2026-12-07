package workflow

import (
	"context"
	"fmt"
	"sync"
	"time"

	. "github.com/go-yaaf/yaaf-common-wf/model"
	. "github.com/go-yaaf/yaaf-common/database"
	. "github.com/go-yaaf/yaaf-common/entity"
	"github.com/go-yaaf/yaaf-common/utils/collections"
)

type StoreService struct {
	db     IDatabase  // Configuration database middleware facade
	agingEnabled bool
	agingRate    float64

	// Workflow definition cache
	defCache    sync.Map // map[string]*workflowDefCacheEntry
	defCacheTTL time.Duration
}

func NewStoreService(dbs IDatabase) *StoreService {
	return &StoreService{
		db:           dbs,
		agingEnabled: true,
		agingRate:    0.5,
		defCacheTTL:  time.Hour, // Default: 1 hour
	}
}


func (s *StoreService) SetAgingEnabled(enabled bool) {
	s.agingEnabled = enabled
}


func (s *StoreService) SetAgingRate(rate float64) {
	s.agingRate = rate
}

// SetDefinitionCacheTTL sets the TTL for workflow definition cache
// Set to 0 to disable caching
func (s *StoreService) SetDefinitionCacheTTL(ttl time.Duration) {
	s.defCacheTTL = ttl
	if ttl == 0 {
		// If caching is disabled, clear the cache
		s.ClearDefinitionCache()
	}
}

// ClearDefinitionCache clears all cached workflow definitions
func (s *StoreService) ClearDefinitionCache() {
	s.defCache.Range(func(key, value interface{}) bool {
		s.defCache.Delete(key)
		return true
	})
}


func (s *StoreService) SaveWorkflowDefinition(ctx context.Context, def *WorkflowDefinition) error {
	_, err := s.db.Upsert(def)
	return err
}

func (s *StoreService) GetWorkflowDefinition(ctx context.Context, id string) (*WorkflowDefinition, error) {
	en, err := s.db.Get(NewWorkflowDefinition, id)
	return en.(*WorkflowDefinition), err
}

func (s *StoreService) CreateInstance(ctx context.Context, workflowId string, input Json) (*WorkflowInstance, error) {
	inst := NewWorkflowInstance()
	inst.(*WorkflowInstance).Id = workflowId
	inst.(*WorkflowInstance).Input = input
	inserted, err := s.db.Insert(inst)
	return inserted.(*WorkflowInstance), err
}


func (s *StoreService) UpdateInstanceStatus(ctx context.Context, instanceId string, status WorkflowStatusCode, output Json, errMsg string) error {
	ext, err := s.db.Get(NewWorkflowInstance, instanceId)
	if err != nil {
		return err
	}

	ext.(*WorkflowInstance).Status = status
	ext.(*WorkflowInstance).Output = output
	ext.(*WorkflowInstance).Error = errMsg
	ext.(*WorkflowInstance).UpdatedOn = Now()

	_, err = s.db.Update(ext)
	return err
}

func (s *StoreService) GetInstance(ctx context.Context, instanceId string) (*WorkflowInstance, error) {
	ent, err := s.db.Get(NewWorkflowInstance, instanceId)
	return ent.(*WorkflowInstance), err
}

func (s *StoreService) CreateStep(ctx context.Context, step *WorkflowStepInstance) error {
	_, err := s.db.Insert(step)
	return err
}


func (s *StoreService) UpdateStep(ctx context.Context, stepId string, status StepStatusCode, output Json, errMsg string) error {
	ext, err := s.db.Get(NewWorkflowInstance, stepId)
	if err != nil {
		return err
	}
	ext.(*WorkflowInstance).Status = status
	ext.(*WorkflowInstance).Output = output
	ext.(*WorkflowInstance).Error = errMsg
	ext.(*WorkflowInstance).UpdatedOn = Now()
	_, err = s.db.Update(ext)
	return err
}

func (s *StoreService) GetStepsByInstance(ctx context.Context, instanceId string) ([]*WorkflowStepInstance, error) {
	result := make([]*WorkflowStepInstance, 0)
	list, _, err := s.db.Query(NewWorkflowStepInstance).Filter(F("instanceId").Eq(instanceId)).Sort("createdOn").Find()
	if err != nil {
		return result, err
	}

	for _, v := range list {
		result = append(result, v.(*WorkflowStepInstance))
	}

	return result, nil
}

func (s *StoreService) EnqueueStep(ctx context.Context, instanceId string, stepId string, priority PriorityCode, delay time.Duration) error {
	item := NewWorkflowQueueItem()

	item.(*WorkflowQueueItem).InstanceId = instanceId
	item.(*WorkflowQueueItem).StepId = stepId
	item.(*WorkflowQueueItem).Priority = priority
	item.(*WorkflowQueueItem).ScheduledOn = Now().Add(delay)
	_, err := s.db.Insert(item)
	return err
}


func (s *StoreService) DequeueStep(ctx context.Context, workerId string) (*WorkflowQueueItem, error) {

}

func (s *StoreService) RemoveFromQueue(ctx context.Context, queueId string) error {
	return s.db.Delete(NewWorkflowQueueItem, queueId)
}

func (s *StoreService) ReleaseQueueItem(ctx context.Context, queueId string) error {
	fieldSet := make(map[string]any)
	fieldSet["attemptedOn"] = 0
	fieldSet["attemptedBy"] = ""
	return s.db.SetFields(NewWorkflowQueueItem, queueId, fieldSet)
}

func (s *StoreService) RescheduleAndReleaseQueueItem(ctx context.Context, queueId string, delay time.Duration) error {
	item, err := s.db.Get(NewWorkflowQueueItem, queueId)
	if err != nil {
		return err
	}

	schedule := Now().Add(delay)
	item.(*WorkflowQueueItem).ScheduledOn = max(schedule, item.(*WorkflowQueueItem).ScheduledOn)
	item.(*WorkflowQueueItem).AttemptedBy = ""
	item.(*WorkflowQueueItem).AttemptedOn = 0

	_, err = s.db.Update(item)
	return err
}

func (s *StoreService) UpdateStepCompensationRetry(ctx context.Context, stepId string, retryCount int, status StepStatusCode) error {
	step, err := s.db.Get(NewWorkflowStepInstance, stepId)
	if err != nil {
		return err
	}

	step.(*WorkflowStepInstance).RetryCount = retryCount
	step.(*WorkflowStepInstance).Status = status
	step.(*WorkflowStepInstance).UpdatedOn = Now()
	_, err = s.db.Update(step)
	return err
}

func (s *StoreService) LogEvent(ctx context.Context, instanceId string, stepId string, eventType string, payload Json) error {
	evt := NewWorkflowEvent()
	evt.(*WorkflowEvent).InstanceId = instanceId
	evt.(*WorkflowEvent).EventType = eventType
	evt.(*WorkflowEvent).StepId = stepId
	evt.(*WorkflowEvent).Payload = payload
	_, err := s.db.Insert(evt)
	return err
}

func (s *StoreService) CreateJoinState(ctx context.Context, instanceId string, joinStepName string, waitingFor []string, joinAny bool) error {
	js := NewWorkflowJoinState()
	js.(*WorkflowJoinState).Id = fmt.Sprintf("%s-%s", instanceId, joinStepName)
	js.(*WorkflowJoinState).InstanceId = instanceId
	js.(*WorkflowJoinState).JoinStepName = joinStepName
	js.(*WorkflowJoinState).WaitingFor = waitingFor
	js.(*WorkflowJoinState).JoinAny = joinAny
	_, _ = s.db.Insert(js)
	return nil
}

func (s *StoreService) UpdateJoinState(ctx context.Context, instanceId string, joinStepName, completedStep string, success bool) (bool, error) {
	jsId := fmt.Sprintf("%s-%s", instanceId, joinStepName)
	js, err := s.db.Get(NewWorkflowJoinState, jsId)
	if err != nil {
		return false, err
	}

	// Check if step is already in completed or failed lists to avoid duplicates
	if success {
		// add to Completed if not exists, Remove from failed if it was there
		js.(*WorkflowJoinState).Completed = collections.AddIfNotExists[string](js.(*WorkflowJoinState).Completed, completedStep)
		js.(*WorkflowJoinState).Failed = collections.Remove[string](js.(*WorkflowJoinState).Failed, completedStep)
	} else {
		// add to Failed if not exists, Remove from completed if it was there
		js.(*WorkflowJoinState).Failed = collections.AddIfNotExists[string](js.(*WorkflowJoinState).Failed, completedStep)
		js.(*WorkflowJoinState).Completed = collections.Remove[string](js.(*WorkflowJoinState).Completed, completedStep)
	}

	js.(*WorkflowJoinState).SetJoinIsReady()
	js.(*WorkflowJoinState).UpdatedOn = Now()
	updated, er := s.db.Update(js)
	return updated.(*WorkflowJoinState).Ready, er
}

func (s *StoreService) GetJoinState(ctx context.Context, instanceId string, joinStepName string) (*WorkflowJoinState, error) {
	jsId := fmt.Sprintf("%s-%s", instanceId, joinStepName)
	if js, err := s.db.Get(NewWorkflowJoinState, jsId); err != nil {
		return nil, err
	} else {
		return js.(*WorkflowJoinState), nil
	}
}

func (s *StoreService) AddToJoinWaitFor(ctx context.Context, instanceId string, joinStepName, stepToAdd string) error {
	jsId := fmt.Sprintf("%s-%s", instanceId, joinStepName)

	// JoinState doesn't exist yet, create it with the step to add
	js, err := s.db.Get(NewWorkflowJoinState, jsId)
	if err != nil {
		return s.CreateJoinState(ctx, instanceId, joinStepName, []string{stepToAdd}, false)
	}

	// Check if step is already in waitingFor list
	for _, w := range js.(*WorkflowJoinState).WaitingFor {
		if w == stepToAdd {
			return nil // Already in the list, nothing to do
		}
	}

	// Add step to waitingFor list
	js.(*WorkflowJoinState).WaitingFor = append(js.(*WorkflowJoinState).WaitingFor, stepToAdd)

	// Recalculate isReady based on updated waitingFor
	js.(*WorkflowJoinState).SetJoinIsReady()
	js.(*WorkflowJoinState).UpdatedOn = Now()
	_, er := s.db.Update(js)
	return er
}

func (s *StoreService) ReplaceInJoinWaitFor(ctx context.Context, instanceId string, joinStepName, virtualStep, realStep string) error {
	jsId := fmt.Sprintf("%s-%s", instanceId, joinStepName)

	// JoinState doesn't exist yet, create it with the step to add
	js, err := s.db.Get(NewWorkflowJoinState, jsId)
	if err != nil {
		// JoinState doesn't exist yet, create it with the real step
		return s.CreateJoinState(ctx, instanceId, joinStepName, []string{realStep}, false)
	}

	// Replace virtual step with real step in waitingFor list
	found := false
	for i, w := range js.(*WorkflowJoinState).WaitingFor {
		if w == virtualStep {
			js.(*WorkflowJoinState).WaitingFor[i] = realStep
			found = true
			break
		}
	}
	if !found {
		// Virtual step not found, just add the real step
		js.(*WorkflowJoinState).WaitingFor = append(js.(*WorkflowJoinState).WaitingFor, realStep)
	}


	// Check if real step already exists and what its status is
	// If it's already completed or failed, add it to the appropriate list
	stepId := fmt.Sprintf("%s-%s", instanceId, realStep)

	// JoinState doesn't exist yet, create it with the step to add
	if step, er := s.db.Get(NewWorkflowStepInstance, stepId); er == nil {
		// Step exists, check if it's already in completed or failed lists
		isInCompleted := collections.Include[string](js.(*WorkflowJoinState).Completed, realStep)
		isInFailed := collections.Include[string](js.(*WorkflowJoinState).Failed, realStep)

		// If step is completed or failed/rolled_back, add it to appropriate list
		if !isInCompleted && !isInFailed {
			if step.(*WorkflowStepInstance).Status == StepStatusCodes.COMPLETED {
				js.(*WorkflowJoinState).Completed = append(js.(*WorkflowJoinState).Completed, realStep)
			} else if step.(*WorkflowStepInstance).Status == StepStatusCodes.FAILED || step.(*WorkflowStepInstance).Status == StepStatusCodes.ROLLED_BACK {
				// RolledBack also means the step failed, so add to failed list
				js.(*WorkflowJoinState).Failed = append(js.(*WorkflowJoinState).Failed, realStep)
			}
		}
	}

	// Recalculate isReady based on updated waitingFor
	js.(*WorkflowJoinState).SetJoinIsReady()
	js.(*WorkflowJoinState).UpdatedOn = Now()
	_, er := s.db.Update(js)
	return er
}

func (s *StoreService) GetSummaryStats(ctx context.Context) (*WorkflowSummaryStats, error) {

	ent := NewWorkflowSummaryStats()
	stats := ent.(*WorkflowSummaryStats)

	counts, total, err := s.db.Query(NewWorkflowInstance).GroupCount("status")
	if err != nil {
		return nil, err
	}
	stats.TotalWorkflows = uint(total)
	stats.CompletedWorkflows = uint(counts[WorkflowStatusCodes.COMPLETED])
	stats.FailedWorkflows = uint(counts[WorkflowStatusCodes.FAILED])
	stats.RunningWorkflows = uint(counts[WorkflowStatusCodes.RUNNING])
	stats.PendingWorkflows = uint(counts[WorkflowStatusCodes.PENDING])

	if totalActive, er :=s.db.Query(NewWorkflowActiveInstance).Count(); er == nil {
		stats.ActiveWorkflows = uint(totalActive)
	}
	return stats, nil
}

func (s *StoreService) GetActiveInstances(ctx context.Context) ([]WorkflowActiveInstance, error) {

	const query = `
		SELECT 
			wi.id,
			wi.workflow_id,
			w.name as workflow_name,
			wi.status,
			wi.created_at as started_at,
			wi.updated_at,
			(SELECT step_name FROM workflows.workflow_steps WHERE instance_id = wi.id AND status = 'running' LIMIT 1) as current_step,
			(SELECT COUNT(*) FROM workflows.workflow_steps WHERE instance_id = wi.id) as total_steps,
			(SELECT COUNT(*) FROM workflows.workflow_steps WHERE instance_id = wi.id AND status = 'completed') as completed_steps,
			(SELECT COUNT(*) FROM workflows.workflow_steps WHERE instance_id = wi.id AND status = 'rolled_back') as rolled_back_steps
		FROM workflows.workflow_instances wi
		JOIN workflows.workflow_definitions w ON wi.workflow_id = w.id
		WHERE wi.status IN ('running', 'pending', 'dlq')
		ORDER BY wi.created_at DESC`

	result := []WorkflowActiveInstance{}
	return result, nil
}

func (s *StoreService) GetWorkflowDefinitions(ctx context.Context) ([]WorkflowDefinition, error) {

	result := make([]WorkflowDefinition, 0)

	list, _, err := s.db.Query(NewWorkflowDefinition).Sort("name").Find()
	for _, wf := range list {
		result = append(result, *wf.(*WorkflowDefinition))
	}
	return result, err
}

func (s *StoreService) GetWorkflowInstances(ctx context.Context, workflowId string) ([]WorkflowInstance, error) {
	result := make([]WorkflowInstance, 0)
	list, _, err := s.db.Query(NewWorkflowInstance).Filter(F("workflowId").Eq(workflowId)).Limit(1000).Sort("createdOn-").Find()
	for _, wf := range list {
		result = append(result, *wf.(*WorkflowInstance))
	}
	return result, err
}

func (s *StoreService) GetAllWorkflowInstances(ctx context.Context) ([]WorkflowInstance, error) {
	result := make([]WorkflowInstance, 0)
	list, _, err := s.db.Query(NewWorkflowInstance).Limit(1000).Sort("createdOn-").Find()
	for _, wf := range list {
		result = append(result, *wf.(*WorkflowInstance))
	}
	return result, err
}

func (s *StoreService) GetWorkflowInstancesPaginated(ctx context.Context, workflowId string, offset int, limit int) ([]WorkflowInstance, int64, error) {
	page := offset / limit

	result := make([]WorkflowInstance, 0)
	list, total, err := s.db.Query(NewWorkflowInstance).
		Filter(F("workflowId").Eq(workflowId)).
		Page(page).
		Limit(limit).Sort("createdOn-").Find()
	for _, wf := range list {
		result = append(result, *wf.(*WorkflowInstance))
	}
	return result, total, err
}

func (s *StoreService) GetAllWorkflowInstancesPaginated(ctx context.Context, offset int, limit int) ([]WorkflowInstance, int64, error) {
	page := offset / limit

	result := make([]WorkflowInstance, 0)
	list, total, err := s.db.Query(NewWorkflowInstance).
		Page(page).
		Limit(limit).Sort("createdOn-").Find()
	for _, wf := range list {
		result = append(result, *wf.(*WorkflowInstance))
	}
	return result, total, err
}

func (s *StoreService) GetWorkflowSteps(ctx context.Context, instanceId string) ([]WorkflowStepInstance, error) {
	result := make([]WorkflowStepInstance, 0)

	list, _, err := s.db.Query(NewWorkflowStepInstance).
		Filter(F("instanceId").Eq(instanceId)).
		Sort("createdOn").Find()
	for _, step := range list {
		result = append(result, *step.(*WorkflowStepInstance))
	}
	return result, err
}

func (s *StoreService) GetWorkflowEvents(ctx context.Context, instanceId string) ([]WorkflowEvent, error) {
	result := make([]WorkflowEvent, 0)
	list, _, err := s.db.Query(NewWorkflowEvent).
		Filter(F("instanceId").Eq(instanceId)).
		Limit(1000).Sort("createdOn").Find()
	for _, wf := range list {
		result = append(result, *wf.(*WorkflowEvent))
	}
	return result, err
}

func (s *StoreService) GetWorkflowStats(ctx context.Context) ([]WorkflowStats, error) {
	result := make([]WorkflowStats, 0)
	return result, fmt.Errorf("not implemented")
}

func (s *StoreService) GetActiveStepsForUpdate(ctx context.Context, instanceId string) ([]WorkflowStepInstance, error) {
	result := make([]WorkflowStepInstance, 0)

	statusList := []any{StepStatusCodes.PENDING, StepStatusCodes.RUNNING, StepStatusCodes.WAITING}

	list, _, err := s.db.Query(NewWorkflowStepInstance).
		MatchAll(
			F("instanceId").Eq(instanceId),
			F("status").In(statusList)).
		Sort("createdOn").Find()
	for _, step := range list {
		result = append(result, *step.(*WorkflowStepInstance))
	}
	return result, err
}

func (s *StoreService) CreateCancelRequest(ctx context.Context, req *WorkflowCancelRequest) error {
	wcr := NewWorkflowCancelRequest();
	wcr.(*WorkflowCancelRequest).InstanceId = req.InstanceId
	wcr.(*WorkflowCancelRequest).RequestedBy = req.RequestedBy
	wcr.(*WorkflowCancelRequest).CancelType = req.CancelType
	wcr.(*WorkflowCancelRequest).Reason = req.Reason
	wcr.(*WorkflowCancelRequest).Id = req.InstanceId

	_, err := s.db.Insert(wcr)
	return err
}

func (s *StoreService) GetCancelRequest(ctx context.Context, instanceId string) (*WorkflowCancelRequest, error) {
	ent, err := s.db.Get(NewWorkflowCancelRequest, instanceId)
	return ent.(*WorkflowCancelRequest), err
}

func (s *StoreService) DeleteCancelRequest(ctx context.Context, instanceId string) error {
	return s.db.Delete(NewWorkflowCancelRequest, instanceId)
}

// region Human decision methods ---------------------------------------------------------------------------------------

func (s *StoreService) CreateHumanDecision(ctx context.Context, decision *WorkflowDecisionRecord) error {
	wcr := NewWorkflowDecisionRecord();
	wcr.(*WorkflowDecisionRecord).InstanceId = decision.InstanceId
	wcr.(*WorkflowDecisionRecord).StepId = decision.StepId
	wcr.(*WorkflowDecisionRecord).DecidedOn = decision.DecidedOn
	wcr.(*WorkflowDecisionRecord).DecidedBy = decision.DecidedBy
	wcr.(*WorkflowDecisionRecord).Decision = decision.Decision
	wcr.(*WorkflowDecisionRecord).Comment = decision.Comment

	_, err := s.db.Insert(wcr)
	return err
}

func (s *StoreService) GetHumanDecision(ctx context.Context, stepId string) (*WorkflowDecisionRecord, error) {
	ent, err := s.db.Query(NewWorkflowDecisionRecord).Filter(F("stepId").Eq(stepId)).FindSingle()
	return ent.(*WorkflowDecisionRecord), err
}

func (s *StoreService) UpdateStepStatus(ctx context.Context, stepId string, status StepStatusCode) error {
	return s.db.SetField(NewWorkflowStepInstance, stepId, "status", status)
}

func (s *StoreService) GetStepByID(ctx context.Context, stepId string) (*WorkflowStepInstance, error) {
	ent, err := s.db.Get(NewWorkflowStepInstance, stepId)
	return ent.(*WorkflowStepInstance), err
}

func (s *StoreService) GetHumanDecisionStepByInstanceID(ctx context.Context, instanceId string) (*WorkflowStepInstance, error) {
	ent, err := s.db.Query(NewWorkflowStepInstance).
		MatchAll(
			F("instanceId").Eq(instanceId),
			F("stepType").Eq(StepTypeCodes.HUMAN)).
		Sort("createdOn").FindSingle()
	return ent.(*WorkflowStepInstance), err
}

// endregion

// region DLQ methods --------------------------------------------------------------------------------------------------

	// DLQ methods
	CreateDeadLetterRecord(ctx context.Context, rec *WorkflowDeadLetterRecord) error
	RequeueDeadLetter(ctx context.Context, dlqId string, newInput Json) error
	ListDeadLetters(ctx context.Context, offset int, limit int) ([]WorkflowDeadLetterRecord, int64, error)
	GetDeadLetterByID(ctx context.Context, id string) (*WorkflowDeadLetterRecord, error)
	PauseActiveStepsAndClearQueue(ctx context.Context, instanceIג string) error

// endregion

// Cleanup methods -----------------------------------------------------------------------------------------------------


func (s *StoreService) CleanupOldWorkflows(ctx context.Context, daysToKeep int) (int64, error) {

}

// endregion

}

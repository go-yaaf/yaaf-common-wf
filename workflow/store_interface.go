package workflow

import (
	"context"
	"time"

	. "github.com/go-yaaf/yaaf-common-wf/model"
	. "github.com/go-yaaf/yaaf-common/entity"
)

type Store interface {
	SetAgingEnabled(enabled bool)
	SetAgingRate(rate float64)
	SaveWorkflowDefinition(ctx context.Context, def *WorkflowDefinition) error
	GetWorkflowDefinition(ctx context.Context, id string) (*WorkflowDefinition, error)
	CreateInstance(ctx context.Context, workflowId string, input Json) (*WorkflowInstance, error)
	UpdateInstanceStatus(ctx context.Context, instanceId string, status WorkflowStatusCode, output Json, errMsg string) error
	GetInstance(ctx context.Context, instanceId string) (*WorkflowInstance, error)
	CreateStep(ctx context.Context, step *WorkflowStepInstance) error
	UpdateStep(ctx context.Context, stepId string, status StepStatusCode, output Json, errMsg string) error
	GetStepsByInstance(ctx context.Context, instanceId string) ([]WorkflowStepInstance, error)
	EnqueueStep(ctx context.Context, instanceId string, stepId *string, priority PriorityCode, delay time.Duration) error
	UpdateStepCompensationRetry(ctx context.Context, stepId string, retryCount int, status StepStatusCode) error
	DequeueStep(ctx context.Context, workerId string) (*WorkflowQueueItem, error)
	RemoveFromQueue(ctx context.Context, queueId string) error
	ReleaseQueueItem(ctx context.Context, queueId string) error
	RescheduleAndReleaseQueueItem(ctx context.Context, queueId string, delay time.Duration) error
	LogEvent(ctx context.Context, instanceId string, stepId string, eventType string, payload any) error
	CreateJoinState(ctx context.Context, instanceId string, joinStepName string, waitingFor []string, joinAny bool) error
	UpdateJoinState(ctx context.Context, instanceId string, joinStepName, completedStep string, success bool) (bool, error)
	GetJoinState(ctx context.Context, instanceId string, joinStepName string) (*WorkflowJoinState, error)
	AddToJoinWaitFor(ctx context.Context, instanceId string, joinStepName, stepToAdd string) error
	ReplaceInJoinWaitFor(ctx context.Context, instanceId string, joinStepName, virtualStep, realStep string) error
	GetSummaryStats(ctx context.Context) (*WorkflowSummaryStats, error)
	GetActiveInstances(ctx context.Context) ([]WorkflowActiveInstance, error)
	GetWorkflowDefinitions(ctx context.Context) ([]WorkflowDefinition, error)
	GetWorkflowInstances(ctx context.Context, workflowId string) ([]WorkflowInstance, error)
	GetAllWorkflowInstances(ctx context.Context) ([]WorkflowInstance, error)
	GetWorkflowInstancesPaginated(ctx context.Context, workflowId string, offset int, limit int) ([]WorkflowInstance, int64, error)
	GetAllWorkflowInstancesPaginated(ctx context.Context, offset int, limit int) ([]WorkflowInstance, int64, error)
	GetWorkflowSteps(ctx context.Context, instanceId string) ([]WorkflowStepInstance, error)
	GetWorkflowEvents(ctx context.Context, instanceId string) ([]WorkflowEvent, error)
	GetWorkflowStats(ctx context.Context) ([]WorkflowStats, error)
	GetActiveStepsForUpdate(ctx context.Context, instanceId string) ([]WorkflowStepInstance, error)
	CreateCancelRequest(ctx context.Context, req *WorkflowCancelRequest) error
	GetCancelRequest(ctx context.Context, instanceId string) (*WorkflowCancelRequest, error)
	DeleteCancelRequest(ctx context.Context, instanceId string) error

	// Human decision methods
	CreateHumanDecision(ctx context.Context, decision *WorkflowDecisionRecord) error
	GetHumanDecision(ctx context.Context, stepId string) (*WorkflowDecisionRecord, error)
	UpdateStepStatus(ctx context.Context, stepId string, status StepStatusCode) error
	GetStepByID(ctx context.Context, stepId string) (*WorkflowStepInstance, error)
	GetHumanDecisionStepByInstanceID(ctx context.Context, instanceId string) (*WorkflowStepInstance, error)

	// DLQ methods
	CreateDeadLetterRecord(ctx context.Context, rec *WorkflowDeadLetterRecord) error
	RequeueDeadLetter(ctx context.Context, dlqId string, newInput Json) error
	ListDeadLetters(ctx context.Context, offset int, limit int) ([]WorkflowDeadLetterRecord, int64, error)
	GetDeadLetterByID(ctx context.Context, id string) (*WorkflowDeadLetterRecord, error)
	PauseActiveStepsAndClearQueue(ctx context.Context, instanceIג string) error

	// Cleanup methods
	CleanupOldWorkflows(ctx context.Context, daysToKeep int) (int64, error)
}

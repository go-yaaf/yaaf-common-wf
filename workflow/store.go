package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/lib/pq"
)

var _ Store = (*StoreImpl)(nil)

// workflowDefCacheEntry represents a cached workflow definition with expiration time
type workflowDefCacheEntry struct {
	def       *WorkflowDefinition
	expiresAt time.Time
}

type StoreImpl struct {
	db           Tx
	agingEnabled bool
	agingRate    float64

	// Workflow definition cache
	defCache    sync.Map // map[string]*workflowDefCacheEntry
	defCacheTTL time.Duration
}

func NewStore(pool *pgxpool.Pool) *StoreImpl {
	return &StoreImpl{
		db:           pool,
		agingEnabled: true,
		agingRate:    0.5,
		defCacheTTL:  time.Hour, // Default: 1 hour
	}
}

func (store *StoreImpl) DequeueStep(ctx context.Context, workerID string) (*QueueItem, error) {
	executor := store.getExecutor(ctx)

	now := time.Now()

	var query string
	var args []any
	if store.agingEnabled && store.agingRate > 0 {
		// Priority aging: increase effective priority as items wait
		query = `
WITH next_item AS (
	SELECT id
	FROM workflows.workflow_queue
	WHERE scheduled_at <= $1 AND attempted_at IS NULL
	ORDER BY
		LEAST(100,
			priority + FLOOR(EXTRACT(EPOCH FROM ($1 - scheduled_at)) * $2)
		) DESC,
		scheduled_at ASC
	LIMIT 1
	FOR UPDATE SKIP LOCKED
)
UPDATE workflows.workflow_queue
SET attempted_at = $1, attempted_by = $3
FROM next_item
WHERE workflows.workflow_queue.id = next_item.id
RETURNING workflows.workflow_queue.id, instance_id, step_id, scheduled_at, attempted_at, attempted_by, priority`
		args = []any{now, store.agingRate, workerID}
	} else {
		query = `
WITH next_item AS (
	SELECT id
	FROM workflows.workflow_queue
	WHERE scheduled_at <= $1 AND attempted_at IS NULL
	ORDER BY priority DESC, scheduled_at ASC
	LIMIT 1
	FOR UPDATE SKIP LOCKED
)
UPDATE workflows.workflow_queue
SET attempted_at = $1, attempted_by = $2
FROM next_item
WHERE workflows.workflow_queue.id = next_item.id
RETURNING workflows.workflow_queue.id, instance_id, step_id, scheduled_at, attempted_at, attempted_by, priority`
		args = []any{now, workerID}
	}

	item := &QueueItem{}
	err := executor.QueryRow(ctx, query, args...).Scan(
		&item.ID, &item.InstanceID, &item.StepID,
		&item.ScheduledAt, &item.AttemptedAt, &item.AttemptedBy, &item.Priority,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}

	return item, err
}

func (store *StoreImpl) ReleaseQueueItem(ctx context.Context, queueID int64) error {
	executor := store.getExecutor(ctx)

	const query = `UPDATE workflows.workflow_queue SET attempted_at = NULL, attempted_by = NULL WHERE id = $1`
	_, err := executor.Exec(ctx, query, queueID)

	return err
}

func (store *StoreImpl) CreateJoinState(
	ctx context.Context,
	instanceID int64,
	joinStepName string,
	waitingFor []string,
	strategy JoinStrategy,
) error {
	executor := store.getExecutor(ctx)

	const query = `
INSERT INTO workflows.workflow_join_state
    (instance_id, join_step_name, waiting_for, join_strategy, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $5)
ON CONFLICT (instance_id, join_step_name) DO NOTHING`

	waitingForJSON, err := json.Marshal(waitingFor)
	if err != nil {
		return err
	}

	if strategy == "" {
		strategy = "all"
	}

	_, err = executor.Exec(ctx, query, instanceID, joinStepName, waitingForJSON, strategy, time.Now())

	return err
}

func (store *StoreImpl) GetActiveInstances(ctx context.Context) ([]ActiveWorkflowInstance, error) {
	executor := store.getExecutor(ctx)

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

	rows, err := executor.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	instances := make([]ActiveWorkflowInstance, 0)
	for rows.Next() {
		var instance ActiveWorkflowInstance
		var currentStep *string
		err := rows.Scan(
			&instance.ID,
			&instance.WorkflowID,
			&instance.WorkflowName,
			&instance.Status,
			&instance.StartedAt,
			&instance.UpdatedAt,
			&currentStep,
			&instance.TotalSteps,
			&instance.CompletedSteps,
			&instance.RolledBackSteps,
		)
		if err != nil {
			return nil, err
		}
		if currentStep != nil {
			instance.CurrentStep = *currentStep
		}
		instances = append(instances, instance)
	}

	return instances, rows.Err()
}

func (store *StoreImpl) CreateHumanDecision(ctx context.Context, decision *HumanDecisionRecord) error {
	if decision == nil {
		return errors.New("human decision is nil")
	}

	executor := store.getExecutor(ctx)

	const query = `
INSERT INTO workflows.workflow_human_decisions (instance_id, step_id, decided_by, decision, comment, decided_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, created_at`

	return executor.QueryRow(ctx, query,
		decision.InstanceID, decision.StepID, decision.DecidedBy,
		decision.Decision, decision.Comment, decision.DecidedAt, time.Now(),
	).Scan(&decision.ID, &decision.CreatedAt)
}

func (store *StoreImpl) GetHumanDecision(ctx context.Context, stepID int64) (*HumanDecisionRecord, error) {
	executor := store.getExecutor(ctx)

	const query = `
SELECT id, instance_id, step_id, decided_by, decision, comment, decided_at, created_at
FROM workflows.workflow_human_decisions
WHERE step_id = $1`

	var decision HumanDecisionRecord
	err := executor.QueryRow(ctx, query, stepID).Scan(
		&decision.ID, &decision.InstanceID, &decision.StepID,
		&decision.DecidedBy, &decision.Decision, &decision.Comment,
		&decision.DecidedAt, &decision.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEntityNotFound
		}

		return nil, err
	}

	return &decision, nil
}

func (store *StoreImpl) CleanupOldWorkflows(ctx context.Context, daysToKeep int) (int64, error) {
	executor := store.getExecutor(ctx)

	const query = `SELECT workflows.cleanup_old_workflows($1)`

	var deletedCount int64
	err := executor.QueryRow(ctx, query, daysToKeep).Scan(&deletedCount)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup old workflows: %w", err)
	}

	return deletedCount, nil
}

func (store *StoreImpl) CreateDeadLetterRecord(
	ctx context.Context,
	rec *DeadLetterRecord,
) error {
	if rec == nil {
		return errors.New("dead letter record is nil")
	}

	executor := store.getExecutor(ctx)

	const query = `
INSERT INTO workflows.workflow_dlq (
	instance_id, workflow_id, step_id, step_name, step_type, input, error, reason
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

	_, err := executor.Exec(ctx, query,
		rec.InstanceID,
		rec.WorkflowID,
		rec.StepID,
		rec.StepName,
		rec.StepType,
		rec.Input,
		rec.Error,
		rec.Reason,
	)
	return err
}

func (store *StoreImpl) RequeueDeadLetter(
	ctx context.Context,
	dlqID int64,
	newInput *json.RawMessage,
) error {
	executor := store.getExecutor(ctx)

	const query = `
WITH dlq AS (
    SELECT id, instance_id, step_id, input
    FROM workflows.workflow_dlq
    WHERE id = $1
    FOR UPDATE
), upd_step AS (
    UPDATE workflows.workflow_steps ws
    SET status = 'pending',
        input = COALESCE($2, (SELECT input FROM dlq), ws.input),
        error = NULL,
        retry_count = 0,
        compensation_retry_count = 0,
        started_at = NULL,
        completed_at = NULL
    FROM dlq
    WHERE ws.id = dlq.step_id
    RETURNING ws.id AS step_id, ws.instance_id AS instance_id
), enq AS (
    INSERT INTO workflows.workflow_queue (instance_id, step_id)
    SELECT instance_id, step_id FROM upd_step
    RETURNING 1
), upd_inst AS (
    UPDATE workflows.workflow_instances wi
    SET status = 'running', error = NULL
    FROM upd_step
    WHERE wi.id = upd_step.instance_id AND wi.status IN ('failed','dlq')
    RETURNING wi.id
), upd_join AS (
    UPDATE workflows.workflow_steps ws
    SET status = 'pending'
    FROM upd_step
    WHERE ws.instance_id = upd_step.instance_id AND ws.step_type = 'join' AND ws.status = 'paused'
    RETURNING ws.id
)
DELETE FROM workflows.workflow_dlq d USING dlq WHERE d.id = dlq.id;`

	var input any
	if newInput != nil {
		input = *newInput
	} else {
		input = nil
	}

	_, err := executor.Exec(ctx, query, dlqID, input)

	return err
}

func (store *StoreImpl) ListDeadLetters(ctx context.Context, offset int, limit int) ([]DeadLetterRecord, int64, error) {
	executor := store.getExecutor(ctx)

	const countQuery = `SELECT COUNT(*) FROM workflows.workflow_dlq`
	var total int64
	if err := executor.QueryRow(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, err
	}

	const selectQuery = `
SELECT id, instance_id, workflow_id, step_id, step_name, step_type, input, error, reason, created_at
FROM workflows.workflow_dlq
ORDER BY created_at DESC
OFFSET $1 LIMIT $2`

	rows, err := executor.Query(ctx, selectQuery, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	records := make([]DeadLetterRecord, 0)
	for rows.Next() {
		rec := DeadLetterRecord{}
		if err := rows.Scan(
			&rec.ID,
			&rec.InstanceID,
			&rec.WorkflowID,
			&rec.StepID,
			&rec.StepName,
			&rec.StepType,
			&rec.Input,
			&rec.Error,
			&rec.Reason,
			&rec.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return records, total, nil
}

func (store *StoreImpl) GetDeadLetterByID(ctx context.Context, id int64) (*DeadLetterRecord, error) {
	executor := store.getExecutor(ctx)

	const query = `
SELECT id, instance_id, workflow_id, step_id, step_name, step_type, input, error, reason, created_at
FROM workflows.workflow_dlq
WHERE id = $1`

	rec := DeadLetterRecord{}
	if err := executor.QueryRow(ctx, query, id).Scan(
		&rec.ID,
		&rec.InstanceID,
		&rec.WorkflowID,
		&rec.StepID,
		&rec.StepName,
		&rec.StepType,
		&rec.Input,
		&rec.Error,
		&rec.Reason,
		&rec.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEntityNotFound
		}
		return nil, err
	}

	return &rec, nil
}

func (store *StoreImpl) PauseActiveStepsAndClearQueue(ctx context.Context, instanceID int64) error {
	executor := store.getExecutor(ctx)

	// Pause all running steps for this instance
	const pauseRunning = `UPDATE workflows.workflow_steps SET status = 'paused' WHERE instance_id = $1 AND status = 'running'`
	if _, err := executor.Exec(ctx, pauseRunning, instanceID); err != nil {
		return err
	}

	// Remove all queued items for the instance to prevent further automatic progress
	const clearQueue = `DELETE FROM workflows.workflow_queue WHERE instance_id = $1`
	if _, err := executor.Exec(ctx, clearQueue, instanceID); err != nil {
		return err
	}

	return nil
}

func (store *StoreImpl) getExecutor(ctx context.Context) Tx {
	if tx := TxFromContext(ctx); tx != nil {
		return tx
	}

	return store.db
}

func checkJoinReady(waitingFor, completed, failed []string, strategy JoinStrategy) bool {
	if strategy == JoinStrategyAny {
		return len(completed) > 0 || len(failed) > 0
	}

	totalProcessed := len(completed) + len(failed)

	return totalProcessed >= len(waitingFor)
}

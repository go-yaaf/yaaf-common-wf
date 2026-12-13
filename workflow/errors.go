package workflow

import "errors"

var (
	// ErrInvalidDefinition is returned when a workflow definition fails validation.
	ErrInvalidDefinition = errors.New("invalid workflow definition")
	// ErrTaskNotFound is returned when a step references an unregistered task name.
	ErrTaskNotFound = errors.New("task not found")
	// ErrDuplicateTask is returned when registering a task name that already exists.
	ErrDuplicateTask = errors.New("duplicate task registration")
	// ErrInstanceNotFound is returned when a workflow instance ID does not exist in the store.
	ErrInstanceNotFound = errors.New("workflow instance not found")
	// ErrDefinitionNotFound is returned when a workflow definition ID does not exist in the store.
	ErrDefinitionNotFound = errors.New("workflow definition not found")
	// ErrInstanceNotRunning is returned when attempting to cancel an instance that is not actively running.
	ErrInstanceNotRunning = errors.New("workflow instance is not running")
	// ErrNoDefinitionStore is returned when a definition store operation is called without a configured store.
	ErrNoDefinitionStore = errors.New("definition store is not configured")
)

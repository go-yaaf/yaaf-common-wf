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
	// ErrDefinitionAlreadyExists is returned when creating a workflow definition whose ID already exists.
	ErrDefinitionAlreadyExists = errors.New("workflow definition already exists")
	// ErrInstanceNotRunning is returned when attempting to cancel an instance that is not actively running.
	ErrInstanceNotRunning = errors.New("workflow instance is not running")
	// ErrNoDefinitionStore is returned when a definition store operation is called without a configured store.
	ErrNoDefinitionStore = errors.New("definition store is not configured")
	// ErrInvalidTemplate is returned when a workflow template fails validation.
	ErrInvalidTemplate = errors.New("invalid workflow template")
	// ErrTemplateNotFound is returned when a workflow template ID does not exist in the store.
	ErrTemplateNotFound = errors.New("workflow template not found")
	// ErrTemplateAlreadyExists is returned when creating a workflow template whose ID already exists.
	ErrTemplateAlreadyExists = errors.New("workflow template already exists")
	// ErrNoTemplateStore is returned when a template store operation is called without a configured store.
	ErrNoTemplateStore = errors.New("template store is not configured")
	// ErrDebugSessionNotFound is returned when a debug session ID does not exist.
	ErrDebugSessionNotFound = errors.New("debug session not found")
	// ErrDebugSessionFinished is returned when attempting to step or continue a finished debug session.
	ErrDebugSessionFinished = errors.New("debug session has already finished")
	// ErrDebugSessionNotPaused is returned when a debug step/continue is requested while not paused.
	ErrDebugSessionNotPaused = errors.New("debug session is not paused")
)

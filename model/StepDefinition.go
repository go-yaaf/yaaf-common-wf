package model

import (
	. "github.com/go-yaaf/yaaf-common/entity"
)

// region Step Definition ----------------------------------------------------------------------------------------------

// StepDefinition model represents an independent step in a workflow.
// Steps are unaware of predecessors, successors, or parallel wiring; all flow routing is managed at the workflow level.
// @Data
type StepDefinition struct {
	Id              string               `json:"id"`                        // Unique step identifier within the workflow
	Name            string               `json:"name,omitempty"`            // Optional human-readable step name
	Type            StepTypeCode         `json:"type"`                      // Step execution type (TASK, FORK, JOIN, INITIAL, FINAL)
	Task            string               `json:"task,omitempty"`            // Registered Go task name (used when Type is TASK)
	Trigger         TriggerTypeCode      `json:"trigger,omitempty"`         // Trigger type (used when Type is INITIAL: MANUAL, ENTITY_CHANGE, TIME)
	FailFast        bool                 `json:"failFast,omitempty"`        // Cancel sibling branches on first error (used when Type is FORK)
	JoinMode        JoinMode             `json:"joinMode,omitempty"`        // Synchronization mode for JOIN steps (ALL or ANY; default: ALL)
	DelayMs         int64                `json:"delayMs,omitempty"`         // Optional delay in milliseconds before executing the step
	TimeoutMs       int64                `json:"timeoutMs,omitempty"`       // Optional per-attempt execution timeout in milliseconds
	MaxRetries      int                  `json:"maxRetries,omitempty"`      // Optional maximum number of retries on step failure
	RetryDelayMs    int64                `json:"retryDelayMs,omitempty"`    // Optional delay in milliseconds between retry attempts
	HttpConfig      *HttpTaskConfig      `json:"httpConfig,omitempty"`      // Typed configuration for HTTP task steps
	SmtpConfig      *SmtpTaskConfig      `json:"smtpConfig,omitempty"`      // Typed configuration for SMTP task steps
	MessagingConfig *MessagingTaskConfig `json:"messagingConfig,omitempty"` // Typed configuration for Messaging task steps
	DbConfig        *DbTaskConfig        `json:"dbConfig,omitempty"`        // Typed configuration for Database task steps
	CacheConfig     *CacheTaskConfig     `json:"cacheConfig,omitempty"`     // Typed configuration for Cache task steps
	AiConfig        *AiTaskConfig        `json:"aiConfig,omitempty"`        // Typed configuration for AI/LLM task steps
	Config          Json                 `json:"config,omitempty"`          // Step-level configuration variables (overrides workflow-level config.XXX parameters of the same key)
	SetContext      Json                 `json:"setContext,omitempty"`      // Variables written to the shared workflow context (ctx.XXX) after step success ("$.path" extracts from step output; other values are stored literally)
}

// endregion

package workflow

import (
	"context"
	"encoding/json"

	. "github.com/go-yaaf/yaaf-common-wf/model"
)

type IEngine interface {
	MakeHumanDecision(
		ctx context.Context,
		stepId string,
		decidedBy string,
		decision HumanDecisionCode,
		comment *string,
	) error
	CancelWorkflow(
		ctx context.Context,
		instanceId string,
		requestedBy string,
		reason string,
	) error
	AbortWorkflow(
		ctx context.Context,
		instanceId string,
		requestedBy string,
		reason string,
	) error
	// RequeueFromDLQ extracts a record from DLQ and enqueues the step again.
	// If newInput is provided, it will override step input before enqueueing.
	RequeueFromDLQ(
		ctx context.Context,
		dlqId string,
		newInput *json.RawMessage,
	) error
}

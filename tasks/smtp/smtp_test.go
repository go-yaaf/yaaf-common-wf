package smtptask_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	smtptask "github.com/go-yaaf/yaaf-common-wf/tasks/smtp"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func newTestEngine(t *testing.T, reg *workflow.TaskRegistry) *workflow.Engine {
	t.Helper()
	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store, err := yaafdb.NewStore(db)
	require.NoError(t, err)
	require.NoError(t, store.InitDDL())

	engine, err := workflow.NewEngine(reg, store)
	require.NoError(t, err)
	return engine
}

func TestSMTPTaskWorkflowAndStepConfig(t *testing.T) {
	var (
		capturedCfg smtptask.Config
		capturedMsg string
	)

	mockSender := func(_ context.Context, cfg smtptask.Config, msg []byte) error {
		capturedCfg = cfg
		capturedMsg = string(msg)
		return nil
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister(smtptask.TaskName, smtptask.New(mockSender))

	def, err := workflow.NewBuilder("notify-email", "Email Notification").
		Config(smtptask.ConfigHost, "smtp.example.com").
		Config(smtptask.ConfigPort, "587").
		Config(smtptask.ConfigUsername, "mailer").
		Config(smtptask.ConfigPassword, "secret").
		Config(smtptask.ConfigFrom, "noreply@example.com").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("send-email", smtptask.TaskName,
			workflow.WithConfig(smtptask.ConfigTo, []string{"alice@example.com", "bob@example.com"}),
			workflow.WithConfig(smtptask.ConfigCC, "manager@example.com"),
			workflow.WithConfig(smtptask.ConfigBCC, []string{"audit@example.com"}),
			workflow.WithConfig(smtptask.ConfigSubject, "Order Confirmed"),
			workflow.WithConfig(smtptask.ConfigBody, "<h1>Thank you!</h1>"),
			workflow.WithConfig(smtptask.ConfigContentType, "text/html; charset=UTF-8"),
		).
		AddFinal("end").
		Chain("start", "send-email", "end").
		Build()
	require.NoError(t, err)

	raw, err := workflow.ToJSON(def)
	require.NoError(t, err)
	reloaded, err := workflow.FromJSON(raw)
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), reloaded, json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)

	assert.Equal(t, "smtp.example.com", capturedCfg.Host)
	assert.Equal(t, 587, capturedCfg.Port)
	assert.Equal(t, []string{"alice@example.com", "bob@example.com", "manager@example.com", "audit@example.com"}, capturedCfg.AllRecipients())
	assert.Contains(t, capturedMsg, "From: noreply@example.com\r\n")
	assert.Contains(t, capturedMsg, "To: alice@example.com, bob@example.com\r\n")
	assert.Contains(t, capturedMsg, "Cc: manager@example.com\r\n")
	assert.NotContains(t, capturedMsg, "audit@example.com")
	assert.Contains(t, capturedMsg, "\r\n\r\n<h1>Thank you!</h1>")

	var resp smtptask.Response
	require.NoError(t, json.Unmarshal(inst.Output, &resp))
	assert.True(t, resp.Sent)
	assert.Len(t, resp.Recipients, 4)
}

func TestSMTPTaskBodyFallbackAndMissingConfig(t *testing.T) {
	var capturedMsg string
	reg := workflow.NewTaskRegistry()
	reg.MustRegister(smtptask.TaskName, smtptask.New(func(_ context.Context, _ smtptask.Config, msg []byte) error {
		capturedMsg = string(msg)
		return nil
	}))
	engine := newTestEngine(t, reg)

	def, err := workflow.NewBuilder("fallback-body", "Fallback Body").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("send", smtptask.TaskName,
			workflow.WithConfig(smtptask.ConfigHost, "smtp.example.com"),
			workflow.WithConfig(smtptask.ConfigFrom, "a@example.com"),
			workflow.WithConfig(smtptask.ConfigTo, "b@example.com"),
			workflow.WithConfig(smtptask.ConfigSubject, "Payload"),
		).
		AddFinal("end").
		Chain("start", "send", "end").
		Build()
	require.NoError(t, err)

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"orderId":"ORD-9"}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)
	assert.Contains(t, capturedMsg, `{"orderId":"ORD-9"}`)

	badDef, err := workflow.NewBuilder("missing-host", "Missing Host").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("send", smtptask.TaskName,
			workflow.WithConfig(smtptask.ConfigFrom, "a@example.com"),
			workflow.WithConfig(smtptask.ConfigTo, "b@example.com"),
			workflow.WithConfig(smtptask.ConfigSubject, "Test"),
		).
		AddFinal("end").
		Chain("start", "send", "end").
		Build()
	require.NoError(t, err)

	inst, err = engine.Run(context.Background(), badDef, nil)
	require.Error(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.FAILED, inst.Status)
}

func TestSMTPTaskTypedConfigWithRuntimePlaceholders(t *testing.T) {
	var (
		capturedCfg smtptask.Config
		capturedMsg string
	)

	mockSender := func(_ context.Context, cfg smtptask.Config, msg []byte) error {
		capturedCfg = cfg
		capturedMsg = string(msg)
		return nil
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("prepare", func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		workflow.SetVar(ctx, "orderId", "ORD-555")
		workflow.SetVar(ctx, "smtpPass", "s3cr3t")
		return input, nil
	})
	reg.MustRegister(smtptask.TaskName, smtptask.New(mockSender))

	def, err := workflow.NewBuilder("typed-smtp", "Typed SMTP").
		Config("mailHost", "mail.internal.local").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("prep", "prepare").
		AddTask("send-mail", smtptask.TaskName,
			workflow.WithSmtpConfig(model.SmtpTaskConfig{
				Host:               "{{config.mailHost}}",
				Port:               587,
				User:               "mailer",
				Password:           "{{ctx.smtpPass}}",
				UseTLS:             true,
				InsecureSkipVerify: true,
				From:               "noreply@example.com",
				To:                 []string{"{{step.customerEmail}}", "ops@example.com"},
				Cc:                 []string{"lead@example.com"},
				Bcc:                []string{"audit@example.com"},
				Subject:            "Order {{ctx.orderId}} for {{step.customerName}}",
				Body:               "Hello {{step.customerName}}, order {{ctx.orderId}} is ready.",
			}),
		).
		AddFinal("end").
		Chain("start", "prep", "send-mail", "end").
		Build()
	require.NoError(t, err)

	raw, err := workflow.ToJSON(def)
	require.NoError(t, err)
	reloaded, err := workflow.FromJSON(raw)
	require.NoError(t, err)

	engine := newTestEngine(t, reg)
	inst, err := engine.Run(context.Background(), reloaded, json.RawMessage(`{"customerName":"Alice","customerEmail":"alice@example.com"}`))
	require.NoError(t, err)
	assert.Equal(t, model.WorkflowStatusCodes.COMPLETED, inst.Status)

	assert.Equal(t, "mail.internal.local", capturedCfg.Host)
	assert.Equal(t, 587, capturedCfg.Port)
	assert.Equal(t, "mailer", capturedCfg.Username)
	assert.Equal(t, "s3cr3t", capturedCfg.Password)
	assert.True(t, capturedCfg.UseTLS)
	assert.True(t, capturedCfg.InsecureSkipVerify)
	assert.Equal(t, "noreply@example.com", capturedCfg.From)
	assert.Equal(t, []string{"alice@example.com", "ops@example.com"}, capturedCfg.To)
	assert.Equal(t, []string{"lead@example.com"}, capturedCfg.CC)
	assert.Equal(t, []string{"audit@example.com"}, capturedCfg.BCC)
	assert.Equal(t, "Order ORD-555 for Alice", capturedCfg.Subject)
	assert.Equal(t, "Hello Alice, order ORD-555 is ready.", capturedCfg.Body)
	assert.Equal(t, "text/plain", capturedCfg.ContentType)
	assert.Contains(t, capturedMsg, "Content-Type: text/plain\r\n")
	assert.Contains(t, capturedMsg, "Subject: Order ORD-555 for Alice\r\n")
	assert.Contains(t, capturedMsg, "\r\n\r\nHello Alice, order ORD-555 is ready.")
}

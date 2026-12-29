package workflow_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func TestSecretResolverAndRedaction(t *testing.T) {
	t.Setenv("WF_SEC_ENV_TOKEN", "env-secret-value")

	db, err := database.NewInMemoryDatabase()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("use-secret", func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		step, _ := workflow.StepFromContext(ctx)
		resolved := workflow.ResolvePlaceholders(ctx, input, step.HttpConfig.Headers["Authorization"])
		envSecret, ok := workflow.GetSecret(ctx, "ENV_TOKEN")
		require.True(t, ok)
		return json.Marshal(map[string]string{
			"authHeader": resolved,
			"envSecret":  envSecret,
		})
	})

	combined := workflow.SecretResolverFunc(func(ctx context.Context, name string) (string, bool) {
		if v, ok := (workflow.MapSecretResolver{"API_KEY": "map-secret-123"}).Resolve(ctx, name); ok {
			return v, true
		}
		return workflow.EnvSecretResolver("WF_SEC_").Resolve(ctx, name)
	})

	engine, err := workflow.NewEngine(reg, workflow.WithDatabase(db), workflow.WithSecretResolver(combined))
	require.NoError(t, err)

	def, err := workflow.NewBuilder("sec-wf", "Secret Workflow").
		Config("api_key", "literal-cfg-secret").
		Config("env", "prod").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("call", "use-secret",
			workflow.WithHttpConfig(model.HttpTaskConfig{
				Verb:     "GET",
				Endpoint: "https://api.example.com",
				Headers:  map[string]string{"Authorization": "Bearer {{secret.API_KEY}}"},
			}),
			workflow.WithSmtpConfig(model.SmtpTaskConfig{
				Host:     "smtp.example.com",
				Password: "literal-smtp-password",
			}),
			workflow.WithAiConfig(model.AiTaskConfig{
				Provider:  "openai",
				ApiKey:    "sk-literal-ai-key",
				MaxTokens: 512,
			}),
			workflow.WithConfig("step_secret", "literal-step-secret"),
			workflow.WithConfig("ref_secret", "{{secret.API_KEY}}"),
		).
		AddFinal("end").
		Chain("start", "call", "end").
		Build()
	require.NoError(t, err)

	// 1. Runtime execution resolves {{secret.API_KEY}} and GetSecret("ENV_TOKEN"),
	//    while persisted StepInstance.Variables masks secrets.
	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"authHeader":"Bearer map-secret-123","envSecret":"env-secret-value"}`, string(inst.Output))

	varsJSON, err := json.Marshal(inst.Steps[1].Variables)
	require.NoError(t, err)
	assert.NotContains(t, string(varsJSON), "literal-cfg-secret")
	assert.NotContains(t, string(varsJSON), "literal-step-secret")
	assert.NotContains(t, string(varsJSON), "map-secret-123")
	assert.Contains(t, string(varsJSON), workflow.RedactedPlaceholder)

	// 2. RedactDefinitionSecrets masks literals but preserves placeholder references and non-secrets.
	redacted := workflow.RedactDefinitionSecrets(def)
	assert.Equal(t, workflow.RedactedPlaceholder, redacted.Config[0].Value)
	assert.Equal(t, "prod", redacted.Config[1].Value)
	assert.Equal(t, "Bearer {{secret.API_KEY}}", redacted.Steps[1].HttpConfig.Headers["Authorization"])
	assert.Equal(t, workflow.RedactedPlaceholder, redacted.Steps[1].SmtpConfig.Password)
	assert.Equal(t, workflow.RedactedPlaceholder, redacted.Steps[1].AiConfig.ApiKey)
	assert.Equal(t, 512, redacted.Steps[1].AiConfig.MaxTokens)
	assert.Equal(t, workflow.RedactedPlaceholder, redacted.Steps[1].Config["step_secret"])
	assert.Equal(t, "{{secret.API_KEY}}", redacted.Steps[1].Config["ref_secret"])

	// 3. RestoreRedactedDefinitionSecrets preserves existing secrets on round-trip updates.
	redacted.Config[1].Value = "staging"
	workflow.RestoreRedactedDefinitionSecrets(redacted, def)
	assert.Equal(t, "literal-cfg-secret", redacted.Config[0].Value)
	assert.Equal(t, "staging", redacted.Config[1].Value)
	assert.Equal(t, "literal-smtp-password", redacted.Steps[1].SmtpConfig.Password)
	assert.Equal(t, "sk-literal-ai-key", redacted.Steps[1].AiConfig.ApiKey)
	assert.Equal(t, "literal-step-secret", redacted.Steps[1].Config["step_secret"])

	// 4. RedactSensitiveMap handles nested maps safely without mutating input.
	nested := entity.Json{
		"outer": map[string]any{"client_secret": "s3cr3t", "label": "ok"},
	}
	masked := workflow.RedactSensitiveMap(nested)
	assert.Equal(t, workflow.RedactedPlaceholder, masked["outer"].(map[string]any)["client_secret"])
	assert.Equal(t, "ok", masked["outer"].(map[string]any)["label"])
	assert.Equal(t, "s3cr3t", nested["outer"].(map[string]any)["client_secret"])
}

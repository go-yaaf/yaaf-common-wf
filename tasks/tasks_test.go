package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-yaaf/yaaf-common-wf/tasks"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

func TestRegisterAll(t *testing.T) {
	reg := workflow.NewTaskRegistry()
	require.NoError(t, tasks.RegisterAll(reg))

	for _, name := range []string{
		tasks.TaskHTTP,
		tasks.TaskSMTP,
		tasks.TaskJSONMap,
		tasks.TaskTemplate,
		tasks.TaskWebhook,
		tasks.TaskSlack,
		tasks.TaskTeams,
	} {
		assert.True(t, reg.Has(name), "expected task %q to be registered", name)
	}
}

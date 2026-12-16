package tasks

import (
	aitask "github.com/go-yaaf/yaaf-common-wf/tasks/ai"
	cachetask "github.com/go-yaaf/yaaf-common-wf/tasks/cache"
	dbtask "github.com/go-yaaf/yaaf-common-wf/tasks/database"
	httptask "github.com/go-yaaf/yaaf-common-wf/tasks/http"
	"github.com/go-yaaf/yaaf-common-wf/tasks/jsonmap"
	messagingtask "github.com/go-yaaf/yaaf-common-wf/tasks/messaging"
	"github.com/go-yaaf/yaaf-common-wf/tasks/notify"
	smtptask "github.com/go-yaaf/yaaf-common-wf/tasks/smtp"
	templatetask "github.com/go-yaaf/yaaf-common-wf/tasks/template"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// Built-in task names re-exported for convenience.
const (
	TaskHTTP      = httptask.TaskName
	TaskSMTP      = smtptask.TaskName
	TaskMessaging = messagingtask.TaskName
	TaskDatabase  = dbtask.TaskName
	TaskCache     = cachetask.TaskName
	TaskAI        = aitask.TaskName
	TaskJSONMap   = jsonmap.TaskName
	TaskTemplate  = templatetask.TaskName
	TaskWebhook   = notify.TaskWebhook
	TaskSlack     = notify.TaskSlack
	TaskTeams     = notify.TaskTeams
)

// RegisterAll registers all predefined tasks in the given TaskRegistry.
func RegisterAll(reg *workflow.TaskRegistry) error {
	entries := []struct {
		name string
		fn   workflow.TaskFunc
	}{
		{TaskHTTP, httptask.Task},
		{TaskSMTP, smtptask.Task},
		{TaskMessaging, messagingtask.Task},
		{TaskDatabase, dbtask.Task},
		{TaskCache, cachetask.Task},
		{TaskAI, aitask.Task},
		{TaskJSONMap, jsonmap.Task},
		{TaskTemplate, templatetask.Task},
		{TaskWebhook, notify.WebhookTask},
		{TaskSlack, notify.SlackTask},
		{TaskTeams, notify.TeamsTask},
	}
	for _, e := range entries {
		if err := reg.Register(e.name, e.fn); err != nil {
			return err
		}
	}
	return nil
}

// MustRegisterAll registers all predefined tasks and panics on error.
func MustRegisterAll(reg *workflow.TaskRegistry) {
	if err := RegisterAll(reg); err != nil {
		panic(err)
	}
}

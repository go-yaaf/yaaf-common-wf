package templatetask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	htmltmpl "html/template"
	"regexp"
	"strings"
	texttmpl "text/template"

	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for the Template Render task.
const TaskName = "template.render"

// Configuration keys for the Template Render task.
const (
	ConfigTemplate    = "template"    // Go template string (required)
	ConfigFormat      = "format"      // "text" (default) or "html" (uses html/template escaping)
	ConfigParseJSON   = "parseJson"   // If true, validate and return rendered output directly as raw JSON (default: false)
	ConfigOutputField = "outputField" // JSON field name wrapping the rendered string when parseJson is false (default: "rendered")
)

const defaultOutputField = "rendered"

var varPlaceholderRegex = regexp.MustCompile(`\{\{\s*((?:ctx|config|cfg|step|input)\.[^{}\s]+)\s*\}\}`)

// TemplateData is the root data object exposed to Go templates.
type TemplateData struct {
	Input   any         // Parsed JSON input from the previous step
	Context entity.Json // Snapshot of the shared workflow Context (ctx.XXX)
	Config  entity.Json // Merged read-only workflow Config (config.XXX) and step Config variables
}

// Task renders a Go text or HTML template using step input, shared workflow Context, and Config.
var Task workflow.TaskFunc = func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
	tmplStr, ok := workflow.GetConfigString(ctx, ConfigTemplate)
	if !ok || tmplStr == "" {
		return nil, fmt.Errorf("template task: missing required config %q", ConfigTemplate)
	}

	format, _ := workflow.GetConfigString(ctx, ConfigFormat)
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "text"
	}

	// Pre-resolve explicit {{ctx.XXX}}, {{config.XXX}}, {{step.XXX}}, {{input.XXX}} placeholders
	// while keeping Go template directives like {{.Input.x}}, {{.Context.x}}, {{.Config.x}} intact.
	tmplStr = resolveExplicitPlaceholders(ctx, input, tmplStr, format == "html")

	var parsedInput any
	if len(input) > 0 && strings.TrimSpace(string(input)) != "null" {
		if err := json.Unmarshal(input, &parsedInput); err != nil {
			return nil, fmt.Errorf("template task: unmarshal input: %w", err)
		}
	}

	data := TemplateData{
		Input:   parsedInput,
		Context: workflow.GlobalContextFrom(ctx).Snapshot(),
		Config:  workflow.ConfigFromContext(ctx),
	}

	var buf bytes.Buffer
	switch format {
	case "text":
		t, err := texttmpl.New("step").Option("missingkey=zero").Parse(tmplStr)
		if err != nil {
			return nil, fmt.Errorf("template task: parse text template: %w", err)
		}
		if err := t.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("template task: execute text template: %w", err)
		}
	case "html":
		t, err := htmltmpl.New("step").Option("missingkey=zero").Parse(tmplStr)
		if err != nil {
			return nil, fmt.Errorf("template task: parse html template: %w", err)
		}
		if err := t.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("template task: execute html template: %w", err)
		}
	default:
		return nil, fmt.Errorf("template task: unsupported format %q (expected \"text\" or \"html\")", format)
	}

	rendered := buf.String()

	if parseJSON, _ := workflow.GetConfigBool(ctx, ConfigParseJSON); parseJSON {
		raw := bytes.TrimSpace(buf.Bytes())
		if !json.Valid(raw) {
			return nil, fmt.Errorf("template task: rendered output is not valid JSON")
		}
		cp := make(json.RawMessage, len(raw))
		copy(cp, raw)
		return cp, nil
	}

	field, ok := workflow.GetConfigString(ctx, ConfigOutputField)
	if !ok || strings.TrimSpace(field) == "" {
		field = defaultOutputField
	}

	return json.Marshal(map[string]string{field: rendered})
}

func resolveExplicitPlaceholders(ctx context.Context, input json.RawMessage, tmplStr string, escapeHTML bool) string {
	if !strings.Contains(tmplStr, "{{") {
		return tmplStr
	}
	return varPlaceholderRegex.ReplaceAllStringFunc(tmplStr, func(match string) string {
		resolved := workflow.ResolvePlaceholders(ctx, input, match)
		if resolved == match {
			return ""
		}
		if escapeHTML {
			return html.EscapeString(resolved)
		}
		return resolved
	})
}

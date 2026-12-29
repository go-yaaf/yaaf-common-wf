package templatetask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	htmltmpl "html/template"
	"regexp"
	"strconv"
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

var (
	varPlaceholderRegex = regexp.MustCompile(`\{\{\s*((?:ctx|config|cfg|step|input)\.[^{}\s]+)\s*\}\}`)
	nullJSON            = []byte("null")
)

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

	// Bind explicit {{ctx.XXX}}, {{config.XXX}}, {{step.XXX}}, {{input.XXX}} placeholders
	// as safe template function calls so resolved values are never parsed as template directives
	// and html/template applies context-aware escaping automatically.
	tmplStr, phValues := bindExplicitPlaceholders(ctx, input, tmplStr)
	funcs := func(i int) string {
		if i >= 0 && i < len(phValues) {
			return phValues[i]
		}
		return ""
	}

	var parsedInput any
	if trimmedIn := bytes.TrimSpace(input); len(trimmedIn) > 0 && !bytes.Equal(trimmedIn, nullJSON) {
		if err := json.Unmarshal(trimmedIn, &parsedInput); err != nil {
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
		t, err := texttmpl.New("step").Funcs(texttmpl.FuncMap{"__wf_ph": funcs}).Option("missingkey=zero").Parse(tmplStr)
		if err != nil {
			return nil, fmt.Errorf("template task: parse text template: %w", err)
		}
		if err := t.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("template task: execute text template: %w", err)
		}
	case "html":
		t, err := htmltmpl.New("step").Funcs(htmltmpl.FuncMap{"__wf_ph": funcs}).Option("missingkey=zero").Parse(tmplStr)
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

func bindExplicitPlaceholders(ctx context.Context, input json.RawMessage, tmplStr string) (string, []string) {
	if !strings.Contains(tmplStr, "{{") {
		return tmplStr, nil
	}
	var values []string
	rewritten := varPlaceholderRegex.ReplaceAllStringFunc(tmplStr, func(match string) string {
		resolved := workflow.ResolvePlaceholders(ctx, input, match)
		if resolved == match {
			resolved = ""
		}
		idx := len(values)
		values = append(values, resolved)
		return "{{__wf_ph " + strconv.Itoa(idx) + "}}"
	})
	return rewritten, values
}

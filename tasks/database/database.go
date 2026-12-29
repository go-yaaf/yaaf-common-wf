package dbtask

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for SQL/database queries and commands.
const TaskName = "db.query"

// Legacy generic config keys (used only when StepDefinition.DbConfig is nil).
const (
	ConfigOperation   = "operation"
	ConfigQuery       = "query"
	ConfigParams      = "params"
	ConfigSingleRow   = "singleRow"
	ConfigFailOnEmpty = "failOnEmpty"
	ConfigTimeoutSec  = "timeoutSec"
)

// Response is the JSON output produced by db.query.
type Response struct {
	Operation    string        `json:"operation"`
	Count        int           `json:"count,omitempty"`
	RowsAffected int64         `json:"rowsAffected,omitempty"`
	Rows         []entity.Json `json:"rows,omitempty"`
	Row          entity.Json   `json:"row,omitempty"`
}

// Task executes parameterized SQL queries/commands strictly against the host-injected
// database.IDatabase configured on the workflow Engine via workflow.WithTaskDatabase
// (or the main database from workflow.WithDatabase).
var Task workflow.TaskFunc = New(nil)

// New creates a Database TaskFunc backed by the provided yaaf-common database.IDatabase.
// When db is nil, the task resolves the database from the workflow Engine execution context.
func New(db database.IDatabase) workflow.TaskFunc {
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		targetDB := db
		if targetDB == nil {
			ctxDB, ok := workflow.TaskDatabaseFromContext(ctx)
			if !ok {
				return nil, fmt.Errorf("db task: host-injected IDatabase is required")
			}
			targetDB = ctxDB
		}

		cfg := resolveDbConfig(ctx)

		op := strings.ToUpper(strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Operation)))
		if op == "" {
			op = "QUERY"
		}
		if op != "QUERY" && op != "EXEC" {
			return nil, fmt.Errorf("db task: unsupported operation %q (expected QUERY or EXEC)", op)
		}

		query := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Query))
		if query == "" {
			return nil, fmt.Errorf("db task: missing required SQL query")
		}

		args := make([]any, 0, len(cfg.Params))
		for _, p := range cfg.Params {
			args = append(args, workflow.ResolveValuePlaceholders(ctx, input, p))
		}

		return runViaIDatabase(ctx, targetDB, op, query, args, cfg.SingleRow, cfg.FailOnEmpty, cfg.TimeoutSec)
	}
}

func runViaIDatabase(
	ctx context.Context,
	db database.IDatabase,
	op, query string,
	args []any,
	singleRow, failOnEmpty bool,
	timeoutSec int,
) (json.RawMessage, error) {
	if timeoutSec > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
		defer cancel()
	}

	resp := Response{Operation: op}
	if op == "EXEC" {
		affected, err := db.ExecuteSQL(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("db task: exec: %w", err)
		}
		resp.RowsAffected = affected
		return json.Marshal(resp)
	}

	rows, err := db.ExecuteQuery(ctx, "", query, args...)
	if err != nil {
		return nil, fmt.Errorf("db task: query: %w", err)
	}
	if rows == nil {
		rows = []entity.Json{}
	}
	if failOnEmpty && len(rows) == 0 {
		return nil, fmt.Errorf("db task: query returned 0 rows")
	}
	resp.Count = len(rows)
	if len(rows) > 0 {
		resp.Row = rows[0]
	}
	if !singleRow {
		resp.Rows = rows
	}
	return json.Marshal(resp)
}

func resolveDbConfig(ctx context.Context) model.DbTaskConfig {
	if step, ok := workflow.StepFromContext(ctx); ok && step.DbConfig != nil {
		return *step.DbConfig
	}
	var cfg model.DbTaskConfig
	if v, ok := workflow.GetConfigString(ctx, ConfigOperation); ok {
		cfg.Operation = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigQuery); ok {
		cfg.Query = v
	}
	if v, ok := workflow.GetConfigBool(ctx, ConfigSingleRow); ok {
		cfg.SingleRow = v
	}
	if v, ok := workflow.GetConfigBool(ctx, ConfigFailOnEmpty); ok {
		cfg.FailOnEmpty = v
	}
	if v, ok := workflow.GetConfigInt(ctx, ConfigTimeoutSec); ok {
		cfg.TimeoutSec = v
	}
	if rawParams, exists := workflow.GetConfig(ctx, ConfigParams); exists && rawParams != nil {
		switch p := rawParams.(type) {
		case []string:
			cfg.Params = append([]string(nil), p...)
		case []any:
			cfg.Params = make([]string, 0, len(p))
			for _, item := range p {
				cfg.Params = append(cfg.Params, fmt.Sprint(item))
			}
		}
	}
	return cfg
}

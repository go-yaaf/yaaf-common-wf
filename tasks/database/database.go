package dbtask

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-yaaf/yaaf-common/database"
	"github.com/go-yaaf/yaaf-common/entity"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for SQL/database queries and commands.
const TaskName = "db.query"

// Legacy generic config keys (used only when StepDefinition.DbConfig is nil).
const (
	ConfigDriver      = "driver"
	ConfigDSN         = "dsn"
	ConfigOperation   = "operation"
	ConfigQuery       = "query"
	ConfigParams      = "params"
	ConfigSingleRow   = "singleRow"
	ConfigFailOnEmpty = "failOnEmpty"
	ConfigTimeoutSec  = "timeoutSec"
)

const defaultQueryTimeout = 30 * time.Second

var (
	poolMu   sync.RWMutex
	sqlPools = make(map[string]*sql.DB)
)

func getPooledSQLDB(driverName, dsn string) (*sql.DB, error) {
	key := driverName + "|" + dsn
	poolMu.RLock()
	existing, ok := sqlPools[key]
	poolMu.RUnlock()
	if ok {
		return existing, nil
	}

	poolMu.Lock()
	defer poolMu.Unlock()
	if existing, ok := sqlPools[key]; ok {
		return existing, nil
	}
	conn, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	if driverName == "sqlite" {
		conn.SetMaxOpenConns(1)
	} else {
		conn.SetMaxOpenConns(10)
	}
	sqlPools[key] = conn
	return conn, nil
}

// Response is the JSON output produced by db.query.
type Response struct {
	Operation    string        `json:"operation"`
	Count        int           `json:"count,omitempty"`
	RowsAffected int64         `json:"rowsAffected,omitempty"`
	Rows         []entity.Json `json:"rows,omitempty"`
	Row          entity.Json   `json:"row,omitempty"`
}

// Task executes parameterized SQL queries/commands using the IDatabase resolved from the workflow Engine
// (workflow.WithTaskDatabase when provided, otherwise the main database from workflow.WithDatabase)
// or an explicit DbConfig.DSN override.
var Task workflow.TaskFunc = New(nil)

// New creates a Database TaskFunc backed by the provided yaaf-common database.IDatabase.
// When DbConfig.DSN is empty and db is nil, the task resolves TaskDatabase (or main database fallback) from the workflow Engine execution context.
func New(db database.IDatabase) workflow.TaskFunc {
	return newTask(db, nil)
}

// NewWithSQL creates a Database TaskFunc backed by the caller's pre-configured *sql.DB.
func NewWithSQL(sqlDB *sql.DB) workflow.TaskFunc {
	return newTask(nil, sqlDB)
}

func newTask(yaafDB database.IDatabase, injectedSQL *sql.DB) workflow.TaskFunc {
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		cfg := resolveDbConfig(ctx)

		driver := strings.ToLower(strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.Driver)))
		dsn := strings.TrimSpace(workflow.ResolvePlaceholders(ctx, input, cfg.DSN))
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

		timeout := defaultQueryTimeout
		if cfg.TimeoutSec > 0 {
			timeout = time.Duration(cfg.TimeoutSec) * time.Second
		}
		queryCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		// Path 1: Host-injected yaaf-common database.IDatabase (via New(db) or Engine's WithTaskDatabase) when no override DSN is specified.
		if dsn == "" && (driver == "" || driver == "yaaf") {
			if yaafDB != nil {
				return runViaIDatabase(yaafDB, op, query, args, cfg.SingleRow, cfg.FailOnEmpty)
			}
			if injectedSQL == nil {
				ctxDB, ok := workflow.TaskDatabaseFromContext(ctx)
				if !ok {
					return nil, fmt.Errorf("db task: TaskDatabase (IDatabase) is not configured on the workflow engine")
				}
				return runViaIDatabase(ctxDB, op, query, args, cfg.SingleRow, cfg.FailOnEmpty)
			}
		}

		// Path 2: Explicitly injected *sql.DB (NewWithSQL) or pooled DSN override.
		var sqlDB *sql.DB
		var err error
		if injectedSQL != nil && dsn == "" {
			sqlDB = injectedSQL
		} else if dsn == "" {
			return nil, fmt.Errorf("db task: TaskDatabase (IDatabase) or explicit DSN is required")
		} else {
			sqlDriver := inferSQLDriver(driver, dsn)
			sqlDB, err = getPooledSQLDB(sqlDriver, dsn)
		}
		if err != nil {
			return nil, fmt.Errorf("db task: open connection: %w", err)
		}

		return runViaSQL(queryCtx, sqlDB, op, query, args, cfg.SingleRow, cfg.FailOnEmpty)
	}
}

func inferSQLDriver(driver, dsn string) string {
	switch driver {
	case "postgres", "postgresql", "pgx":
		return "pgx"
	case "sqlite", "sqlite3":
		return "sqlite"
	}
	lowerDSN := strings.ToLower(strings.TrimSpace(dsn))
	if strings.HasPrefix(lowerDSN, "postgres://") || strings.HasPrefix(lowerDSN, "postgresql://") {
		return "pgx"
	}
	return "sqlite"
}

func runViaIDatabase(
	db database.IDatabase,
	op, query string,
	args []any,
	singleRow, failOnEmpty bool,
) (json.RawMessage, error) {
	resp := Response{Operation: op}
	if op == "EXEC" {
		affected, err := db.ExecuteSQL(query, args...)
		if err != nil {
			return nil, fmt.Errorf("db task: exec: %w", err)
		}
		resp.RowsAffected = affected
		return json.Marshal(resp)
	}

	rows, err := db.ExecuteQuery("", query, args...)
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

func runViaSQL(
	ctx context.Context,
	db *sql.DB,
	op, query string,
	args []any,
	singleRow, failOnEmpty bool,
) (json.RawMessage, error) {
	resp := Response{Operation: op}
	if op == "EXEC" {
		result, err := db.ExecContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("db task: exec: %w", err)
		}
		affected, _ := result.RowsAffected()
		resp.RowsAffected = affected
		return json.Marshal(resp)
	}

	sqlRows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("db task: query: %w", err)
	}
	defer func() { _ = sqlRows.Close() }()

	cols, err := sqlRows.Columns()
	if err != nil {
		return nil, fmt.Errorf("db task: read columns: %w", err)
	}

	rows := make([]entity.Json, 0)
	for sqlRows.Next() {
		rawVals := make([]any, len(cols))
		scanPtrs := make([]any, len(cols))
		for i := range rawVals {
			scanPtrs[i] = &rawVals[i]
		}
		if err := sqlRows.Scan(scanPtrs...); err != nil {
			return nil, fmt.Errorf("db task: scan row: %w", err)
		}
		rowObj := make(entity.Json, len(cols))
		for i, col := range cols {
			rowObj[col] = normalizeSQLValue(rawVals[i])
		}
		rows = append(rows, rowObj)
	}
	if err := sqlRows.Err(); err != nil {
		return nil, fmt.Errorf("db task: iterate rows: %w", err)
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

func normalizeSQLValue(v any) any {
	switch val := v.(type) {
	case []byte:
		return string(val)
	case time.Time:
		return val.Format(time.RFC3339Nano)
	default:
		return val
	}
}

func resolveDbConfig(ctx context.Context) model.DbTaskConfig {
	if step, ok := workflow.StepFromContext(ctx); ok && step.DbConfig != nil {
		return *step.DbConfig
	}
	var cfg model.DbTaskConfig
	if v, ok := workflow.GetConfigString(ctx, ConfigDriver); ok {
		cfg.Driver = v
	}
	if v, ok := workflow.GetConfigString(ctx, ConfigDSN); ok {
		cfg.DSN = v
	}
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
			for _, item := range p {
				cfg.Params = append(cfg.Params, fmt.Sprint(item))
			}
		}
	}
	return cfg
}

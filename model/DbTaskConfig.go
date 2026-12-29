package model

// region Database Task Configuration ----------------------------------------------------------------------------------

// DbTaskConfig model represents the typed configuration for a SQL / database task step.
// All database operations execute strictly against the host-injected database.IDatabase
// configured via workflow.WithTaskDatabase (or the main database from workflow.WithDatabase).
// All string fields and parameter expressions support runtime {{...}} placeholders.
// @Data
type DbTaskConfig struct {
	Operation   string   `json:"operation,omitempty"`   // "QUERY" (SELECT returning rows) or "EXEC" (INSERT/UPDATE/DELETE/DDL); default: "QUERY"
	Query       string   `json:"query"`                 // Parameterized SQL statement ($1/$2 or ? placeholders)
	Params      []string `json:"params,omitempty"`      // Positional SQL arguments resolved at runtime (e.g. "{{step.orderId}}")
	SingleRow   bool     `json:"singleRow,omitempty"`   // Return first row object under "row" when true
	FailOnEmpty bool     `json:"failOnEmpty,omitempty"` // Fail step when QUERY returns 0 rows
	TimeoutSec  int      `json:"timeoutSec,omitempty"`  // Optional query timeout in seconds (default: 30)
}

// endregion

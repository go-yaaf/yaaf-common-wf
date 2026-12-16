package model

// region Cache Task Configuration -------------------------------------------------------------------------------------

// CacheTaskConfig model represents the typed configuration for a key-value / hash cache task step.
// All string fields support runtime {{...}} placeholders.
// @Data
type CacheTaskConfig struct {
	Operation  string `json:"operation"`            // Operation: "GET", "SET", "SETNX", "DELETE", "EXISTS", "HGET", "HSET", "HDEL"
	Key        string `json:"key"`                  // Cache key
	Field      string `json:"field,omitempty"`      // Hash field name (used for HGET, HSET, HDEL)
	Value      string `json:"value,omitempty"`      // Value to store for SET / SETNX / HSET (defaults to step input JSON when empty)
	TTLSec     int    `json:"ttlSec,omitempty"`     // Optional expiration TTL in seconds (0 = no expiration)
	FailOnMiss bool   `json:"failOnMiss,omitempty"` // Fail step when GET / HGET misses
}

// endregion

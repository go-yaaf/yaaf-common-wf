package model

// RetryStrategyCode represents the retry strategy code
// @Enum
type RetryStrategyCode = int

// List of retry strategy codes
// @EnumValuesFor: RetryStrategyCode
type retryStrategyCode struct {
	// Undefined [0]
	UNDEFINED RetryStrategyCode `value:"0"`

	// Fixed delay between retries [1]
	FIXED RetryStrategyCode `value:"1"`

	// Exponential backoff: delay = base * 2^attempt [2]
	EXPONENTIAL RetryStrategyCode `value:"2"`

	// Linear backoff: delay = base * attempt [3]
	LINEAR RetryStrategyCode `value:"2"`

	IsValid func(int) bool
	String  func(int) string
}

var RetryStrategyCodes = &retryStrategyCode{
	UNDEFINED:   0, // Undefined [0]
	FIXED:       1, // Fixed [1]
	EXPONENTIAL: 2, // Exponential backoff [2]
	LINEAR:      3, // Linear backoff [2]
	IsValid:     isValidRetryStrategyCodes,
	String:      stringRetryStrategyCodes,
}

func isValidRetryStrategyCodes(code int) bool {
	return code >= 0 && code <= 3
}

var retryStrategyCodes = []string{
	"UNDEFINED",
	"FIXED",
	"EXPONENTIAL",
	"LINEAR",
}

func stringRetryStrategyCodes(code int) string {
	if isValidRetryStrategyCodes(code) {
		return retryStrategyCodes[code]
	} else {
		return "UNKNOWN"
	}
}

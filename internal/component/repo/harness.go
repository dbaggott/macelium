//go:build harness

package repo

// The test build retries a failed fetch at once.
func init() { fetchRetry = 0 }

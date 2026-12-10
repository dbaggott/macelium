//go:build harness

package secrets

import "os"

// The test build's scans of a repo fail, with MACELIUM_HARNESS_SCAN_FAILS
// set, as git does given an option value it does not know.
func init() {
	if os.Getenv("MACELIUM_HARNESS_SCAN_FAILS") != "" {
		patchOptions = append(patchOptions, "--submodule=macelium-harness-scan-fails")
	}
}

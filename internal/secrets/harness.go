//go:build harness

package secrets

import "os"

// The test build's scans of a repo fail, with MACELIUM_HARNESS_SCAN_FAILS
// set, as git does given an option value it does not know, and its scans of
// an edit alone (Edit), with MACELIUM_HARNESS_EDIT_SCAN_FAILS set.
func init() {
	const fails = "--submodule=macelium-harness-scan-fails"
	if os.Getenv("MACELIUM_HARNESS_SCAN_FAILS") != "" {
		patchOptions = append(patchOptions, fails)
	}
	if os.Getenv("MACELIUM_HARNESS_EDIT_SCAN_FAILS") != "" {
		editOptions = append(editOptions, fails)
	}
}

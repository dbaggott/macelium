package cli

import (
	"regexp"
	"testing"
)

func TestHelpThatNamesWhatOnlyAMacHasCarriesTheNote(t *testing.T) {
	macs := regexp.MustCompile(`brew|Homebrew|mise|macOS|System\s+Settings`)
	for command, text := range helpText {
		if found := macs.FindString(string(text)); (found != "") != describesMacParts[command] {
			t.Errorf("%q: names %q, and describesMacParts is %v", command, found, describesMacParts[command])
		}
	}
}

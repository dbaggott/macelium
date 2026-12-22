// Package wording owns the word for the computer macelium runs on.
package wording

import (
	"runtime"
	"strings"
)

// Phrase is text of macelium's own, with {machine} where the word for the
// computer it runs on goes, as in "on this {machine}". It is a type of its own
// so that only a literal passes for one: a string that could hold a user's
// value has to be converted.
type Phrase string

var machine = wordOn(runtime.GOOS)

func wordOn(goos string) string {
	if goos == "darwin" {
		return "Mac"
	}
	return "machine"
}

// SetOS has phrases name a computer that runs goos, so that a test expects one
// word whatever it runs on.
func SetOS(goos string) { machine = wordOn(goos) }

// Fill returns p with the word in place. Fill a phrase when it is shown, and
// add values to what Fill returns, not to p.
func Fill(p Phrase) string { return strings.ReplaceAll(string(p), "{machine}", machine) }

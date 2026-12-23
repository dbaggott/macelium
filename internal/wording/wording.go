// Package wording owns the words that differ by the computer macelium runs on.
package wording

import "strings"

// Phrase is text of macelium's own, with {machine} where the word for the
// computer it runs on goes, as in "on this {machine}", and {upgrade} where the
// command that upgrades macelium does. It is a type of its own
// so that only a literal passes for one: a string that could hold a user's
// value has to be converted.
type Phrase string

// machine is right for every computer until the platform's own word is set.
var machine = "machine"

// SetMachine sets the word for the computer, as in "this Mac".
func SetMachine(word string) { machine = word }

var upgrade string

// SetUpgrade sets the command that upgrades macelium.
func SetUpgrade(command string) { upgrade = command }

// Fill returns p with the words in place. Fill a phrase when it is shown, and
// add values to what Fill returns, not to p.
func Fill(p Phrase) string {
	return strings.NewReplacer("{machine}", machine, "{upgrade}", upgrade).Replace(string(p))
}

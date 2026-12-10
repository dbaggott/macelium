package app

import (
	"strings"
	"testing"
)

func TestWithSharedChangesOnlyTheDeclarationsOwnText(t *testing.T) {
	for _, c := range []struct{ text, key, value, want string }{
		{"contract 1\n", "history-days", "90", "contract 2\nhistory-days 90\n"},
		{"contract 1", "history-days", "90", "contract 2\nhistory-days 90\n"},
		{"contract 1; brewfile conf/Brewfile\nhistory-days 90  # the laptop\n", "history-days", "30", "contract 2; brewfile conf/Brewfile\nhistory-days 30  # the laptop\n"},
		{"contract 2\n# mine\nhistory-days 90  # the laptop\nschedule daily 9\n", "history-days", "", "contract 2\n# mine\nschedule daily 9\n"},
		{"contract 1\n", "schedule", "", "contract 1\n"},
	} {
		got, _, err := withShared("macelium.conf", []byte(c.text), c.key, c.value)
		if err != nil || got != c.want {
			t.Errorf("%q, %s %q: got %q, %v, want %q", c.text, c.key, c.value, got, err, c.want)
		}
	}
}

func TestWithSharedRefusesToRemoveADeclarationThatSharesItsLine(t *testing.T) {
	_, _, err := withShared("macelium.conf", []byte("contract 2\nhistory-days 90; brewfile b\n"), "history-days", "")
	if err == nil || !strings.Contains(err.Error(), "macelium.conf:2 holds more than history-days") {
		t.Errorf("err: %v", err)
	}
}

func TestHistoryDaysTakesFromOneToACentury(t *testing.T) {
	for value, ok := range map[string]bool{"1": true, "36500": true, "0": false, "36501": false, "9223372036854775807": false, "x": false} {
		if _, err := checkHistoryDays(value); (err == nil) != ok {
			t.Errorf("%s: %v", value, err)
		}
	}
}

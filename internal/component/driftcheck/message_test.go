package driftcheck

import (
	"testing"
	"time"

	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestAMessageReadsBackWithoutItsControlCharacters(t *testing.T) {
	state := t.TempDir()
	overdue := time.Unix(1790000000, 0)
	if err := (Message{Line: "macelium: \x1b[31mred\n\x07", Overdue: overdue}).Write(state); err != nil {
		t.Fatal(err)
	}
	m, ok := ReadMessage(state)
	if !ok || m.Line != "macelium: [31mred" || !m.Overdue.Equal(overdue) {
		t.Errorf("read %+v, %v", m, ok)
	}
}

func TestAMessageThatCannotBeReadCountsAsAbsent(t *testing.T) {
	state := t.TempDir()
	if m, ok := ReadMessage(state); ok {
		t.Errorf("with no file: %+v", m)
	}
	for _, text := range []string{"", "\n", "soon\nmacelium: x\n", "0\nmacelium: x\n", "-5\nmacelium: x\n", "99999999999999999999999\nmacelium: x\n"} {
		componenttest.Write(t, messageFile(state), text)
		if m, ok := ReadMessage(state); ok {
			t.Errorf("%q: %+v", text, m)
		}
	}
}

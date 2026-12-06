package catalog

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/settings"
)

// at returns the entry's setting as this Mac has it, at a value of type typ.
func at(e Entry, typ, value string) settings.Setting {
	s := e.Setting()
	s.Type, s.Values = typ, []string{value}
	return s
}

func TestEveryDefaultHasASourceAndAnAgreeingReadingPerRelease(t *testing.T) {
	data, err := os.ReadFile("testdata/defaults.tsv")
	if err != nil {
		t.Fatal(err)
	}
	records := map[string][]string{}
	var header []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Split(line, "\t")
		switch {
		case strings.HasPrefix(line, "#"):
		case header == nil:
			header = fields
		case len(fields) != len(header):
			t.Errorf("%d fields, want %d: %s", len(fields), len(header), line)
		default:
			records[strings.Join(fields[:3], " ")] = fields[3:]
		}
	}
	if want := []string{"host", "domain", "key", "default", "macOS 15", "macOS 26", "macOS 27", "source"}; !slices.Equal(header, want) {
		t.Fatalf("header %q, want %q", header, want)
	}
	for _, e := range Entries {
		host := "user"
		if e.CurrentHost {
			host = "current-host"
		}
		id := strings.Join([]string{host, e.Domain, e.Key}, " ")
		r, ok := records[id]
		if !ok {
			t.Errorf("%s has no record, or two entries", id)
			continue
		}
		delete(records, id)
		if r[0] != e.Default {
			t.Errorf("%s: default %q, recorded %q", id, e.Default, r[0])
		}
		for i, reading := range r[1:4] {
			if reading != "unset" && (reading == "" || e.Changed(at(e, e.Type, reading))) {
				t.Errorf("%s: %s has %q, not the default %q", id, header[4+i], reading, e.Default)
			}
		}
		if !strings.HasPrefix(r[4], "https://") {
			t.Errorf("%s: source %q", id, r[4])
		}
		if e.Description == "" || e.Category == "" || strings.Contains(e.Description, "\n") {
			t.Errorf("%s: description %q, category %q", id, e.Description, e.Category)
		}
	}
	for id := range records {
		t.Errorf("%s is recorded and no entry", id)
	}
}

func TestChangedTakesEachWayToWriteTheDefault(t *testing.T) {
	t.Setenv("HOME", "/Users/sam")
	off := Entry{Type: "bool", Default: "false", Description: "Show it"}
	size := Entry{Type: "int", Default: "48", Description: "Size"}
	folder := Entry{Type: "string", Default: "~/Desktop", Description: "Folder"}
	none := Entry{Type: "string", Description: "Path"}
	for _, tc := range []struct {
		e          Entry
		typ, value string
		summary    string
	}{
		{off, "bool", "false", ""},
		{off, "int", "0", ""},
		{off, "string", "NO", ""},
		{off, "bool", "true", "Show it: on (macOS default: off)"},
		{off, "int", "1", "Show it: on (macOS default: off)"},
		{off, "string", "YES", "Show it: on (macOS default: off)"},
		{off, "string", "odd", "Show it: odd (macOS default: off)"},
		{off, "array", "a", `Show it: ["a"] (macOS default: off)`},
		{size, "float", "48", ""},
		{size, "int", "36", "Size: 36 (macOS default: 48)"},
		{folder, "string", "/Users/sam/Desktop", ""},
		{folder, "string", "/Users/sam/Desktop/", ""},
		{folder, "string", "~/Desktop", ""},
		{folder, "string", "/Users/sam/Shots", "Folder: /Users/sam/Shots (macOS default: ~/Desktop)"},
		{none, "string", "", ""},
		{none, "string", "x", "Path: x (macOS default: none)"},
	} {
		current := at(tc.e, tc.typ, tc.value)
		if got := tc.e.Changed(current); got != (tc.summary != "") {
			t.Errorf("%s %s of %+v: changed %t", tc.typ, tc.value, tc.e, got)
		}
		if got := tc.e.Summary(current); tc.summary != "" && got != tc.summary {
			t.Errorf("summary %q, want %q", got, tc.summary)
		}
	}
}

package catalog

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/wording"
)

// at returns the entry's setting as this Mac has it, at a value of type typ.
func at(e Entry, typ, value string) settings.Setting {
	s := e.Setting()
	s.Type, s.Values = typ, []string{value}
	return s
}

func TestEveryEntryHasTheReadingsItsDefaultNeeds(t *testing.T) {
	data, err := os.ReadFile("testdata/defaults.tsv")
	if err != nil {
		t.Fatal(err)
	}
	records := map[string][]string{}
	var header []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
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
	if want := []string{"host", "domain", "key", "default", "macOS 15", "macOS 26", "macOS 27",
		"macOS 15 in use", "macOS 26 in use", "macOS 27 in use", "real Mac", "source"}; !slices.Equal(header, want) {
		t.Fatalf("header %q, want %q", header, want)
	}
	// Settings of hardware a VM may not present.
	hardware := map[string]bool{
		"user NSGlobalDomain com.apple.mouse.scaling":    true,
		"user NSGlobalDomain com.apple.trackpad.scaling": true,
		"user com.apple.HIToolbox AppleFnUsageType":      true,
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
		if e.NoDefault {
			if e.Default != "" {
				t.Errorf("%s has no default, and default %q", id, e.Default)
			}
			readings := r[1:7]
			if hardware[id] {
				readings = r[1:8]
			} else if r[7] != "" {
				t.Errorf("%s: real Mac has %q, for a setting a VM presents", id, r[7])
			}
			for i, reading := range readings {
				if reading != "unset" {
					t.Errorf("%s has no default, and %s has %q, not unset", id, header[4+i], reading)
				}
			}
		} else {
			for i, reading := range r[1:4] {
				if reading != "unset" && (reading == "" || e.Changed(at(e, e.Type, reading))) {
					t.Errorf("%s: %s has %q, not the default %q", id, header[4+i], reading, e.Default)
				}
			}
			if slices.ContainsFunc(r[4:8], func(f string) bool { return f != "" }) {
				t.Errorf("%s has a default, and readings for one with none: %q", id, r[4:8])
			}
			if !strings.HasPrefix(r[8], "https://") {
				t.Errorf("%s: source %q", id, r[8])
			}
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
	view := Entry{Type: "string", Default: "icnv", Description: "View", Names: map[string]string{"icnv": "icons", "Nlsv": "list"}}
	level := Entry{Type: "int", Default: "1", Description: "Level", Names: map[string]string{"1": "medium", "2": "firm"}}
	none := Entry{Type: "string", Description: "Path"}
	rate := Entry{Type: "int", NoDefault: true, Description: "Rate"}
	fn := Entry{Type: "int", NoDefault: true, Description: "Fn key", Names: map[string]string{"0": "nothing", "2": "emoji"}}
	beep := Entry{Type: "bool", NoDefault: true, Description: "Beep"}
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
		{view, "string", "Nlsv", "View: list (macOS default: icons)"},
		{view, "string", "odd", "View: odd (macOS default: icons)"},
		{level, "float", "2", "Level: firm (macOS default: medium)"},
		{none, "string", "", ""},
		{none, "string", "x", "Path: x (macOS default: none)"},
		{rate, "int", "2", "Rate: 2"},
		{rate, "float", "0.5", "Rate: 0.5"},
		{fn, "int", "0", "Fn key: nothing"},
		{fn, "float", "2", "Fn key: emoji"},
		{beep, "int", "0", "Beep: off"},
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

func TestShareableWithTheRestOfTheSetting(t *testing.T) {
	t.Setenv("HOME", "/Users/sam")
	e := Entry{Domain: "d", Key: "target", Type: "string", Rest: Rest{Value: "other", Key: "path"}}
	for _, tc := range []struct {
		target string
		d      settings.Domain
		want   bool
	}{
		{"other", settings.Domain{"path": "file:///Users/sam/Code/"}, false},
		{"other", settings.Domain{"path": "file:///Users/Shared/"}, true},
		{"other", settings.Domain{"path": []byte("x")}, false},
		{"other", settings.Domain{}, false},
		{"home", settings.Domain{"path": "file:///Users/sam/"}, true},
		{"file:///Users/sam/", settings.Domain{}, false},
	} {
		if got := e.Shareable(at(e, "string", tc.target), tc.d); got != tc.want {
			t.Errorf("%s with %v: %t", tc.target, tc.d, got)
		}
	}
}

func TestTheRestOfASettingIsInEffectOnlyAtItsValue(t *testing.T) {
	target := Entry{Domain: "d", Key: "target", Type: "string", Rest: Rest{Value: "other", Key: "path"}}
	path := Entry{Domain: "d", Key: "path", Type: "string"}
	elsewhere := Entry{Domain: "e", Key: "path", Type: "string"}
	entries := []Entry{target, path, elsewhere}
	for _, tc := range []struct {
		e    Entry
		d    settings.Domain
		want bool
	}{
		{path, settings.Domain{"target": "other", "path": "x"}, true},
		{path, settings.Domain{"target": "home", "path": "x"}, false},
		{path, settings.Domain{"path": "x"}, false},
		{path, settings.Domain{"target": []byte("other"), "path": "x"}, false},
		{target, settings.Domain{"target": "home"}, true},
		{elsewhere, settings.Domain{"path": "x"}, true},
	} {
		if got := tc.e.InEffect(entries, tc.d); got != tc.want {
			t.Errorf("%s %s with %v: %t", tc.e.Domain, tc.e.Key, tc.d, got)
		}
	}
}

// Finder's own name for its search scope isn't macelium's word for the
// computer.
func TestANameMacOSGivesIsNotReworded(t *testing.T) {
	t.Cleanup(func() { wording.SetOS(runtime.GOOS) })
	wording.SetOS("linux")
	i := slices.IndexFunc(Entries, func(e Entry) bool { return e.Key == "FXDefaultSearchScope" })
	if got := Entries[i].Shown(Entries[i].Setting()); got != "this Mac" {
		t.Errorf("shown as %q", got)
	}
}

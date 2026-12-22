package componenttest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// Stub puts a command named name, running the shell script body, first on
// PATH for the test.
func Stub(t *testing.T, name, body string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// Write writes content to path, making its directory.
func Write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// InfoPlist writes the Info.plist of the app at path, with its bundle ID and,
// when not "", its version. Where there is no plutil, macOS's command that
// macelium reads one with, a stand-in for it goes on PATH.
func InfoPlist(t *testing.T, app, id, version string) {
	t.Helper()
	keys := "<key>CFBundleIdentifier</key><string>" + id + "</string>"
	if version != "" {
		keys += "<key>CFBundleShortVersionString</key><string>" + version + "</string>"
	}
	Write(t, filepath.Join(app, "Contents/Info.plist"), `<plist version="1.0"><dict>`+keys+`</dict></plist>`)
	if _, err := exec.LookPath("plutil"); err != nil {
		Stub(t, "plutil", `[ "$1 $3" = "-extract raw" ] && sed -n "s|.*<key>$2</key><string>\([^<]*\)</string>.*|\1|p" "$4" | grep .`)
	}
}

// AssertItem checks that item carries every field a drift item has, and is
// the want component's, of kind want.
func AssertItem(t *testing.T, item component.Item, comp string, kind component.Kind) {
	t.Helper()
	if item.Component != comp || item.Kind != kind {
		t.Errorf("%+v: want component %s, kind %s", item, comp, kind)
	}
	for field, value := range map[string]string{
		"key": item.Key, "current": item.Current, "declared": item.Declared,
		"source": item.Source, "summary": item.Summary,
	} {
		if value == "" {
			t.Errorf("%+v: no %s", item, field)
		}
	}
}

// Items returns the items of a component's checks, in order.
func Items(c component.Component) []component.Item {
	var items []component.Item
	for _, check := range c.Checks() {
		items = append(items, check.Items...)
	}
	return items
}

// Offers returns the letters of the choices an item's question offers, in
// order, but the one to skip it.
func Offers(item component.Item) string {
	var keys []byte
	for _, d := range reconcile.Offers(item) {
		if !d.Undecided() {
			keys = append(keys, reconcile.Key(d))
		}
	}
	return string(keys)
}

// Decide returns items each decided o, or, for a job, to run.
func Decide(o component.Outcome, items ...component.Item) []component.Decision {
	decisions := make([]component.Decision, len(items))
	for i, item := range items {
		decisions[i] = component.Decision{Item: item, Outcome: o}
		if item.Compared == nil {
			decisions[i] = component.Decision{Item: item, Run: true}
		}
	}
	return decisions
}

// Decided is Decide for an item that only a test has, with this Mac's entry
// and the state repo's.
func Decided(o component.Outcome, item component.Item, mac, repo *component.Entry) component.Decision {
	item.Compared = &component.Compared{Mac: mac, Repo: repo}
	return component.Decision{Item: item, Outcome: o}
}

// LocalEntry is this Mac's entry for an item saved for this Mac only.
func LocalEntry() *component.Entry {
	return &component.Entry{Exception: &component.Exception{As: component.AsLocal}}
}

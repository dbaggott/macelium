package componenttest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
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

package brew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppsGoneFollowsHomebrewsRecord(t *testing.T) {
	const config = `{"default": {"appdir": "ROOT/default"}, "env": {}, "explicit": {}}`
	const app = `{"uninstall_artifacts": [{"app": ["Sub/A.app"]}]}`
	for name, tc := range map[string]struct {
		receipt, config string
		// The apps that are here, and folders with nothing in them.
		here, empty []string
		want        bool
	}{
		"gone":                      {receipt: app, config: config, empty: []string{"default"}, want: true},
		"here":                      {receipt: app, config: config, here: []string{"default/A.app"}},
		"an empty folder":           {receipt: app, config: config, empty: []string{"default/A.app"}, want: true},
		"its folder is missing too": {receipt: app, config: config},
		"one of two here": {
			receipt: `{"uninstall_artifacts": [{"app": ["A.app"]}, {"app": ["B.app"]}]}`, config: config,
			here: []string{"default/B.app"},
		},
		"renamed, here": {
			receipt: `{"uninstall_artifacts": [{"app": ["A.app", {"target": "B.app"}]}]}`, config: config,
			here: []string{"default/B.app"},
		},
		"renamed, gone": {
			receipt: `{"uninstall_artifacts": [{"app": ["A.app", {"target": "B.app"}]}]}`, config: config,
			here: []string{"default/A.app"}, want: true,
		},
		"a full target, gone": {
			receipt: `{"uninstall_artifacts": [{"app": ["A.app", {"target": "ROOT/other/A.app"}]}]}`, config: config,
			here: []string{"default/A.app"}, empty: []string{"other"}, want: true,
		},
		"a target in the home folder, gone": {
			receipt: `{"uninstall_artifacts": [{"app": ["A.app", {"target": "~/Applications/A.app"}]}]}`, config: config,
			here: []string{"default/A.app"}, empty: []string{"home/Applications"}, want: true,
		},
		"env goes before default": {
			receipt: app, config: `{"default": {"appdir": "ROOT/default"}, "env": {"appdir": "ROOT/env"}, "explicit": {}}`,
			here: []string{"default/A.app"}, empty: []string{"env"}, want: true,
		},
		"explicit goes before env": {
			receipt: app, config: `{"default": {}, "env": {"appdir": "ROOT/env"}, "explicit": {"appdir": "~/Applications"}}`,
			here: []string{"env/A.app"}, empty: []string{"home/Applications"}, want: true,
		},
		"no app artifact":       {receipt: `{"uninstall_artifacts": [{"uninstall": [{"quit": "a"}]}, {"preflight": null}]}`, config: config},
		"an unreadable receipt": {receipt: `{`, config: config, empty: []string{"default"}},
		"an unreadable artifact": {
			receipt: `{"uninstall_artifacts": [{"app": ["A.app"]}, {"app": "B.app"}]}`, config: config,
			empty: []string{"default"},
		},
		"an unreadable config": {receipt: app, config: `{`, empty: []string{"default"}},
		"no config":            {receipt: app, empty: []string{"default"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", filepath.Join(root, "home"))
			mkdir := func(path string) {
				if err := os.MkdirAll(filepath.Join(root, path), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			// A copy an upgrade left, which decides nothing.
			mkdir("cask/1.0/A.app/Contents")
			mkdir("cask/.metadata")
			for file, text := range map[string]string{"INSTALL_RECEIPT.json": tc.receipt, "config.json": tc.config} {
				if text == "" {
					continue
				}
				text = strings.ReplaceAll(text, "ROOT", root)
				if err := os.WriteFile(filepath.Join(root, "cask/.metadata", file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range tc.here {
				mkdir(filepath.Join(path, "Contents"))
			}
			for _, path := range tc.empty {
				mkdir(path)
			}
			if got := appsGone(filepath.Join(root, "cask")); got != tc.want {
				t.Errorf("gone: %v, want %v", got, tc.want)
			}
		})
	}
}

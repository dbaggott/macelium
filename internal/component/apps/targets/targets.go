// Package targets reads the dotfile targets the apps of the state repo list,
// whose chezmoi items become the apps' own, and the files this Mac ignores.
package targets

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
)

// Target is a dotfile target an app lists in its targets file: the app,
// the line naming it and its path on this Mac.
type Target struct {
	App, Listed, Path string
}

// Read returns the dotfile targets the apps that have an adopt list, by
// path. A line is a path, from the home directory when it starts ~/ or is
// relative; blank lines and those starting # are left out.
func Read(env *component.Env) map[string]Target {
	out := map[string]Target{}
	if env.Apps == "" {
		return out
	}
	files, _ := filepath.Glob(filepath.Join(env.Apps, "*", "targets"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil || !paths.IsFile(f) {
			continue
		}
		app := filepath.Base(filepath.Dir(f))
		if !paths.IsFile(filepath.Join(env.Apps, app, "adopt")) {
			continue
		}
		for _, l := range strings.Split(string(data), "\n") {
			l = strings.TrimSpace(l)
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			path := l
			if rest, ok := strings.CutPrefix(l, "~/"); ok {
				path = filepath.Join(env.Home, rest)
			} else if !filepath.IsAbs(l) {
				path = filepath.Join(env.Home, l)
			}
			path = filepath.Clean(path)
			if _, taken := out[path]; !taken {
				out[path] = Target{App: app, Listed: l, Path: path}
			}
		}
	}
	return out
}

// IgnoredFiles returns the files this Mac ignores, by path: those recorded as
// files, and the targets recorded as an app's items.
func IgnoredFiles(env *component.Env) (map[string]bool, error) {
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	targets := Read(env)
	for _, r := range recorded {
		for _, path := range FilesOf(env, targets, r) {
			out[path] = true
		}
	}
	return out, nil
}

// FilesOf returns the files a record ignores, by path, targets being the apps'.
func FilesOf(env *component.Env, targets map[string]Target, r component.Ignored) []string {
	var files []string
	if rel, ok := ignored.DotfileOf(r); ok {
		files = append(files, filepath.Join(env.Home, rel))
	}
	for path, t := range targets {
		if ignored.AppItem(t.App, t.Listed).Key == r.Key {
			files = append(files, path)
		}
	}
	return files
}

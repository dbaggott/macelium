package mise

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/run"
)

// What mise loads and requests is read from mise, and requests are removed by
// it, so every format it has works alike. Each call runs from the home
// directory, since mise also loads the config files of the current directory
// and its parents.

// version is a version of a tool that mise's configs request.
type version struct {
	Version   string `json:"version"`
	Requested string `json:"requested_version"`
	Installed bool   `json:"installed"`
	Source    struct {
		Type string `json:"type"`
		Path string `json:"path"`
		// Key is the variable that requests it, in place of a file.
		Key string `json:"key"`
	} `json:"source"`
}

// request returns the request as its config writes it.
func (v version) request() string {
	if v.Requested != "" {
		return v.Requested
	}
	return v.Version
}

// file is a config file mise loads, and the tools it requests.
type file struct {
	Path  string   `json:"path"`
	Tools []string `json:"tools"`
	// shared is a file chezmoi keeps in line, which is the state repo's.
	shared bool
}

// readJSON runs mise with args, and any variables vars set, and reads the JSON
// it prints into v.
func readJSON(env *component.Env, v any, vars []string, args ...string) error {
	argv := append(slices.Clone(vars), "mise", "-C", env.Home)
	out, errs, status := run.Split("env", append(argv, args...)...)
	if status != 0 {
		return errors.New(run.Failure("mise "+strings.Join(args, " "), strings.TrimSpace(out+"\n"+errs), status))
	}
	if out == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(out), v); err != nil {
		return errors.New("mise " + strings.Join(args, " ") + ": " + err.Error())
	}
	return nil
}

// current returns the versions in effect of each tool.
func current(env *component.Env, vars ...string) (map[string][]version, error) {
	tools := map[string][]version{}
	err := readJSON(env, &tools, vars, "ls", "--current", "--json")
	return tools, err
}

// files returns the config files mise loads, the one that wins over the rest
// first.
func files(env *component.Env) ([]file, error) {
	var found []file
	if err := readJSON(env, &found, nil, "config", "ls", "--json"); err != nil || len(found) == 0 {
		return nil, err
	}
	managed, err := dotfiles.Managed(env)
	if err != nil {
		return nil, err
	}
	home, err := filepath.EvalSymlinks(env.Home)
	if err != nil {
		return nil, err
	}
	for i, f := range found {
		// mise can name the home directory by its real path.
		path := f.Path
		if rest, ok := strings.CutPrefix(path, home+"/"); ok {
			path = filepath.Join(env.Home, rest)
		}
		found[i].shared = slices.Contains(managed, path) && !dotfiles.Seeded(path)
	}
	return found, nil
}

// request is what one file, or variable, requests of a tool.
type request struct {
	versions []version
	shared   bool
}

func (r request) path() string { return r.versions[0].Source.Path }

// where names the file or variable.
func (r request) where() string {
	if r.path() == "" {
		return r.versions[0].Source.Key
	}
	return r.path()
}

// editable reports whether macelium can have mise remove r: mise edits no other
// tool's file, such as .nvmrc, and no variable, and this user may not be able to
// write the file, which doesn't matter for a shared one, edited at its source.
func (r request) editable() bool {
	const writable = 2
	switch r.versions[0].Source.Type {
	case "mise.toml", ".tool-versions":
		return r.shared || syscall.Access(r.path(), writable) == nil
	}
	return false
}

// stack is a tool's requests that resolve's question is about, which is all it
// shows and all it can remove: own are this Mac's, the one in effect first, then
// each that takes effect once those before it are gone, up to shared, the state
// repo's. When removing this Mac's can't put the state repo's in effect, own is
// only the one in effect, and shared is nil.
type stack struct {
	own    []request
	shared *request
}

// top returns the request in effect.
func (s stack) top() request {
	if len(s.own) > 0 {
		return s.own[0]
	}
	return *s.shared
}

// stacks returns the stack of each tool in effect, whose versions tools has, and
// the state repo's versions of every tool, those disable_tools turns off
// included. It has mise leave out one more of this Mac's own files at a time.
func stacks(env *component.Env, files []file, tools map[string][]version) (map[string]stack, map[string][]version, error) {
	isShared := func(path string) bool {
		return slices.ContainsFunc(files, func(f file) bool { return f.shared && f.Path == path })
	}
	found := map[string]stack{}
	add := func(tools map[string][]version) {
		for t, versions := range tools {
			s := found[t]
			if len(versions) == 0 || s.shared != nil {
				continue
			}
			r := request{versions, isShared(versions[0].Source.Path)}
			switch {
			case r.shared:
				s.shared = &r
			case len(s.own) == 0 || s.own[len(s.own)-1].where() != r.where():
				s.own = append(s.own, r)
			}
			found[t] = s
		}
	}
	add(tools)
	var out []string
	if already := os.Getenv("MISE_IGNORED_CONFIG_PATHS"); already != "" {
		out = append(out, already)
	}
	left := tools
	var err error
	for _, f := range files {
		if f.shared || len(f.Tools) == 0 {
			continue
		}
		out = append(out, f.Path)
		if left, err = current(env, "MISE_DISABLE_TOOLS=", "MISE_IGNORED_CONFIG_PATHS="+strings.Join(out, ":")); err != nil {
			return nil, nil, err
		}
		add(left)
	}
	for t, s := range found {
		if len(tools[t]) == 0 {
			delete(found, t)
			continue
		}
		stuck := slices.ContainsFunc(s.own, func(r request) bool { return !r.editable() })
		if len(s.own) > 0 && (s.shared == nil || stuck) {
			found[t] = stack{own: s.own[:1]}
		}
	}
	return found, left, nil
}

// unuse removes the requests for spec, a <tool> or <tool>@<request>, from the
// file at path, with any variables vars set, uninstalling nothing, and reports
// whether that changed it: mise only warns when it finds none.
func unuse(env *component.Env, path, spec string, vars ...string) (changed bool, err error) {
	before, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	argv := append(vars, "mise", "-C", env.Home, "unuse", "--no-prune", "--path", path, spec)
	if out, status := run.Capture(nil, "env", argv...); status != 0 {
		return false, errors.New(run.Failure("mise unuse "+spec, out, status))
	}
	after, err := os.ReadFile(path)
	return !bytes.Equal(before, after), err
}

// unuseSource is unuse for the source at path of the file target. mise tells a
// file's format from its name, which chezmoi changes, so it edits a copy under
// the target's name.
func unuseSource(env *component.Env, path, target, spec string) (changed bool, err error) {
	dir, err := os.MkdirTemp("", "macelium-mise-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // a leftover copy harms nothing
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	named := filepath.Join(dir, filepath.Base(target))
	if err := os.WriteFile(named, text, 0o600); err != nil {
		return false, err
	}
	// mise refuses a config with hooks, say, in a directory it doesn't trust.
	trusted := "MISE_TRUSTED_CONFIG_PATHS=" + dir
	if already := os.Getenv("MISE_TRUSTED_CONFIG_PATHS"); already != "" {
		trusted += ":" + already
	}
	if changed, err = unuse(env, named, spec, trusted); err != nil || !changed {
		return false, err
	}
	if text, err = os.ReadFile(named); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, text, info.Mode().Perm())
}

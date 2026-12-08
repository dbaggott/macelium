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

// sharedVersions returns the versions each tool would have without this Mac's
// own files among files: the state repo's, those of the tools disable_tools
// turns off included.
func sharedVersions(env *component.Env, files []file) (map[string][]version, error) {
	var own []string
	if already := os.Getenv("MISE_IGNORED_CONFIG_PATHS"); already != "" {
		own = append(own, already)
	}
	for _, f := range files {
		if !f.shared {
			own = append(own, f.Path)
		}
	}
	return current(env, "MISE_DISABLE_TOOLS=", "MISE_IGNORED_CONFIG_PATHS="+strings.Join(own, ":"))
}

// editable reports whether mise can edit the file at path, and this user can
// write it, which for a shared one, edited at its source, doesn't matter. The files it can are its own TOML ones and .tool-versions: any
// other is another tool's, such as .nvmrc.
func editable(path string, shared bool) bool {
	const writable = 2
	base := filepath.Base(path)
	own := base == ".tool-versions" || filepath.Ext(base) == ".toml" && base != "rust-toolchain.toml"
	return own && (shared || syscall.Access(path, writable) == nil)
}

// unuse removes the requests for spec, a <tool> or <tool>@<request>, from the
// file at path, with any variables vars set, uninstalling nothing, and reports whether that changed it: mise
// only warns when it finds none.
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

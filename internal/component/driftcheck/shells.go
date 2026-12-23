package driftcheck

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/paths"
)

// partsDir is the folder of the shells' parts, from the home directory.
const partsDir = ".local/state/macelium/shell"

// fishLoader is the file that loads fish's part, from the home directory. fish
// reads every file of its folder, and has no .local files.
const fishLoader = ".config/fish/conf.d/macelium.fish"

// shell is a shell whose new terminals print the drift message, through its
// part, which each of its startup files' .local files loads.
type shell struct {
	name string
	// inUse is whether this machine has a startup file of the shell's.
	inUse func(home string) bool
	// startup returns the startup files that load its part, none for fish.
	startup func(home string) []string
	// loads is the line that loads its part.
	loads string
}

// posixLoads returns the line that loads the part named name in a shell's
// syntax, which succeeds without the part.
func posixLoads(name string) string {
	part := "~/" + partsDir + "/" + name
	return "[ ! -r " + part + " ] || . " + part
}

var shells = []shell{
	{
		name:    "zsh",
		inUse:   func(home string) bool { return hasAny(home, ".zshrc") },
		startup: func(string) []string { return []string{".zshrc"} },
		loads:   posixLoads("drift.zsh"),
	},
	{
		name:  "bash",
		inUse: func(home string) bool { return hasAny(home, append([]string{".bashrc"}, bashLogin[:2]...)...) },
		startup: func(home string) []string {
			for _, rel := range bashLogin {
				if hasAny(home, rel) {
					return []string{".bashrc", rel}
				}
			}
			return []string{".bashrc", bashLogin[len(bashLogin)-1]}
		},
		// Other shells read ~/.profile.
		loads: `[ -z "${BASH_VERSION-}" ] || ` + posixLoads("drift.bash"),
	},
	{
		name: "fish",
		inUse: func(home string) bool {
			others, _ := filepath.Glob(filepath.Join(home, filepath.Dir(fishLoader), "*.fish"))
			return hasAny(home, ".config/fish/config.fish") || len(others) > 0
		},
		startup: func(string) []string { return nil },
		loads: `# Written by macelium: a new terminal says when this machine has drifted.
if test -r ~/` + partsDir + `/drift.fish
    source ~/` + partsDir + `/drift.fish
end`,
	},
}

// bashLogin are the files of which a login bash reads the first there. Being the
// last, ~/.profile hides none of the others when macelium creates it.
var bashLogin = []string{".bash_profile", ".bash_login", ".profile"}

func hasAny(home string, rels ...string) bool {
	return slices.ContainsFunc(rels, func(rel string) bool { return paths.Exists(filepath.Join(home, rel)) })
}

func (sh shell) partFile(home string) string {
	return filepath.Join(home, partsDir, "drift."+sh.name)
}

// part returns the text of the shell's part, as this macelium writes it.
func (c *Component) part(sh shell) string {
	text, err := parts.ReadFile("shell/drift." + sh.name)
	if err != nil {
		panic(err)
	}
	return c.places.fill(string(text))
}

// shellsHere returns the shells to print the message in: the login shell, and
// each this machine has a startup file of.
func (c *Component) shellsHere(home string) []shell {
	login := ""
	// Without it, those with a startup file still print.
	if path, err := c.loginShell(); err == nil {
		login = filepath.Base(path)
	}
	var here []shell
	for _, sh := range shells {
		if sh.name == login || sh.inUse(home) {
			here = append(here, sh)
		}
	}
	return here
}

// condition is how something of the drift check's that macelium writes is.
type condition int

const (
	installed condition = iota
	missing
	outdated
)

// textCondition returns the condition of a file macelium writes whole, as text.
func textCondition(path, text string) (condition, error) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return missing, nil
	case err != nil:
		return missing, err
	case string(data) != text:
		return outdated, nil
	}
	return installed, nil
}

// shellState is a shell's part, and its startup files.
type shellState struct {
	shell
	// text is what its part is to hold.
	text string
	part condition
	// lacking are the startup files whose .local file doesn't load the part, and
	// unloaded those that don't load their .local file.
	lacking, unloaded []dotfiles.Startup
	files             []dotfiles.Startup
}

// condition is how the message is in new shells, but for the startup files that
// only the state repo can be changed to have load it.
func (s shellState) condition() condition {
	for _, f := range s.unloaded {
		if !isStateRepos(f) {
			return missing
		}
	}
	if len(s.lacking) > 0 {
		return missing
	}
	return s.part
}

// isStateRepos reports whether what the startup file f, which this machine has,
// holds is the state repo's to say.
func isStateRepos(f dotfiles.Startup) bool { return f.Shared && f.Here }

func (c *Component) state(sh shell, env *component.Env) (shellState, error) {
	s := shellState{shell: sh, text: c.part(sh)}
	var err error
	if s.part, err = textCondition(sh.partFile(env.Home), s.text); err != nil {
		return s, err
	}
	rels := sh.startup(env.Home)
	if len(rels) == 0 {
		loader, err := textCondition(filepath.Join(env.Home, fishLoader), sh.loads+"\n")
		s.part = worse(s.part, loader)
		return s, err
	}
	for _, rel := range rels {
		f, err := dotfiles.ReadStartup(env, rel)
		if err != nil {
			return s, err
		}
		s.files = append(s.files, f)
		if !f.Loads {
			s.unloaded = append(s.unloaded, f)
		}
		text, err := component.ReadText(filepath.Join(env.Home, f.Local))
		if err != nil {
			return s, err
		}
		if !slices.Contains(strings.Split(text, "\n"), sh.loads) {
			s.lacking = append(s.lacking, f)
		}
	}
	return s, nil
}

// worse returns the condition of two things that are one to the user.
func worse(a, b condition) condition {
	if a == missing || b == missing {
		return missing
	}
	return max(a, b)
}

// install writes the shell's part, and has each startup file load it that this
// machine alone has a say in.
func (s shellState) install(rec *history.Record, env *component.Env) error {
	if err := paths.WriteAtomic(s.partFile(env.Home), []byte(s.text), 0o644); err != nil {
		return err
	}
	if len(s.files) == 0 {
		return writeOwn(rec, filepath.Join(env.Home, fishLoader), s.loads+"\n")
	}
	for _, f := range s.lacking {
		if err := dotfiles.AddToLocal(rec, env, f, s.loads); err != nil {
			return err
		}
	}
	for _, f := range s.unloaded {
		if isStateRepos(f) {
			continue
		}
		if err := dotfiles.LoadLocal(rec, env, f); err != nil {
			return err
		}
	}
	return nil
}

// writeOwn writes one of macelium's own files outside its folders, after rec
// saves a copy of what is there.
func writeOwn(rec *history.Record, path, text string) error {
	if err := rec.SaveFile(history.Change{Path: path, Effect: history.Replace, By: name, Why: history.Followed}); err != nil {
		return err
	}
	return paths.WriteAtomic(path, []byte(text), 0o644)
}

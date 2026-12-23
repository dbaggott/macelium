package dotfiles

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// OS is an OS a target or a line of a dotfile can be for, by its name.
type OS string

const (
	MacOS OS = "macOS"
	Linux OS = "Linux"
)

var thisOS = MacOS

// SetOS sets the OS whose targets this machine is given.
func SetOS(o OS) { thisOS = o }

// otherOS returns the OS this machine does not run.
func otherOS() OS { return notOS(thisOS) }

// notOS returns the OS that is not o.
func notOS(o OS) OS {
	if o == Linux {
		return MacOS
	}
	return Linux
}

// managedHere returns the targets, from the home directory, that chezmoi
// managed lists with filter, what it is to delete among them while that
// exists: those for this machine, and apart those left off it (osRules). It
// renders none. Every chezmoi call that renders, writes or runs targets is
// given its targets from here.
func managedHere(env *component.Env, filter ...string) (here, off []string, err error) {
	rules, err := readOSRules(env)
	if err != nil {
		return nil, nil, err
	}
	out, errs, status := chezmoi.Managed(filter...)
	if status != 0 {
		return nil, nil, errors.New(run.Failure(strings.Join(append([]string{"chezmoi managed"}, filter...), " "), errs, status))
	}
	for _, rel := range strings.Split(out, "\n") {
		switch {
		case rel == "":
		case rules.forOtherOS(rel):
			off = append(off, rel)
		default:
			here = append(here, rel)
		}
	}
	return here, off, nil
}

// inHome returns rels, paths from the home directory, as absolute paths.
func inHome(env *component.Env, rels []string) []string {
	targets := make([]string, len(rels))
	for i, rel := range rels {
		targets[i] = filepath.Join(env.Home, rel)
	}
	return targets
}

// otherOSText is what names a path or a program that only one OS has.
var otherOSText = map[OS][]string{
	MacOS: {"/opt/homebrew", "/Applications", "osxkeychain"},
	Linux: {"/home/linuxbrew"},
}

// Unsuited is what the state repo's version of a file has that looks wrong for
// this machine.
type Unsuited struct {
	// Lines are the lines that name something only the other OS, OS, has.
	OS    OS
	Lines []string
	// Loads are the lines that load something not installed here.
	Loads []Load
}

// Load is a line that loads the program Name.
type Load struct{ Name, Line string }

// Unsuited returns what looks wrong for this machine in the state repo's
// version of target, a file the last full Check found that this machine was
// never given, or false for nothing.
func (c *Component) Unsuited(target string) (Unsuited, bool) {
	u, ok := c.unsuited[target]
	return u, ok
}

// readUnsuited keeps what looks wrong for this machine in the state repo's
// version of target, rel from the home directory. gives returns the files the state repo gives this machine,
// from the home directory, and the folders it gives whole.
func (c *Component) readUnsuited(env *component.Env, target, rel string, gives func() []string) {
	out, _, status := chezmoi.Cat(target)
	if status != 0 || !isText(out) {
		return
	}
	if u := unsuited(env.Home, rel, shownText(out), gives); len(u.Lines)+len(u.Loads) > 0 {
		c.unsuited[target] = u
	}
}

// namesOnly reports whether line names something only o has.
func namesOnly(o OS, line string) bool {
	return slices.ContainsFunc(otherOSText[o], func(s string) bool { return strings.Contains(line, s) })
}

// linesFor returns the numbers of the lines of the file rel's text that name
// something only o has, in what is not known to run there alone (runsOn).
func linesFor(o OS, rel, text string) []int { return linesNaming(o, runsOn(o, rel, text)) }

// linesNaming returns the numbers of the lines of text that name something only
// o has.
func linesNaming(o OS, text string) []int {
	var numbers []int
	for i, line := range strings.Split(text, "\n") {
		if namesOnly(o, line) {
			numbers = append(numbers, i+1)
		}
	}
	return numbers
}

func unsuited(home, rel, text string, gives func() []string) Unsuited {
	u := Unsuited{OS: otherOS()}
	lines, numbers := strings.Split(text, "\n"), linesFor(u.OS, rel, text)
	for i, line := range strings.Split(runsOn(u.OS, rel, text), "\n") {
		shown := strings.TrimSpace(lines[i])
		if slices.Contains(numbers, i+1) {
			u.Lines = append(u.Lines, shown)
			continue
		}
		if name := loadsMissing(home, text, line, gives); name != "" {
			u.Loads = append(u.Loads, Load{Name: name, Line: shown})
		}
	}
	return u
}

var (
	loadsOhMyZsh = regexp.MustCompile(`^\s*(?:source|\.)\s+["']?(.*)/oh-my-zsh\.sh\b`)
	loadsP10k    = regexp.MustCompile(`^\s*(?:source|\.)\s+["']?(.*)/powerlevel10k\.zsh-theme\b`)
	themeIsP10k  = regexp.MustCompile(`^\s*(?:export\s+)?ZSH_THEME=["']?powerlevel10k/`)
	zshFolder    = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(ZSH|ZSH_CUSTOM)=["']?([^"'\s;#]+)`)
)

// What a line sources to load each program, in its folder.
const (
	omzFile  = "oh-my-zsh.sh"
	p10kFile = "powerlevel10k.zsh-theme"
)

// p10kFolders are where Powerlevel10k's installers put it, for a line whose
// path only a shell can work out, such as one from `brew --prefix`.
var p10kFolders = []string{
	"$HOME/powerlevel10k", "$HOME/.powerlevel10k", "$ZSH_CUSTOM/themes/powerlevel10k",
	"/opt/homebrew/share/powerlevel10k", "/usr/local/share/powerlevel10k", "/usr/share/zsh-theme-powerlevel10k",
}

// loadsMissing returns the program that line, one of the file text's, loads
// when the file it sources is neither here nor given by the state repo, or "",
// as for Oh My Zsh in a folder only a shell can work out. A line that first
// tests for the program loads nothing by itself.
func loadsMissing(home, text, line string, gives func() []string) string {
	vars := map[string]string{"HOME": home, "ZSH": filepath.Join(home, ".oh-my-zsh")}
	for _, m := range zshFolder.FindAllStringSubmatch(text, -1) {
		vars[m[1]], _ = expandPath(m[2], vars)
	}
	if _, ok := vars["ZSH_CUSTOM"]; !ok && vars["ZSH"] != "" {
		vars["ZSH_CUSTOM"] = filepath.Join(vars["ZSH"], "custom")
	}
	var name, file string
	var folders []string
	if m := loadsOhMyZsh.FindStringSubmatch(line); m != nil {
		name, file, folders = "Oh My Zsh", omzFile, m[1:]
	} else if m := loadsP10k.FindStringSubmatch(line); m != nil {
		name, file, folders = "Powerlevel10k", p10kFile, m[1:]
		if _, ok := expandPath(m[1], vars); !ok {
			folders = p10kFolders
		}
	} else if themeIsP10k.MatchString(line) {
		name, file, folders = "Powerlevel10k", p10kFile, []string{"$ZSH_CUSTOM/themes/powerlevel10k"}
	}
	known := false
	for _, word := range folders {
		folder, ok := expandPath(word, vars)
		if !ok {
			continue
		}
		known = true
		path := filepath.Join(folder, file)
		if _, err := os.Stat(path); err == nil {
			return ""
		}
		if rel, ok := strings.CutPrefix(path, home+"/"); ok && within(gives(), rel) {
			return ""
		}
	}
	if !known {
		return ""
	}
	return name
}

// expandPath returns the path a shell makes of word with the variables vars,
// and those of the environment, or false when it takes more than those.
func expandPath(word string, vars map[string]string) (string, bool) {
	if word == "~" || strings.HasPrefix(word, "~/") {
		word = "$HOME" + word[1:]
	}
	known := !strings.ContainsAny(word, "`(")
	path := os.Expand(word, func(name string) string {
		name, other, _ := strings.Cut(name, ":-")
		value, ok := vars[name]
		if !ok {
			value = os.Getenv(name)
		}
		if value == "" && other != "" {
			value, _ = expandPath(other, vars)
		}
		known = known && value != ""
		return value
	})
	if !known || !filepath.IsAbs(path) {
		return "", false
	}
	return filepath.Clean(path), true
}

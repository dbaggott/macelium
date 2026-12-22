package dotfiles

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/miseconfig"
)

// syntax is how a dotfile is written, which says what a line in it means once
// moved to another file.
type syntax int

const (
	shellSyntax syntax = iota
	gitconfigSyntax
)

// gitconfigPath is the file whose git name and email macelium keeps.
const gitconfigPath = ".gitconfig"

// app is an app whose files are offered for the state repo when it lacks them.
type app struct {
	name  string
	files []dotfile
}

// dotfile is a file, from the home directory, and its .local file, its
// companion, if it has one. os is the one OS it is for, or "" for any.
type dotfile struct {
	path  string
	local dotLocal
	os    OS
}

// dotLocal is the file, from the home directory, that holds this Mac's own
// lines of a dotfile. The dotfile ends with what loads it (loads), so that they
// come last. Both are in syntax.
type dotLocal struct {
	path   string
	syntax syntax
}

// lookedFor is the built-in part of the catalog: files that hold settings someone would want on every
// Mac, and neither credentials nor one Mac's state. testdata/sources.tsv says
// where each path was checked.
var lookedFor = []app{
	{"AeroSpace", only(MacOS, plain(".aerospace.toml", ".config/aerospace/aerospace.toml"))},
	{"Alacritty", plain(".config/alacritty/alacritty.toml", ".alacritty.toml")},
	{"Atuin", plain(".atuin/config.toml", ".config/atuin/config.toml")},
	{"Bash", []dotfile{
		{path: ".bashrc", local: dotLocal{".bashrc.local", shellSyntax}},
		{path: ".bash_profile", local: dotLocal{".bash_profile.local", shellSyntax}},
		{path: ".bash_login", local: dotLocal{".bash_login.local", shellSyntax}},
		{path: ".profile", local: dotLocal{".profile.local", shellSyntax}},
		{path: ".bash_logout", local: dotLocal{".bash_logout.local", shellSyntax}},
	}},
	{"bat", plain(".config/bat/config")},
	{"btop", plain(".config/btop/btop.conf")},
	{"Cargo", plain(".cargo/config.toml")},
	{"Claude Code", plain(".claude/CLAUDE.md", ".claude/keybindings.json")},
	{"Codex", plain(".codex/AGENTS.md")},
	{"Cursor", plain("Library/Application Support/Cursor/User/settings.json", "Library/Application Support/Cursor/User/keybindings.json")},
	{"direnv", plain(".config/direnv/direnv.toml", ".config/direnv/direnvrc")},
	{"dnbg plugins", plain(
		".config/dnbg-plugins/config.json",
		".config/dnbg-plugins/reviewer/config.json",
		".config/dnbg-plugins/author/config.json",
		".config/dnbg-plugins/orchestrator/config.json",
	)},
	{"EditorConfig", plain(".editorconfig")},
	{"espanso", plain("Library/Application Support/espanso/config/default.yml", "Library/Application Support/espanso/match/base.yml")},
	{"eza", plain("Library/Application Support/eza/theme.yml", ".config/eza/theme.yml")},
	{"fastfetch", plain(".config/fastfetch/config.jsonc")},
	{"fd", plain(".config/fd/ignore")},
	{"fish", plain(".config/fish/config.fish")},
	{"Gemini CLI", plain(".gemini/GEMINI.md", ".gemini/keybindings.json")},
	{"Ghostty", plain(
		".config/ghostty/config.ghostty", ".config/ghostty/config",
		"Library/Application Support/com.mitchellh.ghostty/config.ghostty", "Library/Application Support/com.mitchellh.ghostty/config",
	)},
	{"Git", append(
		[]dotfile{{path: gitconfigPath, local: dotLocal{".gitconfig.local", gitconfigSyntax}}},
		plain(".config/git/ignore", ".config/git/attributes")...,
	)},
	{"GitHub CLI", plain(".config/gh/config.yml")},
	{"Helix", plain(".config/helix/config.toml", ".config/helix/languages.toml")},
	{"herdr", plain(".config/herdr/config.toml")},
	{"Herdr app", plain(".config/herdr-app/keys.json", ".config/herdr-app/settings.json", ".config/herdr-app/programs.json")},
	{"IdeaVim", plain(".ideavimrc")},
	{"IRB", plain(".irbrc", ".config/irb/irbrc")},
	{"JankyBorders", only(MacOS, plain(".config/borders/bordersrc"))},
	{"Karabiner-Elements", only(MacOS, plain(".config/karabiner/karabiner.json"))},
	{"kitty", plain(".config/kitty/kitty.conf", ".config/kitty/current-theme.conf")},
	{"lazydocker", plain(
		"Library/Application Support/lazydocker/config.yml", "Library/Application Support/jesseduffield/lazydocker/config.yml",
		".config/lazydocker/config.yml", ".config/jesseduffield/lazydocker/config.yml",
	)},
	{"lazygit", plain("Library/Application Support/lazygit/config.yml", ".config/lazygit/config.yml")},
	{"LLDB", plain(".lldbinit")},
	{"lsd", plain(".config/lsd/config.yaml", ".config/lsd/colors.yaml", ".config/lsd/icons.yaml")},
	{"micro", plain(".config/micro/settings.json", ".config/micro/bindings.json")},
	{"mise", plain(".config/mise/config.toml")},
	{"nano", plain(".nanorc", ".config/nano/nanorc")},
	{"OpenCode", plain(".config/opencode/AGENTS.md", ".config/opencode/opencode.jsonc", ".config/opencode/opencode.json")},
	{"Powerlevel10k", plain(".p10k.zsh")},
	{"psql", plain(".psqlrc")},
	{"Readline", plain(".inputrc")},
	{"ripgrep", plain(".ripgreprc")},
	{"skhd", only(MacOS, plain(".config/skhd/skhdrc", ".skhdrc"))},
	{"SQLite", plain(".sqliterc", ".config/sqlite3/sqliterc")},
	{"SSH", plain(".ssh/config")},
	{"Starship", plain(".config/starship.toml")},
	{"Tig", plain(".tigrc")},
	{"tmux", plain(".tmux.conf", ".config/tmux/tmux.conf")},
	{"Vim", plain(".vimrc", ".vim/vimrc")},
	{"VS Code", plain("Library/Application Support/Code/User/settings.json", "Library/Application Support/Code/User/keybindings.json")},
	{"VSCodium", plain("Library/Application Support/VSCodium/User/settings.json", "Library/Application Support/VSCodium/User/keybindings.json")},
	{"WezTerm", plain(".wezterm.lua", ".config/wezterm/wezterm.lua")},
	{"yabai", only(MacOS, plain(".config/yabai/yabairc", ".yabairc"))},
	{"Yazi", plain(".config/yazi/yazi.toml", ".config/yazi/keymap.toml", ".config/yazi/theme.toml")},
	{"Zed", plain(".config/zed/keymap.json")},
	{"Zellij", plain(".config/zellij/config.kdl")},
	{"Zsh", []dotfile{
		{path: ".zshenv", local: dotLocal{".zshenv.local", shellSyntax}},
		{path: ".zprofile", local: dotLocal{".zprofile.local", shellSyntax}},
		{path: ".zshrc", local: dotLocal{".zshrc.local", shellSyntax}},
		{path: ".zlogin", local: dotLocal{".zlogin.local", shellSyntax}},
		{path: ".zlogout", local: dotLocal{".zlogout.local", shellSyntax}},
	}},
}

// plain returns files with no .local file.
func plain(paths ...string) []dotfile {
	files := make([]dotfile, len(paths))
	for i, path := range paths {
		files[i].path = path
	}
	return files
}

// only returns files as for one OS.
func only(o OS, files []dotfile) []dotfile {
	for i := range files {
		files[i].os = o
	}
	return files
}

// BuiltInApp is an app of the built-in catalog, with its files' paths from the
// home directory.
type BuiltInApp struct {
	Name  string
	Files []string
}

// configDirs are the apps whose config folder can be moved, each with what says
// where it is for the home folder home. lookedFor holds their files at the
// default folder.
var configDirs = map[string]func(home string) string{
	"mise": func(home string) string {
		dir, _ := miseconfig.Dir(home)
		return dir
	},
	"dnbg plugins": func(home string) string { return filepath.Join(xdgConfigHome(home), "dnbg-plugins") },
}

// xdgConfigHome returns XDG_CONFIG_HOME, or its default when it is unset or
// empty.
func xdgConfigHome(home string) string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(home, ".config")
}

// BuiltIn returns the built-in catalog, with the files of an app in configDirs
// in the folder it uses on this Mac, and left out where that folder is outside
// the home folder.
func BuiltIn() []BuiltInApp {
	home := os.Getenv("HOME")
	var apps []BuiltInApp
	for _, a := range lookedFor {
		b := BuiltInApp{Name: a.name}
		configDir := configDirs[a.name]
		for _, f := range a.files {
			rel := f.path
			if configDir != nil {
				var err error
				rel, err = filepath.Rel(home, filepath.Join(configDir(home), path.Base(f.path)))
				if err != nil || !filepath.IsLocal(rel) {
					continue
				}
			}
			b.Files = append(b.Files, filepath.ToSlash(rel))
		}
		if len(b.Files) > 0 {
			apps = append(apps, b)
		}
	}
	return apps
}

// IsBuiltIn reports whether the built-in catalog has the file rel.
func IsBuiltIn(rel string) bool {
	return slices.ContainsFunc(BuiltIn(), func(a BuiltInApp) bool { return slices.Contains(a.Files, rel) })
}

// localOf returns the .local file of the file rel, with no path when it has
// none.
func localOf(rel string) dotLocal {
	for _, a := range lookedFor {
		for _, f := range a.files {
			if f.path == rel {
				return f.local
			}
		}
	}
	return dotLocal{}
}

// shown returns the .local file as the operator sees it, or "" for none.
func (l dotLocal) shown() string {
	if l.path == "" {
		return ""
	}
	return path.Join("~", l.path)
}

// Companions returns every .local file, from the home directory.
func Companions() []string {
	var rels []string
	for _, a := range lookedFor {
		for _, f := range a.files {
			if f.local.path != "" {
				rels = append(rels, f.local.path)
			}
		}
	}
	return rels
}

// LocalFiles returns every .local file, as the operator sees it.
func LocalFiles() []string {
	shown := Companions()
	for i, rel := range shown {
		shown[i] = path.Join("~", rel)
	}
	return shown
}

// loads returns what loads the .local file. In a shell's syntax it is a line
// any POSIX shell can read, which succeeds without the file, so a script with
// set -e can source the dotfile.
func (l dotLocal) loads() string {
	if l.syntax == gitconfigSyntax {
		return "[include]\n\tpath = ~/" + l.path
	}
	return "[ ! -r ~/" + l.path + " ] || . ~/" + l.path
}

// loader names what loads the .local file.
func (l dotLocal) loader() string {
	if l.syntax == gitconfigSyntax {
		return "a section"
	}
	return "a line"
}

// loadedBy returns a dotfile's content with what loads its .local file at its
// end, when it has one and does not already.
func (l dotLocal) loadedBy(content string) string {
	content = strings.TrimRight(content, "\n")
	var nonBlank []string
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) != "" {
			nonBlank = append(nonBlank, line)
		}
	}
	loads := l.loads()
	n := len(strings.Split(loads, "\n"))
	if l.path == "" || strings.Join(nonBlank[max(0, len(nonBlank)-n):], "\n") == loads {
		return content
	}
	if l.syntax == gitconfigSyntax {
		content += "\n"
	}
	return content + "\n" + loads
}

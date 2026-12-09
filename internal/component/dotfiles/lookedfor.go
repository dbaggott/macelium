package dotfiles

import (
	"path"
	"slices"
	"strings"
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

// dotfile is a file, from the home directory, and its .local file, if it has
// one.
type dotfile struct {
	path  string
	local dotLocal
}

// dotLocal is the file, from the home directory, that holds this Mac's own
// lines of a dotfile. The dotfile ends with loads, which loads it, so that they
// come last. Both are in syntax.
type dotLocal struct {
	path, loads string
	syntax      syntax
}

// lookedFor is the built-in part of the catalog: files that hold settings someone would want on every
// Mac, and neither credentials nor one Mac's state. testdata/sources.tsv says
// where each path was checked.
var lookedFor = []app{
	{"Zsh", []dotfile{startup(".zshenv"), startup(".zprofile"), startup(".zshrc"), startup(".zlogin"), startup(".zlogout")}},
	{"Bash", []dotfile{startup(".bashrc"), startup(".bash_profile"), startup(".bash_login"), startup(".profile"), startup(".bash_logout")}},
	{"Readline", plain(".inputrc")},
	{"fish", plain(".config/fish/config.fish")},
	{"Git", append(
		[]dotfile{{gitconfigPath, dotLocal{".gitconfig.local", "[include]\n\tpath = ~/.gitconfig.local", gitconfigSyntax}}},
		plain(".config/git/ignore", ".config/git/attributes")...,
	)},
	{"Tig", plain(".tigrc")},
	{"lazygit", plain("Library/Application Support/lazygit/config.yml", ".config/lazygit/config.yml")},
	{"SSH", plain(".ssh/config")},
	{"Ghostty", plain(
		".config/ghostty/config.ghostty", ".config/ghostty/config",
		"Library/Application Support/com.mitchellh.ghostty/config.ghostty", "Library/Application Support/com.mitchellh.ghostty/config",
	)},
	{"kitty", plain(".config/kitty/kitty.conf", ".config/kitty/current-theme.conf")},
	{"Alacritty", plain(".config/alacritty/alacritty.toml", ".alacritty.toml")},
	{"WezTerm", plain(".wezterm.lua", ".config/wezterm/wezterm.lua")},
	{"tmux", plain(".tmux.conf", ".config/tmux/tmux.conf")},
	{"Zellij", plain(".config/zellij/config.kdl")},
	{"Starship", plain(".config/starship.toml")},
	{"Powerlevel10k", plain(".p10k.zsh")},
	{"Atuin", plain(".atuin/config.toml", ".config/atuin/config.toml")},
	{"mise", plain(".config/mise/config.toml")},
	{"direnv", plain(".config/direnv/direnv.toml", ".config/direnv/direnvrc")},
	{"btop", plain(".config/btop/btop.conf")},
	{"bat", plain(".config/bat/config")},
	{"fd", plain(".config/fd/ignore")},
	{"ripgrep", plain(".ripgreprc")},
	{"eza", plain("Library/Application Support/eza/theme.yml", ".config/eza/theme.yml")},
	{"lsd", plain(".config/lsd/config.yaml", ".config/lsd/colors.yaml", ".config/lsd/icons.yaml")},
	{"Yazi", plain(".config/yazi/yazi.toml", ".config/yazi/keymap.toml", ".config/yazi/theme.toml")},
	{"fastfetch", plain(".config/fastfetch/config.jsonc")},
	{"k9s", plain(
		"Library/Application Support/k9s/aliases.yaml", "Library/Application Support/k9s/hotkeys.yaml",
		"Library/Application Support/k9s/plugins.yaml", "Library/Application Support/k9s/views.yaml",
		".config/k9s/aliases.yaml", ".config/k9s/hotkeys.yaml", ".config/k9s/plugins.yaml", ".config/k9s/views.yaml",
	)},
	{"Vim", plain(".vimrc", ".vim/vimrc")},
	{"nano", plain(".nanorc", ".config/nano/nanorc")},
	{"Helix", plain(".config/helix/config.toml", ".config/helix/languages.toml")},
	{"micro", plain(".config/micro/settings.json", ".config/micro/bindings.json")},
	{"EditorConfig", plain(".editorconfig")},
	{"IdeaVim", plain(".ideavimrc")},
	{"VS Code", plain("Library/Application Support/Code/User/settings.json", "Library/Application Support/Code/User/keybindings.json")},
	{"VSCodium", plain("Library/Application Support/VSCodium/User/settings.json", "Library/Application Support/VSCodium/User/keybindings.json")},
	{"Cursor", plain("Library/Application Support/Cursor/User/settings.json", "Library/Application Support/Cursor/User/keybindings.json")},
	{"Zed", plain(".config/zed/keymap.json")},
	{"Claude Code", plain(".claude/CLAUDE.md", ".claude/keybindings.json")},
	{"Codex", plain(".codex/AGENTS.md")},
	{"Gemini CLI", plain(".gemini/GEMINI.md", ".gemini/keybindings.json")},
	{"OpenCode", plain(".config/opencode/AGENTS.md")},
	{"AeroSpace", plain(".aerospace.toml", ".config/aerospace/aerospace.toml")},
	{"yabai", plain(".config/yabai/yabairc", ".yabairc")},
	{"skhd", plain(".config/skhd/skhdrc", ".skhdrc")},
	{"JankyBorders", plain(".config/borders/bordersrc")},
	{"Karabiner-Elements", plain(".config/karabiner/karabiner.json")},
	{"espanso", plain("Library/Application Support/espanso/config/default.yml", "Library/Application Support/espanso/match/base.yml")},
	{"Cargo", plain(".cargo/config.toml")},
	{"SQLite", plain(".sqliterc", ".config/sqlite3/sqliterc")},
	{"psql", plain(".psqlrc")},
	{"IRB", plain(".irbrc", ".config/irb/irbrc")},
	{"LLDB", plain(".lldbinit")},
}

// startup returns a startup file of zsh or bash, with its .local file. Any POSIX
// shell can read the line that loads it, which succeeds without one, so a script
// with set -e can source the startup file.
func startup(path string) dotfile {
	local := path + ".local"
	return dotfile{path, dotLocal{local, "[ ! -r ~/" + local + " ] || . ~/" + local, shellSyntax}}
}

// plain returns files with no .local file.
func plain(paths ...string) []dotfile {
	files := make([]dotfile, len(paths))
	for i, path := range paths {
		files[i].path = path
	}
	return files
}

// BuiltInApp is an app of the built-in catalog, with its files' paths from the
// home directory.
type BuiltInApp struct {
	Name  string
	Files []string
}

// BuiltIn returns the built-in catalog.
func BuiltIn() []BuiltInApp {
	apps := make([]BuiltInApp, len(lookedFor))
	for i, a := range lookedFor {
		apps[i].Name = a.name
		for _, f := range a.files {
			apps[i].Files = append(apps[i].Files, f.path)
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

// LocalFiles returns every .local file, as the operator sees it.
func LocalFiles() []string {
	var shown []string
	for _, a := range lookedFor {
		for _, f := range a.files {
			if f.local.path != "" {
				shown = append(shown, f.local.shown())
			}
		}
	}
	return shown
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
	n := len(strings.Split(l.loads, "\n"))
	if l.path == "" || strings.Join(nonBlank[max(0, len(nonBlank)-n):], "\n") == l.loads {
		return content
	}
	if l.syntax == gitconfigSyntax {
		content += "\n"
	}
	return content + "\n" + l.loads
}

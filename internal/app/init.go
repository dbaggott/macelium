package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// askValue asks on the terminal, again while the reply and the default are
// both empty, and returns the reply, or the default for an empty one.
// End-of-file on an empty reply gives the default, and fails when there is
// none; after a partly typed reply, it fails.
func askValue(question, def string) (string, bool) {
	for {
		answer, ok := term.Prompt(ui.Prompt(question, def))
		if !ok {
			term.WriteTTY("\n")
			if answer != "" || def == "" {
				return "", false
			}
			answer = def
		}
		if answer == "" {
			answer = def
		}
		if answer != "" {
			return answer, true
		}
	}
}

// choosePackages lists this Mac's Homebrew packages, dump's, and asks which
// to share, in the state repo's Brewfile, and which to keep on this Mac
// only. With none but macelium, which is always shared, it asks nothing. ok
// is false with no answer.
func (s *Session) choosePackages(dump *brew.Dump) (shared []bool, ok bool) {
	packages := dump.Packages
	shared = make([]bool, len(packages))
	n := 0
	for i, p := range packages {
		if shared[i] = !p.Local; shared[i] {
			n++
		}
	}
	if !slices.ContainsFunc(packages, func(p brew.Package) bool { return !p.Own }) {
		return shared, true
	}

	s.ui().Rule(fmt.Sprintf("Homebrew packages (%d)", len(packages)))
	rows := make([]packageRow, len(packages))
	for i, p := range packages {
		rows[i] = packageRow{p.Kind, []string{packageName(s.ui(), p.Kind, p.Name)}}
		if p.Local {
			rows[i].cells = append(rows[i].cells, s.ui().Paint("(this Mac only)", ui.Dim))
		}
	}
	s.printByKind(rows)
	i, ok := s.pick(term.Menu{Choices: []term.Choice{
		s.choice(fmt.Sprintf("Capture all %d into %s", n, s.stateRepoName()), 'm'),
		decideEach,
	}})
	if !ok || i == 0 {
		return shared, ok
	}

	cells := make([][]string, len(packages))
	locked, unchecked := make([]bool, len(packages)), make([]bool, len(packages))
	for i, p := range packages {
		cells[i] = []string{packageName(ui.Printer{}, p.Kind, p.Name), ""}
		if locked[i], unchecked[i] = p.Own, p.Local; p.Own {
			cells[i][1] = "(always shared)"
		}
	}
	return s.check(term.Checklist{
		Question: "Checked: " + s.stateRepoName() + ". Unchecked: this Mac only.",
		Items:    checklistColumns(cells), Locked: locked, Unchecked: unchecked,
	})
}

// runStdout runs a command whose errors go to the terminal, and returns its
// output without trailing newlines and its exit status.
func runStdout(name string, args ...string) (string, int) {
	cmd := run.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\n"), run.Status(err)
}

// offerCapture shows a file under the home directory, says whether it looks
// to hold secrets, and asks whether to capture it into a repo of the
// visibility given, saying so when it is public. The lines that look like
// secrets and can be moved it offers to move to local, the file's .local
// file, or "" when it has none; with any that can't, it defaults to no. It
// returns the file as it goes into the state repo, and the lines moved.
func (s *Session) offerCapture(rel, local, visibility string) (kept, moved string, ok bool) {
	gitconfig := rel == ".gitconfig"
	kept = dotfiles.ReadTrimmed(filepath.Join(s.home, rel))
	content := kept
	p := s.ui()
	p.Rule("~/" + rel)
	p.Text(kept, ui.Mac, 0)

	movable, fixed, err := dotfiles.FindSecrets(gitconfig, kept)
	if local == "" {
		movable, fixed = nil, slices.Sorted(slices.Values(append(movable, fixed...)))
	}
	lines := ""
	if len(movable) > 0 {
		lines = dotfiles.SplitLines(false, movable, gitconfig, kept)
		p.Warn("These lines look like secrets. If you capture this file, you can move them to")
		s.println("~/" + local + ", which stays on this Mac:")
		s.println(component.Indent(lines))
	}
	if len(fixed) > 0 {
		p.Warn("These lines look like secrets, and macelium can't move them safely. Take them out")
		s.println("of the file yourself before you capture it:")
		s.println(component.Indent(dotfiles.SplitLines(false, fixed, gitconfig, kept)))
	}
	if len(movable)+len(fixed) > 0 {
		s.println("Secrets are better kept in a password manager or the Keychain, read by the command that needs them.")
	} else if err == nil {
		p.Done("No secrets found in ~/" + rel + ".")
	}
	if err != nil {
		p.Note("gitleaks could not scan ~/" + rel + " now; it is scanned again before anything is committed.")
	}

	question := "Capture ~/" + rel + "?"
	if visibility == "PUBLIC" {
		question = "Capture ~/" + rel + " into your public state repo? Anyone can read it."
	}
	if s.confirm(question, len(fixed) == 0) != 0 {
		return "", "", false
	}
	if s.capturedFiles == nil {
		s.capturedFiles = map[string]string{}
	}
	s.capturedFiles[rel] = content
	if len(movable) > 0 &&
		s.confirm("Move the lines that look like secrets to ~/"+local+", kept on this Mac only and out of the state repo?", true) == 0 {
		return dotfiles.SplitLines(true, movable, gitconfig, kept), lines, true
	}
	return kept, "", true
}

// defaultAuthor returns the name and email to offer: git's, or else the
// account the default forge is signed in to's.
func defaultAuthor() (name, email string) {
	name, _ = run.Output("git", "config", "--global", "--includes", "user.name")
	email, _ = run.Output("git", "config", "--global", "--includes", "user.email")
	if name != "" && email != "" {
		return
	}
	accountName, accountEmail, err := forge.Default().Account()
	if err != nil {
		return
	}
	if name == "" {
		name = accountName
	}
	if email == "" {
		email = accountEmail
	}
	return
}

// capture captures this Mac into a new state repo at path, a git repo with
// nothing committed and no remote, and returns the name and email it asked
// for. visibility is the repo's, as staterepo.Review has it, and
// s.repoName its name.
func (s *Session) capture(visibility, path string) (string, string, bool) {
	if !s.refuseForeignChezmoi() {
		return "", "", false
	}
	if (paths.Exists(path) && !paths.IsDir(path)) || (paths.IsDir(path) && !paths.EmptyDir(path)) {
		s.printError(path + " exists and is not empty: name a new or empty directory")
		return "", "", false
	}

	defaultName, defaultEmail := defaultAuthor()
	s.println("Your git identity, for the git config on every Mac you set up and for macelium's")
	s.println("commits to your state repo.")
	name, ok := askValue("Git name", defaultName)
	var email string
	if ok {
		email, ok = askValue("Git email", defaultEmail)
	}
	if !ok {
		s.printError("no answer, so nothing was written")
		return "", "", false
	}

	s.ui().Step("Listing your Homebrew packages")
	dumped, status := runStdout("brew", "bundle", "dump", "--formula", "--cask", "--tap", "--file=-")
	if status != 0 {
		s.printError("brew bundle dump failed, so nothing was written")
		return "", "", false
	}
	localPath := brew.LocalBrewfile(s.home)
	oldLocal, err := component.ReadText(localPath)
	if err != nil {
		s.printError("reading " + localPath + " failed, so nothing was written: " + err.Error())
		return "", "", false
	}
	dump := brew.ParseDump(dumped, oldLocal)
	shared, ok := s.choosePackages(dump)
	if !ok {
		s.printError("no answer, so nothing was written")
		return "", "", false
	}
	brewfile, newLocal, added := dump.Split(shared)

	var gitconfig, zshrc, mise, gitconfigMoved, zshrcMoved string
	if paths.IsFile(filepath.Join(s.home, ".gitconfig")) {
		if kept, moved, ok := s.offerCapture(".gitconfig", ".gitconfig.local", visibility); ok {
			gitconfig, gitconfigMoved = dotfiles.GitconfigTemplate(kept), moved
		}
	}
	if paths.IsFile(filepath.Join(s.home, ".zshrc")) {
		if kept, moved, ok := s.offerCapture(".zshrc", ".zshrc.local", visibility); ok {
			zshrc, zshrcMoved = dotfiles.LoadingZshrcLocal(kept), moved
		}
	}
	if paths.IsFile(filepath.Join(s.home, ".config/mise/config.toml")) {
		mise, _, _ = s.offerCapture(".config/mise/config.toml", "", visibility)
		if mise == "" {
			delete(s.capturedFiles, ".config/mise/config.toml")
		}
	}

	home := filepath.Join(path, "home")
	files := []struct{ path, content string }{
		{filepath.Join(path, "macelium.conf"), fmt.Sprintf("# The manifest: https://github.com/dbaggott/macelium#configuration-reference\ncontract %d\n", KnownContract)},
		{filepath.Join(path, ".chezmoiroot"), "home\n"},
		{filepath.Join(path, "Brewfile"), brewfile},
		{filepath.Join(path, "macos.sh"), "# The macOS settings every machine has, a declaration a line:\n# https://github.com/dbaggott/macelium#configuration-reference\n"},
		{filepath.Join(home, ".chezmoi.toml.tmpl"), "{{- /* macelium finds the state repo through chezmoi source-path, so the\n       config names this checkout as chezmoi's source. */ -}}\nsourceDir = {{ .chezmoi.workingTree | quote }}\n"},
		{filepath.Join(home, ".chezmoidata.toml"), "# Values every machine shares, which templates read as {{ .git_name }}\n# and {{ .git_email }}. One machine's differences go in ~/.gitconfig.local and\n# ~/.zshrc.local, never here.\ngit_name = " + settings.Quote(name) + "\ngit_email = " + settings.Quote(email) + "\n"},
	}
	if gitconfig != "" {
		files = append(files, struct{ path, content string }{filepath.Join(home, dotfiles.SourceName(s.home, ".gitconfig")+".tmpl"), gitconfig + "\n"})
	}
	if zshrc != "" {
		files = append(files, struct{ path, content string }{filepath.Join(home, dotfiles.SourceName(s.home, ".zshrc")), zshrc + "\n"})
	}
	if mise != "" {
		files = append(files, struct{ path, content string }{filepath.Join(home, dotfiles.SourceName(s.home, ".config/mise/config.toml")), mise + "\n"})
	}
	written := os.MkdirAll(home, 0o755) == nil
	for _, f := range files {
		if !written {
			break
		}
		written = os.MkdirAll(filepath.Dir(f.path), 0o755) == nil && os.WriteFile(f.path, []byte(f.content), 0o644) == nil
	}
	if !written || s.interactive("git", "init", "-q", "-b", "main", path) != 0 {
		s.printError("writing " + path + " failed: remove it and run macelium setup again")
		return "", "", false
	}
	if newLocal != oldLocal {
		if err := component.WriteOverlay(localPath, newLocal); err != nil {
			s.printError("writing " + localPath + " failed: remove " + path + " and run macelium setup again: " + err.Error())
			return "", "", false
		}
	}
	if added {
		s.println("Listed the packages for this Mac only in ~/.config/macelium/Brewfile.local.")
	}
	_, err = dotfiles.SaveLocal(filepath.Join(s.home, ".gitconfig.local"), gitconfigMoved, "")
	if err == nil {
		_, err = dotfiles.SaveLocal(filepath.Join(s.home, ".zshrc.local"), zshrcMoved, "")
	}
	if err != nil {
		s.printError("moving the secrets to the .local files failed; they stay in ~/.gitconfig and ~/.zshrc, and out of the state repo")
		return "", "", false
	}
	if gitconfigMoved != "" {
		s.println("Moved lines that look like secrets to ~/.gitconfig.local.")
	}
	if zshrcMoved != "" {
		s.println("Moved lines that look like secrets to ~/.zshrc.local.")
	}
	return name, email, true
}

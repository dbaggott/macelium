package app

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// The line a captured ~/.zshrc ends with, and the section a captured
// ~/.gitconfig ends with, so that each machine's own differences load last.
const (
	zshrcLocalLine        = "[[ -r ~/.zshrc.local ]] && source ~/.zshrc.local"
	gitconfigLocalSection = "[include]\n\tpath = ~/.gitconfig.local"
)

var (
	tokenRe       = regexp.MustCompile(`(^|[^[:alnum:]_])(ghp_|github_pat_|sk-|AKIA|xox)|://[^/@[:space:]]+:[^/@[:space:]]+@`)
	secretExport  = regexp.MustCompile(`^[[:space:]]*export[[:space:]]+[[:alnum:]_]*(TOKEN|SECRET|KEY|PASSWORD)[[:alnum:]_]*=`)
	extraHeader   = regexp.MustCompile(`(?i)^[[:space:]]*extraheader[[:space:]]*=`)
	sectionHeader = regexp.MustCompile(`^[[:space:]]*\[`)
	userHeader    = regexp.MustCompile(`^[[:space:]]*\[user\][[:space:]]*$`)
	nameKey       = regexp.MustCompile(`^[[:space:]]*name[[:space:]]*=`)
	emailKey      = regexp.MustCompile(`^[[:space:]]*email[[:space:]]*=`)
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
		s.choice(fmt.Sprintf("Capture all %d into %s", n, s.stateRepoName()), component.AdoptAll, false),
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
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\n"), run.Status(err)
}

// secretLines returns the numbers of the lines of a zshrc or a gitconfig
// that look like secrets: in either, a value starting with a known token
// prefix, or a URL with credentials; in a zshrc, an export of a name that
// holds TOKEN, SECRET, KEY or PASSWORD; in a gitconfig, an extraHeader.
func secretLines(gitconfig bool, content string) []int {
	var numbers []int
	for i, line := range strings.Split(content, "\n") {
		if tokenRe.MatchString(line) || (!gitconfig && secretExport.MatchString(line)) || (gitconfig && extraHeader.MatchString(line)) {
			numbers = append(numbers, i+1)
		}
	}
	return numbers
}

// splitLines returns the content without the lines numbered, or those lines
// alone. In a gitconfig, a moved line comes with its section's header, and
// a moved header takes its whole section with it.
func splitLines(kept bool, numbers []int, gitconfig bool, content string) string {
	move := map[int]bool{}
	for _, n := range numbers {
		move[n] = true
	}
	var out []string
	header, shown, whole := "", false, false
	for i, line := range strings.Split(content, "\n") {
		n := i + 1
		isHeader := gitconfig && sectionHeader.MatchString(line)
		if isHeader {
			header, shown, whole = line, false, move[n]
		}
		moving := move[n] || (gitconfig && whole)
		if kept {
			if !moving {
				out = append(out, line)
			}
			continue
		}
		if !moving {
			continue
		}
		if gitconfig && !isHeader && header != "" && !shown {
			out = append(out, header)
		}
		out = append(out, line)
		shown = true
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// gitconfigTemplate returns a gitconfig as a chezmoi template: its [user]
// name and email read the state repo's values, any {{ in it stays literal,
// and it ends with the section that includes ~/.gitconfig.local, unless it
// already does.
func gitconfigTemplate(content string) string {
	var out []string
	user := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.ReplaceAll(line, "{{", `{{ "{{" }}`)
		lower := strings.ToLower(line)
		switch {
		case sectionHeader.MatchString(line):
			user = userHeader.MatchString(lower)
			out = append(out, line)
		case user && nameKey.MatchString(lower):
			out = append(out, line[:len(nameKey.FindString(lower))]+" {{ .git_name }}")
		case user && emailKey.MatchString(lower):
			out = append(out, line[:len(emailKey.FindString(lower))]+" {{ .git_email }}")
		default:
			out = append(out, line)
		}
	}
	template := strings.TrimRight(strings.Join(out, "\n"), "\n")
	var nonBlank []string
	for _, l := range strings.Split(template, "\n") {
		if strings.TrimSpace(l) != "" {
			nonBlank = append(nonBlank, l)
		}
	}
	if len(nonBlank) >= 2 && strings.Join(nonBlank[len(nonBlank)-2:], "\n") == gitconfigLocalSection {
		return template
	}
	return template + "\n\n" + gitconfigLocalSection
}

// readTrimmed returns a file's content without its trailing newlines.
func readTrimmed(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimRight(string(data), "\n")
}

// offerCapture shows a file under the home directory, says whether it looks
// to hold secrets, and asks whether to capture it into a repo of the
// visibility given, saying so when it is public. The lines that look like
// secrets and can be moved it offers to move to local, the file's .local
// file, or "" when it has none; with any that can't, it defaults to no. It
// returns the file as it goes into the state repo, and the lines moved.
func (s *Session) offerCapture(rel, local, visibility string) (kept, moved string, ok bool) {
	gitconfig := rel == ".gitconfig"
	kept = readTrimmed(filepath.Join(s.home, rel))
	content := kept
	p := s.ui()
	p.Rule("~/" + rel)
	p.Text(kept, ui.Mac, 0)

	movable, fixed, err := findSecrets(gitconfig, kept)
	if local == "" {
		movable, fixed = nil, slices.Sorted(slices.Values(append(movable, fixed...)))
	}
	lines := ""
	if len(movable) > 0 {
		lines = splitLines(false, movable, gitconfig, kept)
		p.Warn("These lines look like secrets. If you capture this file, you can move them to")
		s.println("~/" + local + ", which stays on this Mac:")
		s.println(component.Indent(lines))
	}
	if len(fixed) > 0 {
		p.Warn("These lines look like secrets, and macelium can't move them safely. Take them out")
		s.println("of the file yourself before you capture it:")
		s.println(component.Indent(splitLines(false, fixed, gitconfig, kept)))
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
		return splitLines(true, movable, gitconfig, kept), lines, true
	}
	return kept, "", true
}

// A line that stands on its own in a zshrc, when it closes what it opens and
// nothing continues it: an unindented assignment, export or alias, or a
// comment. An indented one may be all a function or an if holds.
var zshrcStatement = regexp.MustCompile(`^(export[ \t]+|alias[ \t]+)?[[:alnum:]_.-]+=|^[ \t]*#`)

// standsAlone reports whether line n of a zshrc or a gitconfig can be moved
// to another file without breaking either.
func standsAlone(gitconfig bool, lines []string, n int) bool {
	line := lines[n-1]
	if continues(gitconfig, line) || (n > 1 && continues(gitconfig, lines[n-2])) {
		return false
	}
	return gitconfig || (zshrcStatement.MatchString(line) && closed(line))
}

// continues reports whether the line after this one in a zshrc or a
// gitconfig goes on with it.
func continues(gitconfig bool, line string) bool {
	if strings.HasSuffix(line, `\`) {
		return true
	}
	line = strings.TrimRight(line, " \t")
	return !gitconfig && (strings.HasSuffix(line, "|") || strings.HasSuffix(line, "&&"))
}

// closed reports whether a zshrc line closes every quote, substitution,
// array and block it opens, and starts no heredoc. It counts characters
// without parsing them, so it also refuses a line with a quoted "(".
func closed(line string) bool {
	for _, quote := range []string{`"`, "'", "`"} {
		if strings.Count(line, quote)%2 != 0 {
			return false
		}
	}
	return strings.Count(line, "(") == strings.Count(line, ")") &&
		strings.Count(line, "{") == strings.Count(line, "}") && !strings.Contains(line, "<<")
}

// findSecrets returns the numbers of the lines that look like secrets, to
// secretLines or to gitleaks, those that can be moved to another file apart
// from those that can't, such as a key that spans lines. When gitleaks
// fails, it returns why, with what secretLines found.
func findSecrets(gitconfig bool, content string) (movable, fixed []int, err error) {
	found, err := staterepo.ScanText(content)
	// Each suspect line, and whether a finding that spans lines covers it.
	suspect := map[int]bool{}
	for _, n := range secretLines(gitconfig, content) {
		suspect[n] = false
	}
	for _, f := range found {
		for n := f.First; n <= f.Last; n++ {
			suspect[n] = suspect[n] || f.Last > f.First
		}
	}
	lines := strings.Split(content, "\n")
	for _, n := range slices.Sorted(maps.Keys(suspect)) {
		switch {
		case n < 1 || n > len(lines):
		case !suspect[n] && standsAlone(gitconfig, lines, n):
			movable = append(movable, n)
		default:
			fixed = append(fixed, n)
		}
	}
	return movable, fixed, err
}

// appendLocal appends lines to a .local file, leaving it mode 0600, since
// they look like secrets.
func appendLocal(path, lines string) bool {
	if lines == "" {
		return true
	}
	old := syscall.Umask(0o077)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	syscall.Umask(old)
	if err != nil {
		return false
	}
	_, err = f.WriteString(lines + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err == nil && os.Chmod(path, 0o600) == nil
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

// sourceName returns the path in chezmoi's source of a file under the home
// directory, marking private the file, and each directory it is in, that
// only its owner can read here, as chezmoi add does.
func (s *Session) sourceName(rel string) string {
	var names []string
	path := s.home
	for _, name := range strings.Split(rel, "/") {
		path = filepath.Join(path, name)
		if rest, dotted := strings.CutPrefix(name, "."); dotted {
			name = "dot_" + rest
		}
		if info, err := os.Stat(path); err == nil && ownerOnly(info) {
			name = "private_" + name
		}
		names = append(names, name)
	}
	return filepath.Join(names...)
}

// ownerOnly reports whether a file or directory gives no one but its owner
// any access.
func ownerOnly(info os.FileInfo) bool { return info.Mode().Perm()&0o077 == 0 }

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
			gitconfig, gitconfigMoved = gitconfigTemplate(kept), moved
		}
	}
	if paths.IsFile(filepath.Join(s.home, ".zshrc")) {
		if kept, moved, ok := s.offerCapture(".zshrc", ".zshrc.local", visibility); ok {
			zshrc, zshrcMoved = kept, moved
			lastLine := ""
			for _, l := range strings.Split(zshrc, "\n") {
				if strings.TrimSpace(l) != "" {
					lastLine = l
				}
			}
			if lastLine != zshrcLocalLine {
				zshrc += "\n" + zshrcLocalLine
			}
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
		files = append(files, struct{ path, content string }{filepath.Join(home, s.sourceName(".gitconfig")+".tmpl"), gitconfig + "\n"})
	}
	if zshrc != "" {
		files = append(files, struct{ path, content string }{filepath.Join(home, s.sourceName(".zshrc")), zshrc + "\n"})
	}
	if mise != "" {
		files = append(files, struct{ path, content string }{filepath.Join(home, s.sourceName(".config/mise/config.toml")), mise + "\n"})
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
	if !appendLocal(filepath.Join(s.home, ".gitconfig.local"), gitconfigMoved) || !appendLocal(filepath.Join(s.home, ".zshrc.local"), zshrcMoved) {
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

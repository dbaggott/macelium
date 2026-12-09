package brew

import (
	"regexp"
	"slices"
	"strings"
)

// The line brew bundle prints before it installs, upgrades or reinstalls an
// entry, and the entry's name. It reinstalls a package whose tap changed.
var entryStarted = regexp.MustCompile(`^(?:Installing|Upgrading|Reinstalling) (\S+)`)

// StepPackages returns the formulae and casks that a brew command, argv, which
// exited status, installed, upgraded or reinstalled, as brew info takes
// their names. For brew bundle --file=- they are the top-level brew and cask
// entries of brewfile, what it read on stdin, that output, its output, says
// it went on to and did not fail; for brew install or reinstall, the
// packages it names, when it succeeded.
func StepPackages(argv []string, brewfile, output string, status int) (formulae, casks []string) {
	if len(argv) < 2 || argv[0] != "brew" {
		return nil, nil
	}
	switch argv[1] {
	case "bundle":
		if slices.Contains(argv, "--file=-") {
			return bundleInstalled(brewfile, output)
		}
	case "install", "reinstall":
		if status == 0 {
			return installNamed(argv[2:])
		}
	}
	return nil, nil
}

// bundleInstalled is StepPackages for brew bundle. Bundle names a cask without
// its tap and a formula's tap without homebrew-, so an entry is matched by
// the name bundle knows it by.
func bundleInstalled(brewfile, output string) (formulae, casks []string) {
	lines := strings.Split(output, "\n")
	failed := map[string]bool{}
	for _, f := range failedEntries(lines, brewfile) {
		failed[f.name] = true
	}
	var started []string
	for _, line := range lines {
		if m := entryStarted.FindStringSubmatch(line); m != nil && !failed[m[1]] {
			started = append(started, m[1])
		}
	}
	b := parseBrewfile(brewfile)
	for i, line := range b.lines {
		word, name, ok := simpleEntry(line)
		if !ok || b.depth[i] > 0 || (word != "brew" && word != "cask") {
			continue
		}
		e := entryRef{word, name}
		if !slices.ContainsFunc(started, func(n string) bool { return e.skippedAs(entryRef{word, n}) }) {
			continue
		}
		if word == "brew" && !slices.Contains(formulae, name) {
			formulae = append(formulae, name)
		} else if word == "cask" && !slices.Contains(casks, name) {
			casks = append(casks, name)
		}
	}
	return formulae, casks
}

// installNamed returns the packages brew install args names: casks with
// --cask, formulae without.
func installNamed(args []string) (formulae, casks []string) {
	var names []string
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			names = append(names, arg)
		}
	}
	if slices.Contains(args, "--cask") {
		return nil, names
	}
	return names, nil
}

// Caveat is a package's caveats, as brew info prints them.
type Caveat struct {
	Name string
	Text []string
}

// Caveats returns the caveats in info, the output of a plain brew info, of
// each package that has them. A package starts at a heading with a colon in
// it, such as "==> node@22: stable 22.23.5 (bottled) [keg-only]" or, for a
// cask, "==> macfuse (macFUSE): 5.5.0", and its caveats run from its
// "==> Caveats" heading to the next heading.
func Caveats(info string) []Caveat {
	var found []Caveat
	name, in := "", false
	for _, line := range strings.Split(info, "\n") {
		if heading, ok := strings.CutPrefix(line, "==> "); ok {
			in = false
			if heading == "Caveats" && name != "" {
				found = append(found, Caveat{Name: name})
				in = true
			} else if strings.Contains(heading, ": ") {
				name = heading[:strings.IndexAny(heading, " :")]
			}
			continue
		}
		if in {
			c := &found[len(found)-1]
			c.Text = append(c.Text, line)
		}
	}
	for i := range found {
		text := found[i].Text
		for len(text) > 0 && strings.TrimSpace(text[len(text)-1]) == "" {
			text = text[:len(text)-1]
		}
		found[i].Text = text
	}
	return slices.DeleteFunc(found, func(c Caveat) bool { return len(c.Text) == 0 })
}

package dotfiles

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Giving this Mac another ~/.gitconfig must not change the git name and email
// it has, inside a folder that an [includeIf] gives its own or outside one.
// ~/.gitconfig.local, which loads last, gets what keeps them: the name and
// email, then each [includeIf] that came after them, since it would otherwise
// lose to them.

// identityKeys are the settings that are a git identity.
var identityKeys = []string{"user.name", "user.email"}

// identityEvent is something in a git config that sets the identity: a key
// and its value, or an [includeIf], its condition, the file it includes, and
// the keys that file can set.
type identityEvent struct {
	key, value      string
	condition, path string
	sets            []string
}

func (e identityEvent) affects(key string) bool { return e.key == key || slices.Contains(e.sets, key) }

func (e identityEvent) same(o identityEvent) bool {
	return e.key == o.key && e.value == o.value && e.condition == o.condition && e.path == o.path
}

// gitFiles reads git config files, some with text in place of their own.
type gitFiles struct {
	home string
	text map[string]string
}

// maxIncludes is how deep git follows includes before it fails.
const maxIncludes = 10

var errIncludeLoop = errors.New("its includes nest too deeply")

// events returns what sets the identity in the global config, in order.
func (g gitFiles) events() ([]identityEvent, error) {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(g.home, ".config")
	}
	var out []identityEvent
	for _, path := range []string{filepath.Join(xdg, "git/config"), filepath.Join(g.home, gitconfigPath)} {
		events, err := g.eventsIn(path, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	return out, nil
}

func (g gitFiles) eventsIn(path string, depth int) ([]identityEvent, error) {
	if depth > maxIncludes {
		return nil, fmt.Errorf("git can't read %s: %w", path, errIncludeLoop)
	}
	text, ok := g.text[path]
	if !ok {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		text = string(data)
	}
	cmd := exec.Command("git", "config", "--no-includes", "--file", "-", "--list", "-z")
	cmd.Stdin = strings.NewReader(text)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, errors.New("git can't read " + path + ": " + strings.TrimSpace(stderr.String()))
	}
	var out []identityEvent
	for _, entry := range strings.Split(stdout.String(), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		condition, conditional := strings.CutPrefix(key, "includeif.")
		condition, isPath := strings.CutSuffix(condition, ".path")
		switch {
		case slices.Contains(identityKeys, key):
			out = append(out, identityEvent{key: key, value: value})
		case key == "include.path", conditional && isPath:
			included := g.resolve(path, value)
			events, err := g.eventsIn(included, depth+1)
			if err != nil {
				return nil, err
			}
			if !conditional {
				out = append(out, events...)
				continue
			}
			e := identityEvent{condition: condition, path: included}
			for _, k := range identityKeys {
				if slices.ContainsFunc(events, func(i identityEvent) bool { return i.affects(k) }) {
					e.sets = append(e.sets, k)
				}
			}
			if len(e.sets) > 0 {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// resolve returns the file that an include in the config at from names.
func (g gitFiles) resolve(from, path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(g.home, rest)
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(filepath.Dir(from), path)
}

// decides returns where the events that decide key start: the last that always
// sets it, then those that set it only somewhere, or the first of those when
// none always does.
func decides(events []identityEvent, key string) (from int, any bool) {
	for i, e := range slices.Backward(events) {
		if e.affects(key) {
			from, any = i, true
		}
		if e.key == key {
			break
		}
	}
	return from, any
}

// keeps reports whether key is after everywhere what it was before, when
// before set it.
func keeps(before, after []identityEvent, key string) bool {
	from, any := decides(before, key)
	if !any {
		return true
	}
	other := func(e identityEvent) bool { return !e.affects(key) }
	want := slices.DeleteFunc(slices.Clone(before[from:]), other)
	have := slices.DeleteFunc(slices.Clone(after), other)
	return len(have) >= len(want) && slices.EqualFunc(have[len(have)-len(want):], want, identityEvent.same)
}

// keepIdentity returns what ~/.gitconfig.local, with the text local, needs at
// its end for this Mac's git name and email to stay as they are once
// ~/.gitconfig is replacement, or "" for nothing. ok is false when they change
// all the same, as when the replacement does not load that file last.
func keepIdentity(home, replacement, local string) (lines string, ok bool, err error) {
	before, err := gitFiles{home: home}.events()
	if err != nil {
		return "", false, err
	}
	config, companion := filepath.Join(home, gitconfigPath), filepath.Join(home, localOf(gitconfigPath).path)
	kept := func(lines string) (changed []string, err error) {
		after, err := gitFiles{home, map[string]string{config: replacement, companion: joinText(local, lines)}}.events()
		for _, key := range identityKeys {
			if !keeps(before, after, key) {
				changed = append(changed, key)
			}
		}
		return changed, err
	}
	changed, err := kept("")
	if err != nil || len(changed) == 0 {
		return "", err == nil, err
	}
	// An [includeIf] repeated for one key can set the other too, which then
	// needs its own.
	for _, keys := range [][]string{changed, identityKeys} {
		lines = identityLines(home, before, keys)
		changed, err = kept(lines)
		// An [includeIf]'s file that loads ~/.gitconfig.local can't be loaded
		// from it.
		if errors.Is(err, errIncludeLoop) {
			return "", false, nil
		}
		if err != nil || len(changed) == 0 {
			return lines, err == nil, err
		}
	}
	return lines, false, nil
}

var plainValue = regexp.MustCompile(`^[[:alnum:]_.@+~/-]+( [[:alnum:]_.@+~/-]+)*$`)

var gitEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)

func gitValue(value string) string {
	if plainValue.MatchString(value) {
		return value
	}
	return `"` + gitEscapes.Replace(value) + `"`
}

// identityLines returns, as a git config's lines, those of events that decide
// keys.
func identityLines(home string, events []identityEvent, keys []string) string {
	from := len(events)
	for _, key := range keys {
		if i, any := decides(events, key); any {
			from = min(from, i)
		}
	}
	var out []string
	inUser := false
	for _, e := range events[from:] {
		if !slices.ContainsFunc(keys, e.affects) {
			continue
		}
		if e.condition != "" {
			path := e.path
			if rel, ok := strings.CutPrefix(path, home+"/"); ok {
				path = "~/" + rel
			}
			out = append(out, `[includeIf "`+gitEscapes.Replace(e.condition)+`"]`, "\tpath = "+gitValue(path))
			inUser = false
			continue
		}
		if !inUser {
			out = append(out, "[user]")
			inUser = true
		}
		out = append(out, "\t"+strings.TrimPrefix(e.key, "user.")+" = "+gitValue(e.value))
	}
	return strings.Join(out, "\n")
}

// joinText returns texts, those that are not empty, each from a line of its own.
func joinText(texts ...string) string {
	var out []string
	for _, text := range texts {
		if text = strings.TrimRight(text, "\n"); text != "" {
			out = append(out, text)
		}
	}
	return strings.Join(out, "\n")
}

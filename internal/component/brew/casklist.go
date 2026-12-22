package brew

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// caskListURL is Homebrew's public list of its casks. Homebrew's own copy of
// it is in an internal format.
const caskListURL = "https://formulae.brew.sh/api/cask.json"

// caskListTimeout is how long, in seconds, a diff waits for the list.
const caskListTimeout = "20"

// newCaskFor is how long an app's cask is new after Homebrew last had none.
const newCaskFor = 14 * 24 * time.Hour

// caskList is macelium's copy of the list, with only what finds the casks of
// an app: the casks that install each app in /Applications, by its file name
// in lower case. Checked is when Homebrew last gave the list, or said it had
// not changed since ETag, and Failed when it last could not be asked, or zero
// when it has been since. Without is when the list last had no cask for each
// app then installed by hand, by its file name as in Apps, while its cask
// would be new.
type caskList struct {
	Checked time.Time            `json:"checked"`
	Failed  time.Time            `json:"failed"`
	ETag    string               `json:"etag"`
	Apps    map[string][]string  `json:"apps"`
	Without map[string]time.Time `json:"without"`
}

func caskListFile(stateDir string) string { return filepath.Join(stateDir, "casks.json") }

// readCaskList returns the copy, or an empty one when there is none to read.
func readCaskList(stateDir string) caskList {
	var l caskList
	data, err := os.ReadFile(caskListFile(stateDir))
	if err != nil || json.Unmarshal(data, &l) != nil {
		return caskList{}
	}
	return l
}

// fileKey is an app's file name as the list's maps have it.
func fileKey(path string) string { return strings.ToLower(filepath.Base(path)) }

// casksOf returns the casks that install an app of a's file name.
func (l caskList) casksOf(a macApp) []string { return l.Apps[fileKey(a.path)] }

// past reports whether t is at least d before now. A time after now counts as
// long past.
func past(t, now time.Time, d time.Duration) bool { return now.Sub(t) >= d || t.After(now) }

// due reports whether the copy is a day old at now, and no request failed in
// the hour before, which keeps a network that blocks the list from holding up
// every diff.
func (l caskList) due(now time.Time) bool {
	return past(l.Checked, now, 24*time.Hour) && past(l.Failed, now, time.Hour)
}

// newFor reports whether the app was here before Homebrew had a cask for it,
// which it had none of until lately.
func (l caskList) newFor(a macApp, now time.Time) bool {
	without, ok := l.Without[fileKey(a.path)]
	return ok && !past(without, now, newCaskFor)
}

// withoutAt returns Without once Homebrew has given the list, at now, in
// place of old, with apps installed by hand. An app that a cask in old came to
// install, as when a new version renames its app, has no new cask.
func (l caskList) withoutAt(now time.Time, old caskList, apps []macApp) map[string]time.Time {
	known := map[string]bool{}
	for _, casks := range old.Apps {
		for _, token := range casks {
			known[token] = true
		}
	}
	without := map[string]time.Time{}
	for file, t := range l.Without {
		took := len(old.Apps[file]) == 0 && slices.ContainsFunc(l.Apps[file], func(token string) bool { return known[token] })
		if !took && !past(t, now, newCaskFor) {
			without[file] = t
		}
	}
	for _, a := range apps {
		if len(l.casksOf(a)) == 0 {
			without[fileKey(a.path)] = now
		}
	}
	return without
}

// fetchCaskList fetches the list when it has changed since old, and keeps
// its copy, with when a request failed, and which of apps, installed by hand,
// it has no cask for. changed is false when it has not changed, or could not be
// fetched, which is no failure of the check that wants it.
func fetchCaskList(stateDir string, old caskList, now time.Time, apps []macApp) (l caskList, changed bool) {
	args := []string{"-fsS", "--compressed", "--max-time", caskListTimeout, "--write-out", "\n%{http_code} %header{etag}"}
	if old.ETag != "" {
		args = append(args, "--header", "If-None-Match: "+old.ETag)
	}
	out, _, status := run.Split("curl", append(args, caskListURL)...)
	body, end := out, ""
	if i := strings.LastIndex(out, "\n"); i >= 0 {
		body, end = out[:i], out[i+1:]
	}
	code, etag, _ := strings.Cut(end, " ")
	l = old
	switch {
	case status == 0 && code == "304":
		l.Checked, l.Failed = now, time.Time{}
	case status == 0 && code == "200":
		if casks := appCasks([]byte(body)); len(casks) > 0 {
			l, changed = caskList{Checked: now, ETag: strings.TrimSpace(etag), Apps: casks, Without: old.Without}, true
			break
		}
		l.Failed = now
	default:
		l.Failed = now
	}
	if l.Checked.Equal(now) {
		l.Without = l.withoutAt(now, old, apps)
	}
	if data, err := json.Marshal(l); err == nil {
		// Without its copy, the next diff fetches the list again.
		_ = paths.WriteAtomic(caskListFile(stateDir), data, 0o644)
	}
	return l, changed
}

// appCasks returns the casks in Homebrew's list that install each app in
// /Applications, by its file name in lower case.
func appCasks(list []byte) map[string][]string {
	var casks []cask
	if json.Unmarshal(list, &casks) != nil {
		return nil
	}
	apps := map[string][]string{}
	for _, c := range casks {
		for _, bundle := range c.bundlesInApplications() {
			key := fileKey(bundle)
			apps[key] = append(apps[key], c.Token)
		}
	}
	return apps
}

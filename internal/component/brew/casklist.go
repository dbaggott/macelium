package brew

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// caskListURL is Homebrew's public list of its casks. Homebrew's own copy of
// it is in an internal format.
const caskListURL = "https://formulae.brew.sh/api/cask.json"

// caskListTimeout is how long, in seconds, a plan waits for the list.
const caskListTimeout = "20"

// caskList is macelium's copy of the list, with only what finds the casks of
// an app: the casks that install each app in /Applications, by its file name
// in lower case. Checked is when Homebrew last gave the list, or said it had
// not changed since ETag, and Failed when it last could not be asked, or zero
// when it has been since.
type caskList struct {
	Checked time.Time           `json:"checked"`
	Failed  time.Time           `json:"failed"`
	ETag    string              `json:"etag"`
	Apps    map[string][]string `json:"apps"`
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

// due reports whether the copy is a day old at now, and no request failed in
// the hour before, which keeps a network that blocks the list from holding up
// every plan. A time after now counts as long past.
func (l caskList) due(now time.Time) bool {
	past := func(t time.Time, d time.Duration) bool { return now.Sub(t) >= d || t.After(now) }
	return past(l.Checked, 24*time.Hour) && past(l.Failed, time.Hour)
}

// fetchCaskList fetches the list when it has changed since old, and keeps
// its copy, with when a request failed. changed is false when it has not changed, or could not be
// fetched, which is no failure of the check that wants it.
func fetchCaskList(stateDir string, old caskList, now time.Time) (l caskList, changed bool) {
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
		if apps := appCasks([]byte(body)); len(apps) > 0 {
			l, changed = caskList{Checked: now, ETag: strings.TrimSpace(etag), Apps: apps}, true
			break
		}
		l.Failed = now
	default:
		l.Failed = now
	}
	if data, err := json.Marshal(l); err == nil {
		// Without its copy, the next plan fetches the list again.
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
			key := strings.ToLower(bundle)
			apps[key] = append(apps[key], c.Token)
		}
	}
	return apps
}

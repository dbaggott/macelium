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
// not changed since ETag.
type caskList struct {
	Checked time.Time           `json:"checked"`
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

// due reports whether the copy is a day old at now, or dated after it.
func (l caskList) due(now time.Time) bool {
	age := now.Sub(l.Checked)
	return age >= 24*time.Hour || age < 0
}

// fetchCaskList fetches the list when it has changed since old, and keeps
// its copy. changed is false when it has not changed, or could not be
// fetched, which is no failure of the check that wants it.
func fetchCaskList(stateDir string, old caskList, now time.Time) (l caskList, changed bool) {
	args := []string{"-fsS", "--compressed", "--max-time", caskListTimeout, "--write-out", "\n%{http_code} %header{etag}"}
	if old.ETag != "" {
		args = append(args, "--header", "If-None-Match: "+old.ETag)
	}
	out, _, status := run.Split("curl", append(args, caskListURL)...)
	end := strings.LastIndex(out, "\n")
	if status != 0 || end < 0 {
		return old, false
	}
	code, etag, _ := strings.Cut(out[end+1:], " ")
	switch code {
	case "200":
		apps := appCasks([]byte(out[:end]))
		if len(apps) == 0 {
			return old, false
		}
		l, changed = caskList{now, strings.TrimSpace(etag), apps}, true
	case "304":
		l = old
		l.Checked = now
	default:
		return old, false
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

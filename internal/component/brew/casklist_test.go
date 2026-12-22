package brew

import (
	"maps"
	"testing"
	"time"

	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// An app is recorded as without a cask only when Homebrew gave the list, and
// its record is kept while its cask would be new, which one Homebrew had is not.
func TestAppsWithoutACaskAreRecordedWhenHomebrewGivesTheList(t *testing.T) {
	now := time.Now()
	recent, old := now.Add(-newCaskFor+time.Hour), now.Add(-newCaskFor)
	apps := []macApp{{path: "/Applications/None.app"}, {path: "/Applications/New.app"}}
	before := caskList{
		Checked: now.Add(-48 * time.Hour), ETag: "1", Apps: map[string][]string{"other.app": {"other"}},
		Without: map[string]time.Time{"new.app": recent, "gone.app": old},
	}
	for name, c := range map[string]struct {
		curl string
		want map[string]time.Time
	}{
		"changed":   {`printf '[{"token": "new", "artifacts": [{"app": ["New.app"]}]}]\n200 "2"'`, map[string]time.Time{"none.app": now, "new.app": recent}},
		"renamed":   {`printf '[{"token": "other", "artifacts": [{"app": ["New.app"]}]}]\n200 "2"'`, map[string]time.Time{"none.app": now}},
		"unchanged": {`printf '\n304 "1"'`, map[string]time.Time{"none.app": now, "new.app": now}},
		"offline":   {`exit 6`, before.Without},
	} {
		t.Run(name, func(t *testing.T) {
			componenttest.Stub(t, "curl", c.curl)
			dir := t.TempDir()
			fetchCaskList(dir, before, now, apps)
			if got := readCaskList(dir).Without; !maps.EqualFunc(got, c.want, time.Time.Equal) {
				t.Errorf("%v, not %v", got, c.want)
			}
		})
	}
}

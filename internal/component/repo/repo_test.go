package repo

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// A clone one commit behind its upstream: the item, and the offer to pull
// it.
func TestBehindItemsCarryEveryFieldAndUpdatePullsThem(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	upstream, clone := filepath.Join(dir, "upstream"), filepath.Join(dir, "clone")
	git(t, dir, "init", "-q", "-b", "main", upstream)
	git(t, upstream, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, dir, "clone", "-q", upstream, clone)
	git(t, upstream, "commit", "-q", "--allow-empty", "-m", "second")
	env := &component.Env{Repo: clone}
	c := New().(*Component)
	c.Check(env, false)
	items := componenttest.Items(c)
	if len(items) != 1 {
		t.Fatalf("items %+v, check %+v", items, c.Checks()[0])
	}
	componenttest.AssertItem(t, items[0], "repo", component.Behind)
	if !strings.HasPrefix(items[0].Key, "repo:commit:") || !strings.HasSuffix(items[0].Summary, " second") || items[0].Declared != "in origin/main" {
		t.Errorf("item %+v", items[0])
	}
	if got := c.Summary(); got != " Behind origin/main by 1 commit." {
		t.Errorf("summary %q", got)
	}
	x := &componenttest.Executor{Answer: true}
	changed, ok := c.Update(x, env)
	if !changed || !ok || c.Behind() {
		t.Errorf("update: changed %v, ok %v, still behind %v\n%s", changed, ok, c.Behind(), x.Output.String())
	}
	if len(x.Asked) != 1 || x.Asked[0] != "Pull them first?" {
		t.Errorf("asked %q", x.Asked)
	}
}

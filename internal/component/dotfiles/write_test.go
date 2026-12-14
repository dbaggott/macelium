package dotfiles

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// targetsIn returns rels as absolute paths in env's home.
func targetsIn(env *component.Env, rels ...string) []string {
	var targets []string
	for _, rel := range rels {
		targets = append(targets, filepath.Join(env.Home, rel))
	}
	return targets
}

func TestARetryThatFailsIsSharedByEveryTargetItAskedAbout(t *testing.T) {
	// chezmoi status answers for one target at a time and fails on any more,
	// so no single target reproduces the failure and the retry fails too,
	// after printing a line it can't be trusted on.
	componenttest.Stub(t, "chezmoi", `[ "$3" = --recursive=false ] && [ $# -eq 4 ] && exit 0
echo 'MM .zshrc'
echo 'chezmoi: it failed' >&2
exit 1`)
	env := &component.Env{Home: t.TempDir()}
	order, codes, failed, shared := statuses(env, onlyFiles, targetsIn(env, ".zshrc", ".gitconfig", ".config/app"))
	if len(order) != 0 || len(codes) != 0 || len(failed) != 0 {
		t.Errorf("order %v, codes %v, failed %v, want none", order, codes, failed)
	}
	if !strings.Contains(shared, "it failed") {
		t.Errorf("shared %q, want chezmoi's failure", shared)
	}
}

func TestAFailureEveryTargetReproducesIsShared(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `echo 'chezmoi: invalid config' >&2
exit 1`)
	env := &component.Env{Home: t.TempDir()}
	order, codes, failed, shared := statuses(env, onlyFiles, targetsIn(env, ".zshrc", ".gitconfig", ".config/app"))
	if len(order) != 0 || len(codes) != 0 || len(failed) != 0 {
		t.Errorf("order %v, codes %v, failed %v, want none", order, codes, failed)
	}
	if !strings.Contains(shared, "invalid config") {
		t.Errorf("shared %q, want chezmoi's failure", shared)
	}
}

func TestOneBrokenTargetAmongGoodOnesFailsOnItsOwn(t *testing.T) {
	// chezmoi status fails when asked about everything or about ~/.broken,
	// and lists ~/.zshrc as changed otherwise.
	componenttest.Stub(t, "chezmoi", `if [ $# -eq 2 ] || printf '%s\n' "$@" | grep -q '/\.broken$'; then
  echo 'chezmoi: .broken: template error' >&2
  exit 1
fi
echo ' M .zshrc'`)
	env := &component.Env{Home: t.TempDir()}
	targets := targetsIn(env, ".zshrc", ".broken", ".gitconfig")
	order, codes, failed, shared := statuses(env, onlyFiles, targets)
	if shared != "" {
		t.Errorf("shared %q, want none", shared)
	}
	if !strings.Contains(failed[targets[1]], "template error") || len(failed) != 1 {
		t.Errorf("failed %v, want ~/.broken's template error alone", failed)
	}
	if len(order) != 1 || order[0] != targets[0] || codes[targets[0]] != " M" {
		t.Errorf("order %v, codes %v, want ~/.zshrc changed", order, codes)
	}
}

func TestALoneTargetsFailureIsItsOwn(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `echo 'chezmoi: .zshrc: template error' >&2
exit 1`)
	env := &component.Env{Home: t.TempDir()}
	targets := targetsIn(env, ".zshrc")
	_, _, failed, shared := statuses(env, onlyFiles, targets)
	if shared != "" || !strings.Contains(failed[targets[0]], "template error") {
		t.Errorf("failed %v, shared %q, want ~/.zshrc's template error as its own", failed, shared)
	}
}

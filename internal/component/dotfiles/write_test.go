package dotfiles

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestARetryThatFailsLeavesEveryTargetItAskedAboutFailed(t *testing.T) {
	// chezmoi status answers for one target at a time and fails on any more,
	// so no single target reproduces the failure and the retry fails too,
	// after printing a line it can't be trusted on.
	componenttest.Stub(t, "chezmoi", `[ "$3" = --recursive=false ] && [ $# -eq 4 ] && exit 0
echo 'MM .zshrc'
echo 'chezmoi: it failed' >&2
exit 1`)
	env := &component.Env{Home: t.TempDir()}
	var targets []string
	for _, rel := range []string{".zshrc", ".gitconfig", ".config/app"} {
		targets = append(targets, filepath.Join(env.Home, rel))
	}
	order, codes, failed := statuses(env, onlyFiles, targets)
	if len(order) != 0 || len(codes) != 0 {
		t.Errorf("order %v, codes %v, want none", order, codes)
	}
	for _, target := range targets {
		if !strings.Contains(failed[target], "it failed") {
			t.Errorf("%s failed with %q, want chezmoi's failure", target, failed[target])
		}
	}
}

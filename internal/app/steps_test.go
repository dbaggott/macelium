package app

import (
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/history"
)

func TestAStepInProgressIsItsCommandAndPackagesOrItsName(t *testing.T) {
	for _, tc := range []struct {
		argv     []string
		brewfile string
		want     history.Step
	}{
		{[]string{"mise", "-C", "/home", "install", "node@24", "go@1.26"}, "", history.Step{Name: "mise install", Packages: []string{"node@24", "go@1.26"}}},
		{[]string{"mise", "-C", "/home", "install"}, "", history.Step{Name: "mise install"}},
		{[]string{"mise", "trust", "/home/mise.toml"}, "", history.Step{Name: "the step"}},
		{[]string{"brew", "bundle", "--file=-"}, "brew \"hello\"\n", history.Step{Name: "brew bundle", Packages: []string{"hello"}}},
		{[]string{"chezmoi", "apply"}, "", history.Step{Name: "the step"}},
	} {
		got := command(tc.argv...).inProgress("the step", tc.brewfile)
		if got.Name != tc.want.Name || !slices.Equal(got.Packages, tc.want.Packages) {
			t.Errorf("%v in progress is %+v, not %+v", tc.argv, got, tc.want)
		}
	}
}

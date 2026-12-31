package brew

import (
	"slices"
	"testing"
)

func TestStepPackagesTakesBundlesStartedEntriesThatDidNotFail(t *testing.T) {
	brewfile := `tap "openai/tools"
brew "jq"
brew "Me/homebrew-tap/tool"
cask "me/tap/viewer"
cask "firefox"
brew "broken"
vscode "jq"
if OS.mac?
  brew "nested"
end
`
	output := `Using jq
Installing me/tap/tool
Upgrading viewer
Reinstalling firefox
Installing broken
Installing broken has failed!
Installing jq
Installing nested
`
	formulae, casks := StepPackages([]string{"brew", "bundle", "--file=-"}, brewfile, output, 1)
	if want := []string{"jq", "Me/homebrew-tap/tool", "nested"}; !slices.Equal(formulae, want) {
		t.Errorf("formulae %q, want %q", formulae, want)
	}
	if want := []string{"me/tap/viewer", "firefox"}; !slices.Equal(casks, want) {
		t.Errorf("casks %q, want %q", casks, want)
	}
}

func TestStepPackagesTakesWhatASucceededInstallNames(t *testing.T) {
	for _, tc := range []struct {
		argv            []string
		status          int
		formulae, casks []string
	}{
		{[]string{"brew", "install", "mas"}, 0, []string{"mas"}, nil},
		{[]string{"brew", "install", "--cask", "--adopt", "x"}, 0, nil, []string{"x"}},
		{[]string{"brew", "install", "--cask", "--adopt", "x"}, 1, nil, nil},
		{[]string{"brew", "upgrade", "x"}, 0, nil, nil},
		{[]string{"mise", "install"}, 0, nil, nil},
	} {
		formulae, casks := StepPackages(tc.argv, "", "", tc.status)
		if !slices.Equal(formulae, tc.formulae) || !slices.Equal(casks, tc.casks) {
			t.Errorf("%q exiting %d: %q, %q", tc.argv, tc.status, formulae, casks)
		}
	}
}

func TestCaveatsReadsEachPackagesCaveatsSection(t *testing.T) {
	info := `==> jq: stable 1.8.2 (bottled), HEAD
Lightweight and flexible command-line JSON processor
==> Dependencies
Required (1): oniguruma
==> Analytics
install: 1
==> node@22: stable 22.23.5 (bottled) [keg-only]
==> Caveats
node@22 is keg-only.

  echo 'export PATH' >> ~/.zshrc

==> Analytics
install: 2
==> macfuse (macFUSE): 5.5.0 (auto updates)
==> Artifacts
Extras/macFUSE 5.5.0.pkg (Pkg)
==> Caveats
macfuse requires a kernel extension to work.
`
	got := Caveats(info)
	want := []Caveat{
		{"node@22", []string{"node@22 is keg-only.", "", "  echo 'export PATH' >> ~/.zshrc"}},
		{"macfuse", []string{"macfuse requires a kernel extension to work."}},
	}
	if !slices.EqualFunc(got, want, func(a, b Caveat) bool { return a.Name == b.Name && slices.Equal(a.Text, b.Text) }) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGivenPackagesAreTheBrewfilesEntriesOrTheArguments(t *testing.T) {
	for _, tc := range []struct {
		argv     []string
		brewfile string
		want     []string
	}{
		{[]string{"brew", "bundle", "--force", "--file=-"}, "cask \"orbstack\", args: { appdir: \"/x\" }\nbrew \"a/b/c\"\ncask \"orbstack\"\n", []string{"orbstack", "a/b/c"}},
		{[]string{"brew", "fetch", "--cask", "iterm2"}, "", []string{"iterm2"}},
		{[]string{"brew", "unpin", "--formula", "hello"}, "", []string{"hello"}},
		{[]string{"brew", "update"}, "", nil},
	} {
		if got := GivenPackages(tc.argv, tc.brewfile); !slices.Equal(got, tc.want) {
			t.Errorf("%v was given %q, not %q", tc.argv, got, tc.want)
		}
	}
}

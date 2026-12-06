package brew

import (
	"strings"
	"testing"
)

func TestSameMatchesADumpedEntryToAListedOne(t *testing.T) {
	for _, tc := range []struct {
		word, dumped, listed string
		want                 bool
	}{
		{"brew", "vault", "vault", true},
		{"brew", "vault", "homebrew/core/vault", true},
		{"brew", "vault", "hashicorp/tap/vault", false},
		{"brew", "hashicorp/tap/vault", "vault", true},
		{"brew", "hashicorp/tap/vault", "Hashicorp/homebrew-tap/vault", true},
		{"brew", "hashicorp/tap/vault", "other/tap/vault", false},
		{"brew", "me/tap/homebrew-x", "me/tap/homebrew-x", true},
		{"brew", "me/tap/homebrew-x", "me/homebrew-tap/homebrew-x", true},
		{"brew", "me/tap/homebrew-x", "homebrew-x", true},
		{"cask", "firefox", "homebrew/cask/firefox", true},
		{"tap", "me/tap", "me/homebrew-tap", true},
		{"tap", "me/tap", "tap", false},
	} {
		if got := (entryRef{tc.word, tc.dumped}).same(entryRef{tc.word, tc.listed}); got != tc.want {
			t.Errorf("%s %s, listed as %s: %v", tc.word, tc.dumped, tc.listed, got)
		}
	}
}

func TestWithoutDeletesWhatTheDumpStillSays(t *testing.T) {
	d := ParseDump("# JSON processor\nbrew \"jq\", link: false", "")
	for _, tc := range []struct{ text, want string }{
		{"brew \"jq\"\n", ""},
		{"brew \"jq\", link: false # if needed\n", ""},
		{"# Mine\n# JSON processor\nbrew \"jq\"\nbrew \"wget\"\n", "# Mine\nbrew \"wget\"\n"},
		{"# JSON processor\n# Mine\nbrew \"jq\"\n", "# JSON processor\n# Mine\n"},
		{"brew \"jq\", link: true\n", "brew \"jq\", link: true\n"},
		{"brew \"jq\", postinstall: \"x\"\n", "brew \"jq\", postinstall: \"x\"\n"},
		{"brew \"jq\", link: false if ENV[\"X\"]\n", "brew \"jq\", link: false if ENV[\"X\"]\n"},
		{"if true\n  brew \"jq\"\nend\n", "if true\n  brew \"jq\"\nend\n"},
	} {
		if got := d.without(tc.text, []entryRef{{"brew", "jq"}}, nil); got != tc.want {
			t.Errorf("%q: left %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestSplitKeepsALocalTapsTrustInAPackageKeptLocal(t *testing.T) {
	const tap = "tap \"me/tap\", trusted: { formulae: [\"gone\"] }\n"
	for _, tc := range []struct{ dump, local, want string }{
		// The tap has a row of its own, and then goes with tool.
		{tap, tap + "brew \"me/tap/gone\"\n", tap + "brew \"me/tap/gone\"\n"},
		{tap + "brew \"me/tap/tool\"", tap + "brew \"gone\"\nbrew \"me/tap/tool\"\n", tap + "brew \"gone\"\n"},
	} {
		d := ParseDump(strings.TrimSuffix(tc.dump, "\n"), tc.local)
		shared := make([]bool, len(d.Packages))
		for i := range shared {
			shared[i] = true
		}
		brewfile, local, _ := d.Split(shared)
		if local != tc.want {
			t.Errorf("Brewfile.local %q, want %q", local, tc.want)
		}
		if strings.Contains(brewfile, "gone") {
			t.Errorf("Brewfile %q names gone", brewfile)
		}
	}
}

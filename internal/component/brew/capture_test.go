package brew

import "testing"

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
		{"cask", "firefox", "homebrew/cask/firefox", true},
		{"tap", "me/tap", "me/homebrew-tap", true},
		{"tap", "me/tap", "tap", false},
	} {
		if got := (entryRef{tc.word, tc.dumped}).same(entryRef{tc.word, tc.listed}); got != tc.want {
			t.Errorf("%s %s, listed as %s: %v", tc.word, tc.dumped, tc.listed, got)
		}
	}
}

func TestWithoutEntriesKeepsConditionalLines(t *testing.T) {
	kept := "brew \"jq\", link: false if ENV[\"X\"]\nif true\n  brew \"jq\"\nend\n"
	if got := withoutEntries("brew \"jq\", link: false # if needed\n"+kept, []entryRef{{"brew", "jq"}}); got != kept {
		t.Errorf("left %q", got)
	}
}

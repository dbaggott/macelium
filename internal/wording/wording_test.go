package wording

import "testing"

func TestFillNamesTheComputerByTheWordSet(t *testing.T) {
	t.Cleanup(func() { SetMachine("machine") })
	for word, want := range map[string]string{
		"Mac":     "This Mac's files, kept on this Mac only",
		"machine": "This machine's files, kept on this machine only",
	} {
		SetMachine(word)
		if got := Fill("This {machine}'s files, kept on this {machine} only"); got != want {
			t.Errorf("%s: %q, want %q", word, got, want)
		}
	}
}

func TestFillGivesTheUpgradeCommandSet(t *testing.T) {
	t.Cleanup(func() { SetUpgrade("") })
	SetUpgrade("get it")
	if got := Fill("upgrade it (`{upgrade}`)"); got != "upgrade it (`get it`)" {
		t.Errorf("%q", got)
	}
}

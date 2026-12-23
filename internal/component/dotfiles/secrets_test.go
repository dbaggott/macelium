package dotfiles

import (
	"strings"
	"testing"
)

func TestShortenEndsBeforeTheValue(t *testing.T) {
	for line, want := range map[string]string{
		"export GITHUB_TOKEN=abc":                "export GITHUB_TOKEN=…",
		"\textraHeader = Authorization: abc":     "extraHeader =…",
		"[url \"https://me:abc@github.com/\"]":   "[url \"https://…",
		"curl -H 'Bearer ghp_abc' https://x?a=1": "curl -H 'Bea…",
		"export U=https://me:abc@x":              "export U=…",
		"MIIEvQIBADANBgkqhkiG9w0BAQEFAASC":       "MIIEvQIBADAN…",
	} {
		if got := shorten(line); got != want {
			t.Errorf("shorten(%q) = %q, want %q", line, got, want)
		}
	}
}

// Only a line that can leave a zshrc or a gitconfig without breaking it, or
// the file it goes to, stands alone.
func TestStandsAlone(t *testing.T) {
	for _, c := range []struct {
		syntax  syntax
		content string
		line    int
		want    bool
	}{
		{shellSyntax, "export GITHUB_TOKEN=abc", 1, true},
		{shellSyntax, "export GITHUB_TOKEN=$(security find-generic-password -s gh -w)", 1, true},
		{shellSyntax, "export GITHUB_TOKEN=${OTHER:-abc}", 1, true},
		{shellSyntax, "export GITHUB_TOKEN=$(\n  security find-generic-password -s gh -w\n)", 1, false},
		{shellSyntax, "export API_KEYS=(\n  abc\n)", 1, false},
		{shellSyntax, "export GITHUB_TOKEN=${OTHER:-\nabc}", 1, false},
		{shellSyntax, "export GITHUB_TOKEN=`\n  cat token\n`", 1, false},
		{shellSyntax, "export GITHUB_TOKEN=abc; cat <<EOF\ntext\nEOF", 1, false},
		{shellSyntax, "export GITHUB_TOKEN=\"abc\ndef\"", 1, false},
		{shellSyntax, "export GITHUB_TOKEN=abc && \n  echo set", 1, false},
		{shellSyntax, "[[ -n $work ]] &&\nexport GITHUB_TOKEN=abc\necho set", 2, false},
		{shellSyntax, "  export GITHUB_TOKEN=abc", 1, false},
		{shellSyntax, "if true; then\nexport GITHUB_TOKEN=abc\nfi", 2, true},
		{shellSyntax, `eval "$(GITHUB_TOKEN=abc tool init)"`, 1, false},
		{gitconfigSyntax, "\textraHeader = \"Authorization: (abc\"", 1, true},
		{gitconfigSyntax, "\textraHeader = abc\\\n\tdef", 1, false},
	} {
		if got := standsAlone(c.syntax, strings.Split(c.content, "\n"), c.line); got != c.want {
			t.Errorf("standsAlone(%v, %q, %d) = %v", c.syntax, c.content, c.line, got)
		}
	}
}

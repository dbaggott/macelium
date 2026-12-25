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
		{bashSyntax, "export GITHUB_TOKEN=abc", 1, true},
		{bashSyntax, "export GITHUB_TOKEN=$(security find-generic-password -s gh -w)", 1, true},
		{bashSyntax, "export GITHUB_TOKEN=${OTHER:-abc}", 1, true},
		{bashSyntax, "export GITHUB_TOKEN=$(\n  security find-generic-password -s gh -w\n)", 1, false},
		{bashSyntax, "export API_KEYS=(\n  abc\n)", 1, false},
		{bashSyntax, "export GITHUB_TOKEN=${OTHER:-\nabc}", 1, false},
		{bashSyntax, "export GITHUB_TOKEN=`\n  cat token\n`", 1, false},
		{bashSyntax, "export GITHUB_TOKEN=abc; cat <<EOF\ntext\nEOF", 1, false},
		{bashSyntax, "export GITHUB_TOKEN=\"abc\ndef\"", 1, false},
		{bashSyntax, "export GITHUB_TOKEN=abc && \n  echo set", 1, false},
		{bashSyntax, "[[ -n $work ]] &&\nexport GITHUB_TOKEN=abc\necho set", 2, false},
		{bashSyntax, "  export GITHUB_TOKEN=abc", 1, false},
		{bashSyntax, "if true; then\nexport GITHUB_TOKEN=abc\nfi", 2, false},
		{bashSyntax, "if true; then\n  a=1\nelse\nexport GITHUB_TOKEN=abc\nfi", 4, false},
		{bashSyntax, "for i in 1 2; do\nexport GITHUB_TOKEN=abc\ndone", 2, false},
		{bashSyntax, "while true; do\nexport GITHUB_TOKEN=abc\ndone", 2, false},
		{bashSyntax, "case $a in\nb)\nexport GITHUB_TOKEN=abc\n;;\nesac", 3, false},
		{bashSyntax, "work() {\nexport GITHUB_TOKEN=abc\n}", 2, false},
		{zshSyntax, "repeat 2; do\nexport GITHUB_TOKEN=abc\ndone", 2, false},
		{bashSyntax, "cat <<EOF\nexport GITHUB_TOKEN=abc\nEOF", 2, false},
		{bashSyntax, "cat <<'EOF'\n# GITHUB_TOKEN=abc\nEOF", 2, false},
		{bashSyntax, "a='\nexport GITHUB_TOKEN=abc\n'", 2, false},
		{bashSyntax, "export GITHUB_TOKEN=abc; if true; then\n  a=1\nfi", 1, false},
		{bashSyntax, "if true; then\n  a=1\nfi\nexport GITHUB_TOKEN=abc\nif true; then\n  b=1\nfi", 4, true},
		{bashSyntax, "cat <<EOF\ntext\nEOF\nexport GITHUB_TOKEN=abc", 4, true},
		{zshSyntax, "if [[ -r ${(%):-%n} ]]; then\n  a=1\nfi\nexport GITHUB_TOKEN=abc", 4, true},
		{zshSyntax, "if [[ -n $a ]] {\n  b=1\n}\nexport GITHUB_TOKEN=abc", 4, true},
		{zshSyntax, "if [[ -n $a ]] {\nexport GITHUB_TOKEN=abc\n}", 2, false},
		{zshSyntax, "mkcd() { mkdir -p $1 && cd $1 }\nexport GITHUB_TOKEN=abc", 2, true},
		{zshSyntax, "cat <<EOF\nexport GITHUB_TOKEN=abc\nEOF", 2, false},
		{bashSyntax, "export DB_PASSWORD='a(b'", 1, true},
		{zshSyntax, "export DB_PASSWORD='a(b'", 1, true},
		{bashSyntax, "# don't export GITHUB_TOKEN=abc", 1, true},
		{zshSyntax, "# don't export GITHUB_TOKEN=abc", 1, true},
		{bashSyntax, "fi\nexport GITHUB_TOKEN=abc", 2, false},
		{bashSyntax, "export GITHUB_TOKEN=abc\nfi", 1, true},
		{bashSyntax, `eval "$(GITHUB_TOKEN=abc tool init)"`, 1, false},
		{gitconfigSyntax, "\textraHeader = \"Authorization: (abc\"", 1, true},
		{gitconfigSyntax, "\textraHeader = abc\\\n\tdef", 1, false},
	} {
		if got := standsAlone(c.syntax, strings.Split(c.content, "\n"), c.line); got != c.want {
			t.Errorf("standsAlone(%v, %q, %d) = %v", c.syntax, c.content, c.line, got)
		}
	}
}

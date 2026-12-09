package dotfiles

import (
	"slices"
	"strings"
	"testing"
)

func TestSecretLines(t *testing.T) {
	for line, want := range map[string]bool{
		"export DB_PASSWORD='hunter2'":                                            true,
		"DB_PASSWORD=hunter2 run":                                                 true,
		`DB_PASSWORD = "hunter2"`:                                                 true,
		`alias db="PGPASSWORD=hunter2 psql"`:                                      true,
		"export A=1 DB_PASSWORD=${OTHER:-hunter2}":                                true,
		"export DB_PASSWORD=$(cat file)hunter2":                                   true,
		"# export DB_PASSWORD=hunter2":                                            true,
		"export DB_URL=postgres://me:hunter2@db.example.com/x":                    true,
		"export REDIS=redis://:hunter2@db.example.com":                            true,
		"[url \"https://me:hunter2@github.com/\"]":                                true,
		"\textraHeader = Authorization: Basic bWU6aHVudGVyMg==":                   true,
		"\textraheader = \"AUTHORIZATION: bearer 8f3kQ9zLm2Xw7Rt5Yp1V\"":          true,
		"\textraHeader = Authorization: 8f3kQ9zLm2Xw7Rt5Yp1V":                     true,
		"[http] extraHeader=Authorization: Basic bWU6aHVudGVyMg==":                true,
		`alias g='git -c http.extraHeader="Authorization: Bearer $TOKEN"'`:        false,
		`alias g='git -c http.extraHeader="Authorization: Basic $(pass show x)"'`: false,
		"\textraHeader = Authorization: ${TOKEN}":                                 false,
		"\textraHeader = Authorization:":                                          false,
		"\textraHeader = X-Team: web":                                             false,
		"export KEYTIMEOUT=1":                                                     false,
		"export GITHUB_TOKEN=abc":                                                 false,
		"export DB_PASSWORD=$(security find-generic-password -s (x) -w)":          false,
		`export DB_PASSWORD="$(security find-generic-password -s db -w)"`:         false,
		"export DB_PASSWORD=`pass db` # from pass":                                false,
		"export DB_PASSWORD=$OTHER":                                               false,
		`export DB_PASSWORD="${OTHER}"; run`:                                      false,
		"export DB_PASSWORD=":                                                     false,
		`export DB_PASSWORD=""`:                                                   false,
		`[[ DB_PASSWORD == x ]]`:                                                  false,
		"export DB_URL=postgres://me:$DB_PASS@db.example.com/x":                   false,
		"git clone ssh://git@github.com/me/x":                                     false,
		"curl http://localhost:8080/me@example.com":                               false,
	} {
		if got := slices.Equal(secretLines(line), []int{1}); got != want {
			t.Errorf("secretLines(%q) = %v", line, got)
		}
	}
}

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
		{gitconfigSyntax, "\textraHeader = \"Authorization: (abc\"", 1, true},
		{gitconfigSyntax, "\textraHeader = abc\\\n\tdef", 1, false},
	} {
		if got := standsAlone(c.syntax, strings.Split(c.content, "\n"), c.line); got != c.want {
			t.Errorf("standsAlone(%v, %q, %d) = %v", c.syntax, c.content, c.line, got)
		}
	}
}

package secrets

import (
	"strings"
	"testing"
)

// macelium's own rules: what betterleaks's miss in a dotfile, and a value
// that is only a variable or a command, which none of them takes for one.
func TestMaceliumRules(t *testing.T) {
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
		found, err := InText(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(found) > 0; got != want {
			t.Errorf("InText(%q) = %+v", line, found)
		}
	}
}

func TestInPatchLocatesWhatACommitAdds(t *testing.T) {
	patch := `commit 0123456789abcdef0123456789abcdef01234567
Author: A <a@example.com>
Date:   Mon Jan 1 00:00:00 2026 +0000

    add

diff --git a/home/dot_zshrc b/home/dot_zshrc
--- a/home/dot_zshrc
+++ b/home/dot_zshrc
@@ -1,0 +2,2 @@
+export EDITOR=vi
+export DB_PASSWORD=hunter2
`
	found, err := InPatch(strings.NewReader(patch))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("found nothing")
	}
	f := found[0]
	if f.File != "home/dot_zshrc" || f.First != 3 || f.Commit != "0123456789abcdef0123456789abcdef01234567" {
		t.Errorf("found %+v", f)
	}
	if strings.Contains(Report(found), "hunter2") {
		t.Errorf("the report shows the secret:\n%s", Report(found))
	}
}

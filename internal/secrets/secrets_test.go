package secrets

import (
	"os"
	"os/exec"
	"path/filepath"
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
		found, err := InFile(".zshrc", line)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(found) > 0; got != want {
			t.Errorf("InFile(%q) = %+v", line, found)
		}
	}
}

// Some rules look only at files with certain names.
func TestInFileGoesByThePath(t *testing.T) {
	const text = `<add key="ClearTextPassword" value="kX9vQ2mWz7Lp" />`
	for path, want := range map[string]int{".nuget/NuGet/NuGet.Config": 1, ".notes": 0} {
		if found, err := InFile(path, text); err != nil || len(found) != want {
			t.Errorf("%s: found %+v, %v", path, found, err)
		}
	}
	if found, err := InFile(".certs/me.p12", "any"); err != nil || len(found) != 1 || found[0].First != 0 {
		t.Errorf("a key file: found %+v, %v", found, err)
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

// A commit's scan holds the root commit and full commit IDs whatever the
// user's git config, and a secret short enough to be in the file's path
// leaves the path and the ID as they are, so a fingerprint matches them.
func TestCommitsLocateAShortSecretInTheRootCommit(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "log.showRoot", "false")
	git("config", "log.abbrevCommit", "true")
	if err := os.MkdirAll(filepath.Join(root, "dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dev", "rc"), []byte("export DB_PASSWORD=dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "dev/rc")
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "root")
	head := git("rev-parse", "HEAD")
	found, err := Commits(root, "HEAD", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].File != "dev/rc" || found[0].Commit != head || found[0].Line != "export DB_PASSWORD=REDACTED" {
		t.Fatalf("found %+v", found)
	}

	if err := os.WriteFile(filepath.Join(root, IgnoreFile), []byte(head+":"+found[0].Fingerprint()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", IgnoreFile)
	if found, err := Staged(root); err != nil || len(found) != 0 {
		t.Errorf("staged: %+v, %v", found, err)
	}
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "ignore")
	if found, err := Commits(root, "HEAD", "HEAD"); err != nil || len(found) != 0 {
		t.Errorf("with the commit's fingerprint ignored: %+v, %v", found, err)
	}
}

// An edit's scan finds only what the edited file adds, under the name and
// at the line the commit would have it, and passes over a fingerprint the
// repo's IgnoreFile names.
func TestEditLocatesWhatAFileAddsAsCommitted(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	from, to := filepath.Join(root, "dot_zshrc"), filepath.Join(home, ".zshrc")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(from, "export DB_PASSWORD=old\n")
	write(to, "export DB_PASSWORD=old\nexport EDITOR=vi\nexport API_PASSWORD=new\n")
	found, err := Edit(root, "dot_zshrc", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].File != "dot_zshrc" || found[0].First != 3 {
		t.Fatalf("found %+v", found)
	}

	write(filepath.Join(root, IgnoreFile), found[0].Fingerprint()+"\n")
	if out, err := exec.Command("git", "-C", root, "add", IgnoreFile).CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if found, err := Edit(root, "dot_zshrc", from, to); err != nil || len(found) != 0 {
		t.Errorf("with its fingerprint ignored: %+v, %v", found, err)
	}
}

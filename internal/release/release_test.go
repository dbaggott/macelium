package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// published is what the stand-in for GitHub serves, by path, and the latest
// version.
type published struct {
	latest string
	files  map[string][]byte
}

func serve(t *testing.T) *published {
	t.Helper()
	p := &published{files: map[string][]byte{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/v"+p.latest, http.StatusFound)
			return
		}
		if data, ok := p.files[r.URL.Path]; ok {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	was := URL
	URL = server.URL + "/releases"
	t.Cleanup(func() {
		URL = was
		server.Close()
	})
	return p
}

func script(body string) string { return "#!/bin/sh\n" + body + "\n" }

// contents are a release's files, whose commands run.
func contents(version string) map[string]string {
	return map[string]string{
		"macelium": script("echo macelium " + version), "chezmoi": script("echo chezmoi"),
		"LICENSE": "ours", "LICENSE-chezmoi": "theirs",
	}
}

func archived(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	w := tar.NewWriter(zipped)
	for name, text := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

var archiveName = "macelium_linux_" + runtime.GOARCH + ".tar.gz"

func (p *published) publish(version string, archive []byte) {
	p.latest = version
	at := "/releases/download/v" + version + "/"
	p.files["/releases/tag/v"+version] = nil
	p.files[at+archiveName] = archive
	p.files[at+"checksums.txt"] = fmt.Appendf(nil, "%x  other.tar.gz\n%x  %s\n", sha256.Sum256(nil), sha256.Sum256(archive), archiveName)
}

func placesIn(home string) Places {
	return Places{Versions: filepath.Join(home, "lib/macelium"), Link: filepath.Join(home, "bin/macelium")}
}

// upgrade runs the upgrade of a macelium of version from, as resolve does, and
// returns why it failed, or "".
func upgrade(t *testing.T, places Places, from, to string) string {
	t.Helper()
	u := NewUpgrader(places, from)
	r, err := u.SelfRelease()
	if err != nil || r.Installed != from || r.Newer != to || r.Pinned {
		t.Fatalf("from %s, the release is %+v, %v", from, r, err)
	}
	binary, why := u.UpgradeSelf(&componenttest.Executor{})
	if (binary == "") == (why == "") || binary != "" && binary != places.Link {
		t.Fatalf("upgraded to %q, %q", binary, why)
	}
	return why
}

// runs returns what the current macelium says its version is.
func runs(t *testing.T, places Places) string {
	t.Helper()
	out, err := exec.Command(places.Link, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("the macelium installed doesn't run: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func installedVersions(t *testing.T, places Places) string {
	t.Helper()
	entries, err := os.ReadDir(places.Versions)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func TestEachUpgradeKeepsTheVersionItReplacesAlone(t *testing.T) {
	p, places := serve(t), placesIn(t.TempDir())
	for _, v := range []struct{ from, to, left string }{
		{"1.0.0", "1.9.0", "1.9.0"}, {"1.9.0", "1.10.0", "1.10.0 1.9.0"}, {"1.10.0", "2.0.0", "1.10.0 2.0.0"},
	} {
		componenttest.Write(t, filepath.Join(places.Versions, ".new.killed/macelium"), "")
		p.publish(v.to, archived(t, contents(v.to)))
		if why := upgrade(t, places, v.from, v.to); why != "" {
			t.Fatal(why)
		}
		if got := runs(t, places); got != "macelium "+v.to {
			t.Errorf("runs %s, want %s", got, v.to)
		}
		if got := installedVersions(t, places); got != v.left {
			t.Errorf("after %s, there are %s, want %s", v.to, got, v.left)
		}
	}
}

func TestAReleaseNoNewerIsNotOffered(t *testing.T) {
	p := serve(t)
	p.publish("1.9.0", nil)
	for _, version := range []string{"1.9.0", "1.10.0"} {
		if r, err := NewUpgrader(placesIn(t.TempDir()), version).SelfRelease(); err != nil || r.Newer != "" {
			t.Errorf("%s: offers %+v, %v", version, r, err)
		}
	}
}

func TestALatestReleaseThatCantBeReadIsAnError(t *testing.T) {
	p := serve(t)
	p.latest = "gone"
	if _, err := NewUpgrader(placesIn(t.TempDir()), "1.0.0").SelfRelease(); err == nil {
		t.Error("no error")
	}
}

func TestAnUpgradeThatFailsLeavesTheMaceliumThatRuns(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(t *testing.T, p *published, places Places)
		why   string
	}{
		"download": {func(_ *testing.T, p *published, _ Places) {
			delete(p.files, "/releases/download/v2.0.0/"+archiveName)
		}, "404 Not Found"},
		"checksums": {func(_ *testing.T, p *published, _ Places) {
			delete(p.files, "/releases/download/v2.0.0/checksums.txt")
		}, "404 Not Found"},
		"check": {func(_ *testing.T, p *published, _ Places) {
			p.files["/releases/download/v2.0.0/"+archiveName] = []byte("damaged")
		}, "the download doesn't match the release's checksums"},
		"unpacking": {func(t *testing.T, p *published, _ Places) {
			whole := archived(t, contents("2.0.0"))
			p.publish("2.0.0", whole[:len(whole)/2])
		}, "the download could not be unpacked"},
		"a path out of the folder": {func(t *testing.T, p *published, _ Places) {
			p.publish("2.0.0", archived(t, map[string]string{"../macelium": ""}))
		}, "which is not a file of a release"},
		"a macelium that doesn't run": {func(t *testing.T, p *published, _ Places) {
			files := contents("2.0.0")
			files["macelium"] = script("exit 1")
			p.publish("2.0.0", archived(t, files))
		}, "macelium 2.0.0 doesn't run here"},
		"a chezmoi that doesn't run": {func(t *testing.T, p *published, _ Places) {
			files := contents("2.0.0")
			files["chezmoi"] = script("exit 1")
			p.publish("2.0.0", archived(t, files))
		}, "the chezmoi of macelium 2.0.0 doesn't run here"},
		"the link": {func(t *testing.T, _ *published, places Places) {
			if os.Geteuid() == 0 {
				t.Skip("root can write to any folder")
			}
			bin := filepath.Dir(places.Link)
			if err := os.Chmod(bin, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(bin, 0o755) })
		}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			p, places := serve(t), placesIn(t.TempDir())
			p.publish("1.0.0", archived(t, contents("1.0.0")))
			if why := upgrade(t, places, "0.9.0", "1.0.0"); why != "" {
				t.Fatal(why)
			}
			p.publish("2.0.0", archived(t, contents("2.0.0")))
			c.spoil(t, p, places)
			if why := upgrade(t, places, "1.0.0", "2.0.0"); !strings.Contains(why, c.why) {
				t.Errorf("says %q, want %q", why, c.why)
			}
			if got := runs(t, places); got != "macelium 1.0.0" {
				t.Errorf("runs %s", got)
			}
			if left, _ := filepath.Glob(filepath.Join(places.Versions, ".new.*")); len(left) > 0 {
				t.Errorf("left %s", left)
			}

			// Once what was wrong is right, it upgrades.
			_ = os.Chmod(filepath.Dir(places.Link), 0o755)
			p.publish("2.0.0", archived(t, contents("2.0.0")))
			if why := upgrade(t, places, "1.0.0", "2.0.0"); why != "" || runs(t, places) != "macelium 2.0.0" {
				t.Errorf("then %q, running %s", why, runs(t, places))
			}
		})
	}
}

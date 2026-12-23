// Package release installs macelium's own releases for one user, where no
// package manager does. install.sh installs the same way, and the two agree on
// the layout: each version in a folder of its own, holding macelium and the
// chezmoi it runs, and one link, which says which version is current. A
// version is put in its folder whole, and made current by one rename of the
// link, so whatever fails leaves the version there was.
package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/versions"
)

// URL is where macelium's releases are published.
var URL = "https://github.com/dbaggott/macelium/releases"

// How long to wait for the latest release's version, and for a download.
const (
	checkTimeout    = 10 * time.Second
	downloadTimeout = 10 * time.Minute
)

// Places are the folder that holds a folder for each version, and the link to
// the current version's macelium.
type Places struct{ Versions, Link string }

// Upgrader upgrades a macelium installed at its places.
type Upgrader struct {
	places  Places
	version string
	// newer is the release SelfRelease found.
	newer string
}

var _ component.SelfUpgrader = (*Upgrader)(nil)

// NewUpgrader returns the upgrader of the macelium running, whose version is
// version.
func NewUpgrader(places Places, version string) *Upgrader {
	return &Upgrader{places: places, version: version}
}

// UpdateReleases does nothing: SelfRelease reads the releases themselves.
func (u *Upgrader) UpdateReleases() (failed string) { return "" }

// HoldSelfBack does nothing: no other upgrade of the run includes macelium.
func (u *Upgrader) HoldSelfBack() {}

// SelfRelease reads the latest release's version.
func (u *Upgrader) SelfRelease() (component.Release, error) {
	latest, err := latest()
	if err != nil {
		return component.Release{}, err
	}
	r := component.Release{Installed: u.version}
	if order, ok := versions.Compare(latest, u.version); ok && order > 0 {
		r.Newer, u.newer = latest, latest
	}
	return r, nil
}

// UpgradeSelf installs the release SelfRelease found, makes it current, and
// deletes the versions but it and the one running.
func (u *Upgrader) UpgradeSelf(x component.Executor) (binary, why string) {
	x.UI().Step("Installing macelium " + u.newer)
	if err := u.install(u.newer); err != nil {
		return "", "macelium was not upgraded: " + err.Error()
	}
	return u.places.Link, ""
}

func (u *Upgrader) install(version string) error {
	folder := filepath.Join(u.places.Versions, version)
	// It is there when only the link failed last time.
	if check(folder, version) != nil {
		if err := u.unpack(version, folder); err != nil {
			return err
		}
	}
	if err := u.makeCurrent(folder); err != nil {
		return err
	}
	u.prune(version, u.version)
	return nil
}

// unpack downloads version, checks it, and puts it at folder.
func (u *Upgrader) unpack(version, folder string) error {
	archive, err := download(version)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(u.places.Versions, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(u.places.Versions, ".new.")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := extract(archive, staging); err != nil {
		return fmt.Errorf("the download could not be unpacked: %w", err)
	}
	if err := os.Chmod(staging, 0o755); err != nil {
		return err
	}
	if err := check(staging, version); err != nil {
		return err
	}
	// What is there, if anything, doesn't run.
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	return os.Rename(staging, folder)
}

// makeCurrent has the link name folder's macelium.
func (u *Upgrader) makeCurrent(folder string) error {
	if err := os.MkdirAll(filepath.Dir(u.places.Link), 0o755); err != nil {
		return err
	}
	link := fmt.Sprintf("%s.new.%d", u.places.Link, os.Getpid())
	_ = os.Remove(link)
	if err := os.Symlink(filepath.Join(folder, "macelium"), link); err != nil {
		return err
	}
	if err := os.Rename(link, u.places.Link); err != nil {
		_ = os.Remove(link)
		return err
	}
	return nil
}

// prune deletes everything in the versions' folder but the versions kept,
// what an upgrade that was killed left included. One it can't delete is only
// space, and the next upgrade tries again.
func (u *Upgrader) prune(kept ...string) {
	entries, _ := os.ReadDir(u.places.Versions)
	for _, e := range entries {
		if e.Name() != kept[0] && e.Name() != kept[1] {
			_ = os.RemoveAll(filepath.Join(u.places.Versions, e.Name()))
		}
	}
}

// check returns why the release in folder isn't one of version that runs here.
func check(folder, version string) error {
	out, status := run.Capture(nil, filepath.Join(folder, "macelium"), "--version")
	if status != 0 || out != "macelium "+version {
		return fmt.Errorf("macelium %s doesn't run here: %s", version, run.OneLine(out))
	}
	if out, ok := chezmoi.Runs(filepath.Join(folder, chezmoi.Name)); !ok {
		return fmt.Errorf("the chezmoi of macelium %s doesn't run here: %s", version, run.OneLine(out))
	}
	return nil
}

var tagURL = regexp.MustCompile(`/releases/tag/v([0-9]+\.[0-9]+\.[0-9]+)$`)

// latest returns the latest release's version, from the address GitHub
// redirects to, which its API's limits don't apply to.
func latest() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	resp, err := request(ctx, http.MethodHead, URL+"/latest")
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	m := tagURL.FindStringSubmatch(resp.Request.URL.Path)
	if m == nil {
		return "", errors.New(URL + "/latest names no release")
	}
	return m[1], nil
}

func request(ctx context.Context, method, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

// download returns version's archive for this machine, which matches the
// release's checksums.
func download(version string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	defer cancel()
	get := func(name string) ([]byte, error) {
		resp, err := request(ctx, http.MethodGet, URL+"/download/v"+version+"/"+name)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		return io.ReadAll(resp.Body)
	}
	sums, err := get("checksums.txt")
	if err != nil {
		return nil, err
	}
	name := "macelium_linux_" + runtime.GOARCH + ".tar.gz"
	archive, err := get(name)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(archive)
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name && f[0] == hex.EncodeToString(sum[:]) {
			return archive, nil
		}
	}
	return nil, errors.New("the download doesn't match the release's checksums")
}

// extract writes the files of a .tar.gz, which has no folders, to folder, and
// nothing outside it, whatever their names.
func extract(archive []byte, folder string) error {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	files := tar.NewReader(unzipped)
	for {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("it holds %s, which is not a file", h.Name)
		}
		if err := write(root, h.Name, h.FileInfo().Mode().Perm(), files); err != nil {
			return err
		}
	}
}

func write(root *os.Root, name string, mode os.FileMode, from io.Reader) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	return errors.Join(err, f.Close())
}

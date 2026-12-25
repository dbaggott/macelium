package app

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dbaggott/macelium/img"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/versions"
)

// The state repo holds two things: the user's state, which only the user's
// decisions change, and macelium's own files, in .macelium/, which Tend keeps
// equal to what the running macelium writes. The user's AGENTS.md and CLAUDE.md
// are written once, by setup in a new repo or by the first Tend of an existing
// one, and never again. README.md and the flow images it shows are kept up to
// date too, until the user edits the README, which its content hash tells.

//go:embed statedocs
var stateDocs embed.FS

// maceliumDir is the state repo's folder of macelium's own files.
const maceliumDir = ".macelium"

// userDocs are the user's files written once, by path in the state repo and
// in stateDocs.
var userDocs = []string{"AGENTS.md", "CLAUDE.md"}

// readme is the user's file Tend keeps up to date while its text still
// matches the hash macelium wrote into it.
const readme = "README.md"

// readmeHashMark is the template's line that receives the hash of the README's
// own text, and what the written line's hash is taken out to leave.
const readmeHashMark = "<!-- macelium:readme-hash -->"

// readmeHashLine matches the written README's hash line, with or without a
// hash.
var readmeHashLine = regexp.MustCompile(`(?m)^<!-- macelium:readme-hash(?: ([0-9a-f]{64}))? -->$`)

// readmeImages are the images the README shows, by path in the state repo and content.
var readmeImages = []stateFile{
	{"macelium-flow-dark.png", img.FlowDark},
	{"macelium-flow-light.png", img.FlowLight},
	{"macelium-way-dark.png", img.WayDark},
	{"macelium-way-light.png", img.WayLight},
}

// generatedDocs are macelium's files, by name in maceliumDir and in
// stateDocs' macelium folder.
var generatedDocs = []string{"README.md", "AGENTS.md"}

// versionMark is where a generated file's text names the version that wrote
// it.
const versionMark = "{{version}}"

// stamped matches each place a generated file names the version that wrote
// it: its first line, and its links to macelium's docs at that version's tag.
var stamped = regexp.MustCompile(`(Written by macelium |github\.com/dbaggott/macelium/blob/v)([^,\s/]+)`)

// stampLine matches the first line's stamp, the version it names.
var stampLine = regexp.MustCompile(`\A> Written by macelium ([^,\s]+)`)

// release is "true" in a release's build, which .goreleaser.yaml sets; a
// build from a checkout, whatever version it names, is a development build.
var release string

// releaseBuild reports whether this is a release's build. Tend writes
// nothing for a development build, so that a build of unreleased text never
// writes a real state repo.
var releaseBuild = func() bool { return release == "true" }

// tendPushTimeout bounds Tend's push.
var tendPushTimeout = 30 * time.Second

// stateDoc returns the file at path in stateDocs.
func stateDoc(path string) string {
	data, err := stateDocs.ReadFile("statedocs/" + path)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// generatedDoc returns macelium's file name, as version writes it.
func generatedDoc(name, version string) string {
	return strings.ReplaceAll(stateDoc("macelium/"+name), versionMark, version)
}

// readmeHashOf returns the hex SHA-256 of text.
func readmeHashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// readmeHashIn returns the hash a written README names, "" when it names none.
func readmeHashIn(text string) string {
	m := readmeHashLine.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1]
}

// readmeWithoutHash returns text as the template has it, its hash line
// emptied, so that the same hash is taken from either.
func readmeWithoutHash(text string) string {
	return readmeHashLine.ReplaceAllString(text, readmeHashMark)
}

// userReadme returns README.md as this macelium writes it, hash included.
func userReadme() string {
	template := stateDoc(readme)
	return strings.Replace(template, readmeHashMark, "<!-- macelium:readme-hash "+readmeHashOf(template)+" -->", 1)
}

// withoutStamp returns a generated file's text with the version that wrote
// it taken out, which is what tells one text from another.
func withoutStamp(text string) string {
	return stamped.ReplaceAllString(text, "${1}"+versionMark)
}

// stampOf returns the version a generated file's first line names, "" when
// it names none.
func stampOf(text string) string {
	m := stampLine.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1]
}

// tend is Tend: it brings macelium's own files in the state repo, in
// .macelium/, up to what this macelium writes, committing and pushing them
// alone. Its input is Connect's result, and it passes on nothing another
// phase reads: what it did is recorded in tended, and a failure is a warning.
// It never stops the run.
func (r *Run) tend() {
	if !r.current {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			r.tendFailed(fmt.Errorf("%v", p), "", "")
		}
	}()
	files, skipped := r.tendFiles()
	if skipped != "" {
		r.tended = "skipped:" + skipped
		return
	}
	// Unsigned: a signer can wait for an approval that nobody is there to give.
	err := r.publishStateFiles(files, "update its files for "+r.Version, tendPushTimeout, true)
	var failed *stateFilesError
	switch {
	case errors.As(err, &failed) && failed.kept:
		r.tendFailed(failed.err, failed.printed, "could not push or undo the commit")
	case errors.As(err, &failed):
		r.tendFailed(failed.err, failed.printed, "")
	case err != nil:
		r.tendFailed(err, "", "")
	default:
		r.tended = "tended"
		r.record("Tend: updated " + maceliumDir + " for " + r.Version)
		r.say("Updated macelium's files in " + r.stateRepoName() + " for " + r.Version + ".")
	}
}

// tendFailed records that Tend failed for err, with what it printed, and
// warns of it, after what, unless it is "", which says what it left.
func (r *Run) tendFailed(err error, printed, what string) {
	r.tended = "failed"
	lines := []string{"Tend failed: " + err.Error()}
	if printed = strings.TrimSpace(printed); printed != "" {
		lines = append(lines, strings.Split(printed, "\n")...)
	}
	r.record(lines...)
	why := strings.SplitN(err.Error(), "\n", 2)[0]
	if what != "" {
		why = what + ": " + why
	}
	line := "could not update macelium's files in " + r.stateRepoName() + ": " + why
	if r.stepLog != "" {
		line += " (see " + r.tilde(r.stepLog) + ")"
	}
	r.warn(line)
}

// tendFiles returns the files Tend writes, by path in the state repo, or
// why it writes none.
func (r *Run) tendFiles() (files map[string][]byte, skipped string) {
	if !releaseBuild() {
		return nil, "dev"
	}
	if info, err := os.Lstat(filepath.Join(r.repo, maceliumDir)); err == nil && !info.IsDir() {
		return nil, "not-a-folder"
	}
	files = map[string][]byte{}
	for _, name := range generatedDocs {
		rel := filepath.Join(maceliumDir, name)
		want := generatedDoc(name, r.Version)
		path := filepath.Join(r.repo, rel)
		// What it writes through must be a file of the checkout's own.
		if info, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			files[rel] = []byte(want)
			continue
		} else if err != nil || !info.Mode().IsRegular() {
			return nil, "not-a-file"
		}
		have, err := os.ReadFile(path)
		if err != nil {
			return nil, "unreadable"
		}
		// A stamp that doesn't parse is older.
		if order, ok := versions.Compare(stampOf(string(have)), r.Version); ok && order > 0 {
			return nil, "newer"
		}
		if withoutStamp(string(have)) != withoutStamp(want) {
			files[rel] = []byte(want)
		}
	}
	if skipped := r.addUserFiles(files); skipped != "" {
		return nil, skipped
	}
	if len(files) == 0 {
		return nil, "up-to-date"
	}
	if reason := r.cannotTend(); reason != "" {
		return nil, reason
	}
	return files, ""
}

// addUserFiles adds to files the user's files that Tend writes: the docs it
// seeds on its first run where they are missing, and README.md and the flow
// images it shows while the README is still macelium's. It returns why the
// checkout can't take them, "" when it can.
func (r *Run) addUserFiles(files map[string][]byte) string {
	if filepath.Clean(dotfiles.SourceDir(r.repo)) == filepath.Clean(r.repo) {
		return ""
	}
	if r.firstTend() {
		for _, rel := range userDocs {
			if r.missing(rel) {
				files[rel] = []byte(stateDoc(rel))
			}
		}
	}
	if !r.readmeOurs() {
		return ""
	}
	want := userReadme()
	if have, err := os.ReadFile(filepath.Join(r.repo, readme)); err != nil || string(have) != want {
		files[readme] = []byte(want)
	}
	for _, image := range readmeImages {
		path := filepath.Join(r.repo, image.path)
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			files[image.path] = image.content
		case err != nil:
			return "unreadable"
		case !info.Mode().IsRegular():
			return "not-a-file"
		default:
			have, err := os.ReadFile(path)
			if err != nil {
				return "unreadable"
			}
			if !bytes.Equal(have, image.content) {
				files[image.path] = image.content
			}
		}
	}
	return ""
}

// readmeOurs reports whether README.md is macelium's to write: it is missing
// from the checkout without an uncommitted deletion, or it is a regular file
// whose text still matches the hash macelium wrote into it.
func (r *Run) readmeOurs() bool {
	path := filepath.Join(r.repo, readme)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return r.missing(readme)
	}
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	hash := readmeHashIn(string(data))
	return hash != "" && readmeHashOf(readmeWithoutHash(string(data))) == hash
}

// cannotTend returns why the checkout can't take Tend's commit now, "" when
// it can: its fetch failed; it has commits its upstream lacks, which a push
// would carry, or lacks commits its upstream has; .macelium/ has changes
// never committed; anything is staged; or no author can be had without
// asking.
func (r *Run) cannotTend() string {
	for _, c := range r.checkTable() {
		if c.FetchFailed {
			return "fetch-failed"
		}
	}
	counts, status := run.Output("git", "-C", r.repo, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	ahead, behind, _ := strings.Cut(counts, "\t")
	switch {
	case status != 0:
		return "no-upstream"
	case ahead != "0":
		return "unpushed"
	case behind != "0":
		return "behind"
	}
	if dirty, err := staterepo.Uncommitted(r.repo, []string{maceliumDir}); err != nil || len(dirty) > 0 {
		return "uncommitted"
	}
	if staged, status := run.Output("git", "-C", r.repo, "diff", "--cached", "--name-only"); status != 0 || staged != "" {
		return "staged"
	}
	if name, email := staterepo.SharedAuthor(r.repo); name == "" || email == "" {
		return "no-author"
	}
	return ""
}

// firstTend reports whether no commit of the checkout has ever held
// .macelium/, so that Tend has never written it there.
func (r *Run) firstTend() bool {
	out, status := run.Output("git", "-C", r.repo, "rev-list", "-1", "HEAD", "--", maceliumDir)
	return status == 0 && out == ""
}

// missing reports whether the state repo lacks the file at rel, relative to
// it: it is neither in the checkout nor deleted there and not committed.
func (r *Run) missing(rel string) bool {
	if _, err := os.Lstat(filepath.Join(r.repo, rel)); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	dirty, err := staterepo.Uncommitted(r.repo, []string{rel})
	return err == nil && len(dirty) == 0
}

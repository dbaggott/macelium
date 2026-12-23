package forge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
)

// GitHub is github.com, through gh. api reads a REST API path, failing with
// an *apiError for an HTTP error, and login returns the account gh is
// signed in as; both are fields so tests can feed recorded responses.
type GitHub struct {
	api   func(path string) ([]byte, error)
	login func() (string, error)
}

var gitHub = &GitHub{api: ghAPI}

const gitHubHost = "github.com"

var (
	gitHubPath     = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	gitHubUsername = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	httpStatus     = regexp.MustCompile(`\(HTTP ([0-9]{3})\)`)
)

func isGitHub(host string) bool { return strings.EqualFold(host, gitHubHost) }

func (g *GitHub) Host() string { return gitHubHost }

func (g *GitHub) ValidPath(path string) bool { return gitHubPath.MatchString(path) }

// SameRepo compares paths in any case, as GitHub does.
func (g *GitHub) SameRepo(a, b string) bool { return strings.EqualFold(a, b) }

func (g *GitHub) CloneURL(path string) string { return "https://" + gitHubHost + "/" + path }

func (g *GitHub) ValidUsername(s string) bool { return gitHubUsername.MatchString(s) }

// SameLogin compares account names in any case, as GitHub does.
func (g *GitHub) SameLogin(a, b string) bool { return strings.EqualFold(a, b) }

func (g *GitHub) SignUpURL() string { return "https://" + gitHubHost + "/signup" }

func (g *GitHub) HasCLI() bool { return run.Lookable("gh") }

func (g *GitHub) SignedIn() bool {
	_, status := run.Capture(nil, "gh", "auth", "status", "--hostname", gitHubHost)
	return status == 0
}

func (g *GitHub) Login() (string, error) {
	if g.login != nil {
		return g.login()
	}
	login, status := run.Output("gh", "api", "--hostname", gitHubHost, "user", "--jq", ".login")
	if status != 0 || login == "" {
		return "", errors.New("gh api user did not say who is signed in")
	}
	return login, nil
}

// SignIn runs gh's browser sign-in when gh is signed out, or for another,
// then gh auth setup-git. Signing in per repo, it runs no setup-git, and gives
// the sign-in, which offers to do the same, a global git config of its own.
func (g *GitHub) SignIn(t Terminal, another bool) error {
	if another || !g.SignedIn() {
		cmd := exec.Command("gh", "auth", "login", "--hostname", gitHubHost, "--git-protocol", "https", "--web")
		if tty, err := os.Open("/dev/tty"); err == nil {
			defer tty.Close()
			cmd.Stdin = tty
		}
		cmd.Stdout, cmd.Stderr = t.Out, t.Err
		if signInPerRepo {
			dir, err := os.MkdirTemp("", "macelium-sign-in-")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(dir) }()
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "gitconfig"))
		}
		if cmd.Run() != nil {
			return errors.New("gh auth login failed")
		}
	}
	if signInPerRepo {
		return nil
	}
	if onTerminal(t, "gh", "auth", "setup-git", "--hostname", gitHubHost) != nil {
		return errors.New("gh auth setup-git failed")
	}
	return nil
}

// GitConfig names gh as gh auth setup-git does, by its path, after an empty
// helper, which has git drop those it had.
func (g *GitHub) GitConfig() []string {
	if !signInPerRepo {
		return nil
	}
	gh, err := exec.LookPath("gh")
	if err != nil || !g.SignedIn() {
		return nil
	}
	helper := g.HelperKey() + "="
	return []string{helper, helper + "!'" + strings.ReplaceAll(gh, "'", `'\''`) + signInHelperEnd}
}

// signInHelperEnd ends the helper GitConfig gives, after gh's path.
const signInHelperEnd = "' auth git-credential"

func (g *GitHub) HelperKey() string { return "credential.https://" + gitHubHost + ".helper" }

func (g *GitHub) IsSignInHelper(value string) bool {
	return strings.HasPrefix(value, "!'") && strings.HasSuffix(value, signInHelperEnd)
}

func (g *GitHub) ReadRefs(path string, anonymous bool) (string, bool) {
	args := []string{"ls-remote", g.CloneURL(path)}
	config := g.GitConfig
	if anonymous {
		config = func() []string { return []string{"credential.helper="} }
	}
	for _, c := range slices.Backward(config()) {
		args = append([]string{"-c", c}, args...)
	}
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	return string(out), err == nil
}

// Lookup asks gh repo view, naming the host, as gh otherwise takes
// GH_HOST's. Only gh's not-found error means there is no repo.
func (g *GitHub) Lookup(path string) (Repo, error) {
	name := gitHubHost + "/" + path
	out, errs, status := run.Split("gh", "repo", "view", name, "--json", "isEmpty,visibility")
	if status != 0 {
		if strings.Contains(errs, "Could not resolve to a Repository") {
			return Repo{}, ErrNotFound
		}
		return Repo{}, &Failure{Command: "gh repo view " + name, Output: strings.TrimSpace(out + "\n" + errs)}
	}
	var view struct {
		IsEmpty    bool   `json:"isEmpty"`
		Visibility string `json:"visibility"`
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return Repo{}, &Failure{Command: "gh repo view " + name, Output: out}
	}
	return Repo{Empty: view.IsEmpty, Visibility: strings.ToUpper(view.Visibility)}, nil
}

func (g *GitHub) Create(t Terminal, path string, public bool) error {
	visibility := "--private"
	if public {
		visibility = "--public"
	}
	if onTerminal(t, "gh", "repo", "create", path, visibility) != nil {
		return errors.New("gh repo create " + path + " failed")
	}
	return nil
}

// Account reads gh's account: its name, and its no-reply email.
func (g *GitHub) Account() (name, email string, err error) {
	if !run.Lookable("gh") || !g.SignedIn() {
		return "", "", errors.New("gh is not signed in")
	}
	out, status := run.Output("gh", "api", "--hostname", gitHubHost, "user")
	if status != 0 {
		return "", "", errors.New("gh api user failed")
	}
	var user struct {
		Name  *string `json:"name"`
		ID    any     `json:"id"`
		Login *string `json:"login"`
	}
	if err := json.Unmarshal([]byte(out), &user); err != nil {
		return "", "", err
	}
	if user.Name != nil {
		name = *user.Name
	}
	if user.ID != nil && user.Login != nil {
		email = fmt.Sprintf("%v+%s@users.noreply.github.com", jsonNumber(user.ID), *user.Login)
	}
	return name, email, nil
}

func jsonNumber(v any) string {
	if f, ok := v.(float64); ok {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprint(v)
}

// onTerminal runs a command with the process's stdin, which its prompts
// read, and t's output.
func onTerminal(t Terminal, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, t.Out, t.Err
	return cmd.Run()
}

// apiError is an HTTP error a REST API read got.
type apiError struct{ status int }

func (e *apiError) Error() string { return "HTTP " + strconv.Itoa(e.status) }

// ghAPI reads a REST API path with gh api.
func ghAPI(path string) ([]byte, error) {
	out, errs, status := run.Split("gh", "api", "--hostname", gitHubHost, path)
	if status == 0 {
		return []byte(out), nil
	}
	if m := httpStatus.FindStringSubmatch(errs); m != nil {
		n, _ := strconv.Atoi(m[1])
		return nil, &apiError{n}
	}
	return nil, errors.New(run.Failure("gh api "+path, errs, status))
}

// notFound reports whether a read failed with a 404.
func notFound(err error) bool {
	var e *apiError
	return errors.As(err, &e) && e.status == 404
}

// PushBlockers reads both of GitHub's protection systems: classic branch
// protection, which only an admin can read, and rulesets. Only the read of
// the repo failing stops the check; a part that can't be read, such as
// classic protection for anyone but an admin, adds nothing. Classic
// protection's push restrictions are left to the push, since whether they
// block needs team and app membership.
func (g *GitHub) PushBlockers(path, branch string) ([]Blocker, error) {
	repoPath := "repos/" + path
	body, err := g.api(repoPath)
	if err != nil {
		return nil, err
	}
	var repo struct {
		Archived    bool `json:"archived"`
		Permissions *struct {
			Admin bool `json:"admin"`
			Push  bool `json:"push"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(body, &repo); err != nil {
		return nil, err
	}
	if repo.Permissions == nil {
		return nil, errors.New("GitHub gave no permissions for " + path)
	}
	var blockers []Blocker
	if repo.Archived {
		blockers = append(blockers, Blocker{"The repo is archived.", "Unarchive it in Settings → General."})
	}
	if !repo.Permissions.Push {
		account := "Your GitHub account"
		if login, err := g.Login(); err == nil {
			account += " (" + login + ")"
		}
		blockers = append(blockers, Blocker{account + " can't push to it.", "Ask the owner for write access, or run macelium setup with a repo you can push to."})
	}
	b := url.PathEscape(branch)
	_, err = g.api(repoPath + "/branches/" + b)
	exists := !notFound(err)
	if exists {
		blockers = append(blockers, g.classicBlockers(repoPath+"/branches/"+b+"/protection", branch, repo.Permissions.Admin)...)
	}
	return append(blockers, g.rulesetBlockers(repoPath, branch, exists)...), nil
}

// classicBlockers reads the branch's classic protection. An admin is held
// to its rules only when enforce_admins is on.
func (g *GitHub) classicBlockers(path, branch string, admin bool) []Blocker {
	body, err := g.api(path)
	if err != nil {
		return nil
	}
	var p struct {
		Reviews       *struct{} `json:"required_pull_request_reviews"`
		StatusChecks  *struct{} `json:"required_status_checks"`
		EnforceAdmins enabled   `json:"enforce_admins"`
		Lock          enabled   `json:"lock_branch"`
		Signatures    enabled   `json:"required_signatures"`
	}
	if json.Unmarshal(body, &p) != nil {
		return nil
	}
	if admin && !p.EnforceAdmins.Enabled {
		return nil
	}
	fix := func(setting, after string) string {
		fix := "In the repo's Settings → Branches, edit " + branch + `'s rule and clear "` + setting + `"`
		if admin {
			fix += `, or clear "Do not allow bypassing the above settings"`
		}
		return fix + "." + after
	}
	var blockers []Blocker
	if p.Reviews != nil {
		blockers = append(blockers, Blocker{branch + " requires a pull request (branch protection).", fix("Require a pull request before merging", "")})
	}
	if p.StatusChecks != nil {
		blockers = append(blockers, Blocker{branch + " requires status checks to pass (branch protection).", fix("Require status checks to pass before merging", "")})
	}
	if p.Lock.Enabled {
		blockers = append(blockers, Blocker{branch + " is locked (branch protection).", fix("Lock branch", "")})
	}
	if p.Signatures.Enabled {
		blockers = append(blockers, Blocker{branch + " requires signed commits (branch protection).", fix("Require signed commits", " macelium's commits are unsigned.")})
	}
	return blockers
}

type enabled struct {
	Enabled bool `json:"enabled"`
}

// rulesetRules are the ruleset rules that refuse a direct push, by type,
// each with how its reason ends after the branch's name.
var rulesetRules = map[string]string{
	"pull_request":           "requires a pull request",
	"required_status_checks": "requires status checks to pass",
	"update":                 "restricts updates",
	"required_signatures":    "requires signed commits",
	"merge_queue":            "requires a merge queue",
	"creation":               "doesn't exist yet, and creating it is restricted",
}

// rulesetBlockers reads the rules that apply to the branch, each naming its
// ruleset, and keeps those the signed-in account can't bypass: a ruleset is
// bypassed when its current_user_can_bypass is always, or exempt, which
// skips its rules for the account. pull_requests_only still refuses a
// direct push, and a ruleset that can't be read, or whose value is any
// other, counts as blocking. A rule about creating the branch applies only
// when it doesn't exist, and one restricting updates only when it does.
func (g *GitHub) rulesetBlockers(repoPath, branch string, exists bool) []Blocker {
	body, err := g.api(repoPath + "/rules/branches/" + url.PathEscape(branch) + "?per_page=100")
	if err != nil {
		return nil
	}
	var rules []struct {
		Type      string `json:"type"`
		RulesetID int64  `json:"ruleset_id"`
	}
	if json.Unmarshal(body, &rules) != nil {
		return nil
	}
	type ruleset struct {
		name     string
		bypassed bool
	}
	rulesets := map[int64]ruleset{}
	read := func(id int64) ruleset {
		if r, ok := rulesets[id]; ok {
			return r
		}
		r := ruleset{name: "#" + strconv.FormatInt(id, 10)}
		if body, err := g.api(repoPath + "/rulesets/" + strconv.FormatInt(id, 10)); err == nil {
			var got struct {
				Name   string `json:"name"`
				Bypass string `json:"current_user_can_bypass"`
			}
			if json.Unmarshal(body, &got) == nil {
				if got.Name != "" {
					r.name = got.Name
				}
				r.bypassed = got.Bypass == "always" || got.Bypass == "exempt"
			}
		}
		rulesets[id] = r
		return r
	}
	var blockers []Blocker
	for _, rule := range rules {
		reason, ok := rulesetRules[rule.Type]
		if !ok || rule.Type == "creation" && exists || rule.Type == "update" && !exists {
			continue
		}
		r := read(rule.RulesetID)
		if r.bypassed {
			continue
		}
		fix := `In Settings → Rules → Rulesets, edit "` + r.name + `" and remove that rule, or add yourself to its bypass list.`
		if rule.Type == "required_signatures" {
			fix += " macelium's commits are unsigned."
		}
		blockers = append(blockers, Blocker{branch + " " + reason + ` (ruleset "` + r.name + `").`, fix})
	}
	return blockers
}

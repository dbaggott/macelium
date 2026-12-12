// Package repo is the component for the checkout itself: the commits its
// upstream has that it lacks.
package repo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "repo"

// An unattended run, the scheduled check's, can start before the network is
// back on wake, so it retries the fetch; a run by hand fetches once.
const unattendedFetchAttempts = 3

// fetchRetry is how long a fetch waits before trying again.
var fetchRetry = 30 * time.Second

type Component struct {
	behind   component.Check
	upstream string
}

var (
	_ component.Updater    = (*Component)(nil)
	_ component.Summarizer = (*Component)(nil)
)

func New() component.Component { return &Component{} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Checkout }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.behind} }
func (c *Component) Warnings() []string         { return nil }

// Check fetches the checkout, then lists the commits it lacks.
func (c *Component) Check(env *component.Env, _ bool) {
	c.behind = component.Check{Name: "behind"}
	if env.Repo == "" {
		c.behind.Fail(env.RepoDetail)
		return
	}
	attempts := 1
	if env.Unattended {
		attempts = unattendedFetchAttempts
	}
	if c.fetch(env, attempts) {
		c.checkBehind(env)
	}
}

// fetch fetches the checkout, making up to attempts attempts. It fails,
// with the behind check's error set, when every attempt does.
func (c *Component) fetch(env *component.Env, attempts int) bool {
	for attempt := 1; ; attempt++ {
		// With no remote named, fetch takes the one the branch's upstream is
		// on.
		out, status := run.Capture(nil, "git", "-C", env.Repo, "fetch", "--quiet")
		if status == 0 {
			return true
		}
		if attempt >= attempts {
			c.behind.Fail(run.Failure("git fetch", out, status))
			c.behind.FetchFailed = true
			return false
		}
		time.Sleep(fetchRetry)
	}
}

func (c *Component) checkBehind(env *component.Env) {
	c.behind = component.Check{Name: "behind"}
	out, status := run.Capture(nil, "git", "-C", env.Repo, "rev-parse", "--abbrev-ref", "@{upstream}")
	if status != 0 {
		c.behind.Fail(run.Failure("git rev-parse --abbrev-ref @{upstream}", out, status))
		return
	}
	c.upstream = out
	out, status = run.Capture(nil, "git", "-C", env.Repo, "log", "--oneline", "HEAD..@{upstream}")
	if status != 0 {
		c.behind.Fail(run.Failure("git log HEAD..@{upstream}", out, status))
		return
	}
	var items []component.Item
	if out != "" {
		// The full hashes key the items: an abbreviation lengthens as the
		// repo grows.
		hashes, status := run.Capture(nil, "git", "-C", env.Repo, "rev-list", "HEAD..@{upstream}")
		lines := strings.Split(out, "\n")
		full := strings.Split(hashes, "\n")
		if status != 0 || len(full) != len(lines) {
			c.behind.Fail(run.Failure("git rev-list HEAD..@{upstream}", hashes, status))
			return
		}
		for i, line := range lines {
			items = append(items, component.Item{
				Component: name, Kind: component.Behind, Key: "repo:commit:" + full[i],
				Current: "not in HEAD", Declared: "in " + c.upstream, Source: env.Repo, Summary: line,
			})
		}
	}
	c.behind.Found(items)
}

func (c *Component) Diff(*component.Env) ([]component.Section, []string) {
	return []component.Section{{Title: "Repo: commits the checkout lacks", Lines: component.Summaries(c.behind.Items)}}, nil
}

func commitsPhrase(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

// Summary says how far behind its upstream the checkout is, when it is.
func (c *Component) Summary() string {
	if n := len(c.behind.Items); n > 0 {
		return fmt.Sprintf(" Behind %s by %s.", c.upstream, commitsPhrase(n))
	}
	return ""
}

// Behind reports whether the last check found commits the checkout lacks.
func (c *Component) Behind() bool { return len(c.behind.Items) > 0 }

// Update fast-forwards the checkout to its upstream, as the last check
// fetched it, when it is behind, then checks it again: with ask, once the
// operator agrees.
func (c *Component) Update(x component.Executor, env *component.Env, ask bool) (bool, error) {
	if !c.Behind() {
		return false, nil
	}
	if ask {
		fmt.Fprintf(x.Out(), "\n%s has %s this Mac doesn't have yet:\n", env.RepoName, commitsPhrase(len(c.behind.Items)))
		fmt.Fprintln(x.Out(), component.Indent(strings.Join(component.Summaries(c.behind.Items), "\n")))
		if !x.Confirm("Pull them now?", true) {
			return false, component.ErrDeclined
		}
	}
	if err := c.FastForward(env); err != nil {
		return false, err
	}
	return true, nil
}

// FastForward brings the checkout to its upstream, as the last check fetched
// it, then checks it again.
func (c *Component) FastForward(env *component.Env) error {
	if out, status := run.Capture(nil, "git", "-C", env.Repo, "merge", "--ff-only", "@{upstream}"); status != 0 {
		return errors.New(out)
	}
	c.checkBehind(env)
	return nil
}

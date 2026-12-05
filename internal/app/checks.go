package app

import (
	"sync"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/term"
)

// env returns what the components read about this run.
func (s *Session) env() *component.Env {
	f := s.outFile()
	return &component.Env{
		Home: s.home, Repo: s.repo, RepoDetail: s.repoDetail, RepoName: s.shownRepoName(),
		Brewfile: s.stateBrewfile, Settings: s.stateSettings, Apps: s.stateApps,
		StateDir: s.stateDir(), Color: f != nil && term.IsTerminal(f),
		Unattended: s.unattended, AfterBootstrap: s.afterBootstrap,
	}
}

// runChecks runs the checks of the components in the stages given, at
// once, then takes their warnings in registry order. full also runs what
// only the full plan shows.
func (s *Session) runChecks(full bool, stages ...component.Stage) {
	env := s.env()
	var run []component.Component
	for _, c := range s.components {
		for _, stage := range stages {
			if c.Stage() == stage {
				run = append(run, c)
			}
		}
	}
	var wg sync.WaitGroup
	for _, c := range run {
		wg.Go(func() { c.Check(env, full) })
	}
	wg.Wait()
	for _, c := range run {
		for _, w := range c.Warnings() {
			s.warn(w)
		}
	}
}

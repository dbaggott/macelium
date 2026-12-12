package app

// Run is one run of a command, which each of its phases gets: what each phase
// produced for the next, and the run's report.
type Run struct {
	*Session
	report

	// connected is set once this run has connected this Mac to the state repo,
	// checkoutMoved once it has pulled, pushed or undone commits, or regenerated
	// chezmoi's config, and selfOffered once it has settled whether to upgrade macelium.
	connected, checkoutMoved, selfOffered bool
	// unanswered is set once a question got no answer, which stops the run.
	unanswered bool
	// driftCheckStarted is set once setup has started macelium's drift check.
	driftCheckStarted bool
}

// report is what a run tells at its end: the warnings, each step and how it
// ended, the steps not run because one they need failed, and why the run
// stopped, once it has.
type report struct {
	// warnings needs the operator's attention but stops nothing, a line
	// each.
	warnings    []string
	stepResults []stepResult
	notRun      []string
	stopped     string
}

// newRun starts a run of the session's command.
func (s *Session) newRun() *Run { return &Run{Session: s} }

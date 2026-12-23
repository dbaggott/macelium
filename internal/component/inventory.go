package component

import "slices"

// Entry is one thing a side has, this Mac or the state repo, or, on this
// Mac's side, something this Mac lacks that there is more to say about.
type Entry struct {
	// ID is the same in both inventories, however either side names it.
	ID    string
	Value string
	// Options are the Brewfile options that go with the value, as a line
	// writes them after the name.
	Options string
	// Ignore is how ignoring the item is recorded while this side has it, or
	// zero when no record could hold.
	Ignore Ignored

	// The rest is for an entry of the state repo's.

	// CanRemove is whether macelium can delete the repo's declaration.
	CanRemove bool
	// Deletes is a declaration that a Mac must not have the item.
	Deletes bool

	// The rest is for an entry of this Mac's.

	Absent bool
	// Partial is something absent that this Mac has some of, such as one of a
	// tool's versions, which deleting its declaration would lose.
	Partial bool
	// Recorded is something absent that its package manager still counts as
	// installed, which is uninstalled once nothing declares it.
	Recorded  bool
	Exception *Exception
	// Drifted is an entry that the tool comparing it says is not as declared,
	// whatever the values show.
	Drifted bool
	// Dependency is a formula installed only because another needs it, and
	// NeededBy names the installed packages that need a formula.
	Dependency bool
	NeededBy   []string
	// ByHand is an app installed by hand, which Homebrew would take over.
	ByHand bool
	// Changed is which side changed the item since it was last synced.
	Changed Changed
	// Copy is an app of the item's that this Mac has from elsewhere, though not
	// the item itself, and that stays when the item's declaration goes.
	Copy bool
	// Stays is something macelium neither deletes nor resets to follow a state
	// repo that lacks it.
	Stays bool
	// CannotFollow is why this Mac can't be given the declared version, or "".
	CannotFollow string
	// Whether macelium can write this Mac's version to the state repo, record
	// it for this Mac only, and merge it with the state repo's.
	CanShare, CanKeep, CanMerge bool
}

// Changed is which side changed an item since it was last synced.
type Changed string

const (
	// ChangedUnknown is an item with no record of a sync to tell from.
	ChangedUnknown Changed = ""
	ChangedHere    Changed = "on this {machine}"
	ChangedInRepo  Changed = "in the state repo"
	ChangedBoth    Changed = "on both sides"
	// ChangedHereAtLeast is changed on this Mac, and maybe in the state repo.
	ChangedHereAtLeast Changed = "on this {machine} at least"
)

// Here reports whether this Mac changed the item, by deleting it too.
func (c Changed) Here() bool { return c == ChangedHere || c == ChangedBoth || c == ChangedHereAtLeast }

// InRepo reports whether the state repo is known to have changed the item.
func (c Changed) InRepo() bool { return c == ChangedInRepo || c == ChangedBoth }

// Inventory is what one side has.
type Inventory []Entry

// Treatment is how macelium treats an item on this Mac.
type Treatment string

const (
	AsShared  Treatment = "shared"
	AsLocal   Treatment = "local"
	AsIgnored Treatment = "ignored"
)

// Exception is this Mac's record that it may differ from the state repo: As is
// AsLocal, with the version recorded and its options, or AsIgnored.
type Exception struct {
	As             Treatment
	Value, Options string
	// Stuck is a record macelium can't delete.
	Stuck bool
}

// RepoAnswer is what the state repo should say of an item.
type RepoAnswer string

const (
	RepoAsIs       RepoAnswer = "as is"
	RepoMacVersion RepoAnswer = "this {machine}'s version"
	RepoRemove     RepoAnswer = "remove"
	RepoMerged     RepoAnswer = "merged"
	// RepoMarked marks a file or script as for the other OS alone (Item.OnlyFor),
	// and RepoTied makes a file's lines for the other OS take effect there alone
	// (Item.Tie).
	RepoMarked RepoAnswer = "marked for the other OS"
	RepoTied   RepoAnswer = "lines tied to the other OS"
)

// MacAnswer is what this Mac should do about an item.
type MacAnswer string

const (
	// MacFollow leaves no exception.
	MacFollow MacAnswer = "follow the repo"
	MacLocal  MacAnswer = "local, with what it has now"
	// MacRecorded goes back to the recorded local version.
	MacRecorded MacAnswer = "its recorded local version"
	MacIgnore   MacAnswer = "ignore"
	// MacAsIs changes nothing, neither what this Mac has nor its records.
	MacAsIs MacAnswer = "as it is"
)

// Outcome is what becomes of an item.
type Outcome struct {
	Repo RepoAnswer
	Mac  MacAnswer
}

// Cost is something an outcome loses or takes.
type Cost string

const (
	// CostRemoves takes the item off this Mac.
	CostRemoves Cost = "removes it from this {machine}"
	// CostMacEdits and CostRepoEdits lose one side's edits.
	CostMacEdits  Cost = "loses edits on this {machine}"
	CostRepoEdits Cost = "loses edits in the state repo"
	// CostTakeOver has Homebrew take over, or replace, a copy of an app
	// installed by hand.
	CostTakeOver Cost = "Homebrew takes over a copy installed by hand"
)

// Allowed is an outcome an item can have, and its costs.
type Allowed struct {
	Outcome
	Costs []Cost
}

// Difference is how this Mac compares with the state repo, whatever
// exception there is.
type Difference string

const (
	Same     Difference = "same"
	OnlyMac  Difference = "only on this {machine}"
	OnlyRepo Difference = "only in the state repo"
	Differs  Difference = "differs"
)

// Compared is an item, with both sides' entries, nil for a side without one.
type Compared struct {
	ID         string
	Mac, Repo  *Entry
	Difference Difference
	Reconciled bool
	Allowed    []Allowed
}

// Job is something to run rather than state to reconcile: an upgrade, pending
// app hooks, a chezmoi script.
type Job struct{ ID, Name string }

// Exception returns the exception recorded for the item, or nil.
func (c Compared) Exception() *Exception {
	if c.Mac == nil {
		return nil
	}
	return c.Mac.Exception
}

// Treatment returns how macelium treats the item, or "" while that is
// undecided.
func (c Compared) Treatment() Treatment {
	switch x := c.Exception(); {
	case x != nil:
		return x.As
	case c.Repo != nil:
		return AsShared
	}
	return ""
}

// OnMac reports whether this Mac has the item.
func (c Compared) OnMac() bool { return c.Mac != nil && !c.Mac.Absent }

// Allows reports whether the item can have the outcome.
func (c Compared) Allows(repo RepoAnswer, mac MacAnswer) bool {
	return slices.ContainsFunc(c.Allowed, func(a Allowed) bool { return a.Outcome == Outcome{repo, mac} })
}

// Costs returns what the outcome costs.
func (c Compared) Costs(repo RepoAnswer, mac MacAnswer) []Cost {
	for _, a := range c.Allowed {
		if a.Outcome == (Outcome{repo, mac}) {
			return a.Costs
		}
	}
	return nil
}

// Compare returns every item either inventory has, the state repo's first.
func Compare(mac, repo Inventory) []Compared {
	var out []Compared
	at := map[string]int{}
	for _, e := range repo {
		if _, seen := at[e.ID]; !seen {
			at[e.ID] = len(out)
			out = append(out, Compared{ID: e.ID, Repo: &e})
		}
	}
	for _, e := range mac {
		i, seen := at[e.ID]
		if !seen {
			i = len(out)
			at[e.ID] = i
			out = append(out, Compared{ID: e.ID})
		}
		if out[i].Mac == nil {
			out[i].Mac = &e
		}
	}
	for i := range out {
		out[i].settle()
	}
	return out
}

// settle works out how the two sides compare, whether that is reconciled, and
// what the item's outcomes can be.
func (c *Compared) settle() {
	var m Entry
	if c.Mac != nil {
		m = *c.Mac
	}
	x := c.Exception()
	onMac := c.OnMac()
	inRepo := c.Repo != nil && !c.Repo.Deletes
	switch {
	case !onMac && !inRepo:
		c.Difference = Same
	case !onMac:
		c.Difference = OnlyRepo
	case c.Repo == nil:
		c.Difference = OnlyMac
	case c.Repo.Deletes || m.Value != c.Repo.Value || m.Drifted && x == nil:
		c.Difference = Differs
	default:
		c.Difference = Same
	}
	switch {
	case x != nil && x.As == AsIgnored:
		c.Reconciled = true
	case x != nil:
		c.Reconciled = onMac && m.Value == x.Value && !m.Drifted
	default:
		c.Reconciled = c.Difference == Same || c.Repo == nil && m.Dependency
	}

	for _, r := range []RepoAnswer{RepoAsIs, RepoMacVersion, RepoRemove, RepoMerged} {
		declared := inRepo
		switch r {
		case RepoMacVersion:
			if !onMac || c.Difference == Same || !m.CanShare {
				continue
			}
			declared = true
		case RepoRemove:
			if c.Repo == nil || !c.Repo.CanRemove || m.Partial {
				continue
			}
			declared = false
		case RepoMerged:
			if !m.CanMerge {
				continue
			}
		}
		for _, a := range []MacAnswer{MacFollow, MacLocal, MacRecorded, MacIgnore} {
			if c.can(r, a, declared) {
				c.Allowed = append(c.Allowed, Allowed{Outcome{r, a}, c.costs(r, a, declared)})
			}
		}
	}
}

// can reports whether this Mac can do a once the state repo says r, with
// declared whether it then has the item.
func (c *Compared) can(r RepoAnswer, a MacAnswer, declared bool) bool {
	var m Entry
	if c.Mac != nil {
		m = *c.Mac
	}
	x := c.Exception()
	switch a {
	case MacFollow:
		switch {
		case x != nil && x.Stuck:
			return false
		case r == RepoMacVersion:
			return true
		case declared, r == RepoAsIs && c.Repo != nil:
			return m.CannotFollow == "" || c.Difference == Same
		}
		// A dependency is reconciled as it is once nothing lists it.
		return !c.OnMac() && !m.Copy && !m.Partial || c.OnMac() && (m.Dependency || !m.Stays && len(m.NeededBy) == 0)
	case MacLocal:
		return c.OnMac() && m.CanKeep && (r == RepoAsIs || r == RepoRemove)
	case MacRecorded:
		return r == RepoAsIs && x != nil && x.As == AsLocal && m.CannotFollow == ""
	}
	switch {
	case r == RepoMerged:
		return false
	case c.Repo == nil:
		return m.Ignore.Key != ""
	case r == RepoRemove && m.Ignore.Key != "":
		return true
	}
	return c.Repo.Ignore.Key != ""
}

// costs returns what can's outcome costs.
func (c *Compared) costs(r RepoAnswer, a MacAnswer, declared bool) []Cost {
	if !c.OnMac() {
		return nil
	}
	var costs []Cost
	if a == MacFollow && !declared && !c.Mac.Dependency {
		costs = append(costs, CostRemoves)
	}
	replaced := a == MacRecorded || a == MacFollow && r != RepoMacVersion && r != RepoMerged && c.Difference != Same
	if replaced && c.Mac.Changed.Here() {
		costs = append(costs, CostMacEdits)
	}
	if r == RepoMacVersion && c.Mac.Changed.InRepo() {
		costs = append(costs, CostRepoEdits)
	}
	if a != MacIgnore && c.Mac.ByHand {
		costs = append(costs, CostTakeOver)
	}
	return costs
}

// Decision is what Reconcile decided of an item, all that Apply takes: a
// compared item's outcome, zero while it is undecided, or whether to run a job.
type Decision struct {
	Item
	Outcome Outcome
	Run     bool
	// WithSecrets is a file added to the state repo whole, with the lines that
	// look like secrets (Item.Secrets).
	WithSecrets bool
	// Merged is what a merge (RepoMerged) resolved a file to, which the state
	// repo is given in place of this Mac's version, and MergedSecrets the
	// numbers of its lines that look like secrets, which Item.Secrets shows.
	Merged        []byte
	MergedSecrets []int
	// OneOS is a file added to the state repo for this OS alone (Item.OnlyFor).
	OneOS bool
	// Each is the choice to decide each of a tool's versions (Item.Several) on
	// its own, which decides nothing itself.
	Each bool
	// Anyway is an upgrade held back that running the others makes anyway
	// (UpgradeHolder.UpgradedAnyway). It stays held back, and resolve lists it
	// with the upgrades that run.
	Anyway bool
}

// Undecided reports whether nothing is to be done about the item.
func (d Decision) Undecided() bool { return d.Outcome == Outcome{} && !d.Run }

// WritesRepo reports whether d changes what the state repo says.
func (d Decision) WritesRepo() bool { return d.Outcome.Repo != "" && d.Outcome.Repo != RepoAsIs }

// declared reports whether a state repo file has the item once d is published.
func (d Decision) declared() bool {
	return d.Outcome.Repo != RepoRemove && (d.Outcome.Repo != RepoAsIs || d.Compared.Repo != nil)
}

// Removes reports whether following the state repo takes the item off this
// Mac.
func (d Decision) Removes() bool {
	return d.Outcome.Mac == MacFollow && !d.declared() && d.Compared.OnMac() && !d.Compared.Mac.Dependency
}

// Restores reports whether d changes what this Mac has, its package managers'
// records included, rather than only the state repo and this Mac's records.
func (d Decision) Restores() bool {
	switch d.Outcome.Mac {
	case MacFollow:
		return (d.Outcome.Repo == RepoAsIs || d.Outcome.Repo == RepoTied) && d.Compared.Repo != nil || d.Removes() ||
			d.Drops() && d.Compared.Mac != nil && d.Compared.Mac.Recorded
	case MacRecorded:
		return true
	}
	return d.Run
}

// TakesOver reports whether d lists an app installed by hand, which Homebrew
// then takes over.
func (d Decision) TakesOver() bool {
	if d.Compared == nil || d.Compared.Repo != nil || d.Compared.Treatment() == AsLocal || d.Compared.Mac == nil || !d.Compared.Mac.ByHand {
		return false
	}
	return d.Outcome.Mac == MacLocal || d.Outcome == Outcome{RepoMacVersion, MacFollow}
}

// Drops reports whether d leaves neither the state repo nor this Mac's own
// records declaring the item.
func (d Decision) Drops() bool {
	return (d.Outcome.Mac == MacFollow || d.Outcome.Mac == MacIgnore) && !d.declared()
}

// IgnoreRecord is how d's item is recorded when it is ignored: as the state
// repo's entry while the repo has it, and else as what this Mac has.
func (d Decision) IgnoreRecord() Ignored {
	c := d.Compared
	if c.Repo != nil && (d.Outcome.Repo != RepoRemove || c.Mac == nil || c.Mac.Ignore.Key == "") {
		return c.Repo.Ignore
	}
	return c.Mac.Ignore
}

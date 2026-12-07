package component

// Until apply decides outcomes, this turns compared items into the Items its
// screens and its execution take.

// Shown is what a screen shows of the compared item, or the job, with an ID:
// an Item without its resolutions, which a job's has.
type Shown struct {
	ID   string
	Item Item
}

// Compare ends the check with what comparing the two sides found, keeping
// every item and job, and as its Items those unreconciled, as shown orders
// them.
func (c *Check) Compare(mac, repo Inventory, jobs []Job, shown []Shown) {
	c.Keep(Compare(mac, repo), jobs, shown)
}

// Keep is Compare for items already compared, which a component with several
// checks splits between them.
func (c *Check) Keep(compared []Compared, jobs []Job, shown []Shown) {
	c.Compared, c.Jobs = compared, jobs
	byID := map[string]Compared{}
	for _, item := range compared {
		byID[item.ID] = item
	}
	isJob := map[string]bool{}
	for _, job := range jobs {
		isJob[job.ID] = true
	}
	var items []Item
	for _, s := range shown {
		if isJob[s.ID] {
			items = append(items, s.Item)
		} else if item, ok := byID[s.ID]; ok && !item.Reconciled {
			items = append(items, item.asItem(s.Item))
		}
	}
	c.Found(items)
}

// asItem returns item with the resolutions that stand for the outcomes c
// allows and today's screens offer.
func (c Compared) asItem(item Item) Item {
	overridden := c.Treatment() == AsLocal
	// What this Mac lacks, or has only its own copy of.
	absent := !c.OnMac() || c.Repo != nil && c.Mac.ByHand || overridden && c.Mac.ByHand
	has := map[Resolution]bool{MergeBoth: c.Allows(RepoMerged, MacFollow)}
	switch {
	case overridden:
		has[Restore] = c.Allows(RepoAsIs, MacRecorded)
		// Replacing an app leaves both Brewfiles as they are.
		has[RestoreShared] = c.Repo != nil && item.Replace == "" && c.Allows(RepoAsIs, MacFollow)
	default:
		has[Restore] = c.Allows(RepoAsIs, MacFollow)
	}
	if absent {
		has[AdoptAll] = c.Allows(RepoRemove, MacFollow) || c.Allows(RepoRemove, MacIgnore)
		has[AdoptLocal] = c.Allows(RepoAsIs, MacIgnore) ||
			overridden && (c.Repo == nil || item.Override == nil) && c.Allows(RepoAsIs, MacFollow)
	} else {
		has[AdoptAll] = c.Allows(RepoMacVersion, MacFollow)
		has[AdoptLocal] = c.Allows(RepoAsIs, MacLocal) && (c.Difference != Same || !has[RestoreShared])
	}
	// Execution deletes the local record of an Override alone.
	if overridden && item.Override == nil {
		has[AdoptAll], has[RestoreShared] = false, false
	}
	if c.Repo == nil && !overridden && c.Mac.ByHand && c.Allows(RepoAsIs, MacIgnore) {
		item.Ignored = c.Mac.Ignore
	}
	// One whose restore apply shows but never makes.
	has[Restore] = has[Restore] || item.Blocked
	item.Resolutions = nil
	for _, r := range []Resolution{AdoptAll, AdoptLocal, Restore, RestoreShared, MergeBoth} {
		if has[r] {
			item.Resolutions = append(item.Resolutions, r)
		}
	}
	item.Destructive = item.Destructive || c.Repo == nil && !overridden && has[Restore]
	return item
}

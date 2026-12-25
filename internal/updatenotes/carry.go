package updatenotes

import "slices"

// carry moves into r, a new build of an update, what was added to its stored record old.
func carry(old Record, r *Record) {
	// Another running version means another upgrade: its steps have the same IDs.
	if old.Running != r.Running {
		return
	}
	carryReading(old, r)
	r.Done = keptTicks(old.Done, r.Steps)
}

// carryReading keeps the model's reading as far as it is about releases of r.
func carryReading(old Record, r *Record) {
	if old.ReadAt.IsZero() || old.Image != r.Image || r.Rule == ruleRebuilt || r.Rule == ruleDowngrade {
		return
	}
	releases := slices.Clone(r.Releases)
	if len(releases) == 0 {
		releases = notAbove(old.Releases, r.Target)
	}
	// The URL tells the releases of two sources apart.
	read := map[string]bool{}
	for _, release := range old.Releases {
		read[release.URL] = release.Read
	}
	listed := map[string]bool{}
	allKnown := true
	for i := range releases {
		url := releases[i].URL
		wasRead, known := read[url]
		releases[i].Read = wasRead
		listed[url], allKnown = true, allKnown && known
	}
	var steps []Step
	for _, s := range old.Steps {
		if s.Origin == OriginNotes && listed[s.URL] {
			steps = append(steps, s)
		}
	}
	// A verdict without a step says nothing about a release or a target it did not see.
	sameSpan := r.Target == old.Target && allKnown
	if !sameSpan && len(steps) == 0 {
		return
	}

	r.Releases, r.Steps = releases, append(r.Steps, steps...)
	r.Dropped, r.Model, r.ReadAt, r.Seconds = old.Dropped, old.Model, old.ReadAt, old.Seconds
	if !stopIsByRule(*r) {
		r.Stop = requiredStop(steps, r.Running, r.Target)
	}
	if sameSpan {
		r.State, r.Why = Verdict(*r)
	} else {
		r.State, r.Why = StateTodo, ""
	}
}

// notAbove is the releases up to target.
func notAbove(releases []ReleaseRef, target string) []ReleaseRef {
	return slices.DeleteFunc(slices.Clone(releases), func(release ReleaseRef) bool {
		return compareVersions(versionOf(release.Tag), versionOf(target)) > 0
	})
}

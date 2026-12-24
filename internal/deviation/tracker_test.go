package deviation

import (
	"reflect"
	"testing"
	"time"
)

var (
	applied = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	setA    = []Item{{Service: "app", Kind: KindSettings}, {Service: "db", Kind: KindMissing, Deployed: "pg:16"}}
	setB    = []Item{{Service: "app", Kind: KindSettings}}
)

func at(minute int) time.Time { return applied.Add(time.Duration(minute) * time.Minute) }

// poll observes "web" once, against the baseline recorded at applied.
func poll(t *Tracker, items []Item, minute int) (Change, bool) {
	return t.Observe("web", applied, items, false, at(minute))
}

func quiet(t *testing.T, c Change, changed bool) {
	t.Helper()
	if changed {
		t.Fatalf("unexpected change %+v", c)
	}
}

func wantChange(t *testing.T, got Change, changed bool, want Change) {
	t.Helper()
	if !changed || !reflect.DeepEqual(got, want) {
		t.Fatalf("change = %+v (%v), want %+v", got, changed, want)
	}
}

func published(since int, items []Item) Change {
	return Change{Stack: "web", Deviation: &Deviation{Since: at(since), Items: items, RecordedAt: applied}}
}

// raised is a tracker with setA published since minute 2.
func raised(t *testing.T) *Tracker {
	t.Helper()
	tr := NewTracker(nil)
	c, ok := poll(tr, setA, 1)
	quiet(t, c, ok)
	c, ok = poll(tr, setA, 2)
	wantChange(t, c, ok, published(2, setA))
	return tr
}

func TestTracker_RaisesOnTheSecondPoll(t *testing.T) {
	tr := raised(t)

	want := map[string]Deviation{"web": {Since: at(2), Items: setA, RecordedAt: applied}}
	if got := tr.Current(); !reflect.DeepEqual(got, want) {
		t.Errorf("Current() = %+v, want %+v", got, want)
	}
	c, ok := poll(tr, []Item{setA[1], setA[0]}, 3)
	quiet(t, c, ok)
}

func TestTracker_ChangedSetNeedsTwoPollsAndKeepsSince(t *testing.T) {
	tr := raised(t)

	c, ok := poll(tr, setB, 3)
	quiet(t, c, ok)
	c, ok = poll(tr, setB, 4)

	wantChange(t, c, ok, published(2, setB))
}

func TestTracker_AFlickerStartsTheCountAgain(t *testing.T) {
	tr := raised(t)

	for i, items := range [][]Item{setB, setA, setB} {
		c, ok := poll(tr, items, 3+i)
		quiet(t, c, ok)
	}
	c, ok := poll(tr, nil, 6)
	quiet(t, c, ok)
}

func TestTracker_ClearingNeedsTwoPolls(t *testing.T) {
	tr := raised(t)

	c, ok := poll(tr, nil, 3)
	quiet(t, c, ok)
	c, ok = poll(tr, nil, 4)

	wantChange(t, c, ok, Change{Stack: "web"})
	if got := tr.Current(); len(got) != 0 {
		t.Errorf("Current() = %+v, want empty", got)
	}
}

func TestTracker_ApplyClearsAtOnce(t *testing.T) {
	tr := raised(t)

	c, ok := tr.Observe("web", at(10), setA, false, at(11))

	wantChange(t, c, ok, Change{Stack: "web", ByApply: true})
	c, ok = tr.Observe("web", at(10), setA, false, at(12))
	quiet(t, c, ok)
	c, ok = tr.Observe("web", at(10), setA, false, at(13))
	want := published(13, setA)
	want.Deviation.RecordedAt = at(10)
	wantChange(t, c, ok, want)
}

func TestTracker_ApplyDropsTheCandidate(t *testing.T) {
	tr := NewTracker(nil)
	c, ok := poll(tr, setA, 1)
	quiet(t, c, ok)

	c, ok = tr.Observe("web", at(10), setA, false, at(11))
	quiet(t, c, ok)
	c, ok = tr.Observe("web", at(10), setA, false, at(12))
	quiet(t, c, ok)
	c, ok = tr.Observe("web", at(10), setA, false, at(13))

	want := published(13, setA)
	want.Deviation.RecordedAt = at(10)
	wantChange(t, c, ok, want)
}

func TestTracker_SkipKeepsTheCount(t *testing.T) {
	tr := NewTracker(nil)
	c, ok := poll(tr, setA, 1)
	quiet(t, c, ok)
	c, ok = tr.Observe("web", at(10), nil, true, at(2))
	quiet(t, c, ok)

	c, ok = poll(tr, setA, 3)

	wantChange(t, c, ok, published(3, setA))
}

func TestTracker_SeededReportsNoChangeForTheSameSet(t *testing.T) {
	seed := map[string]Deviation{"web": {Since: at(0), Items: setA, RecordedAt: applied}}
	tr := NewTracker(seed)

	for i := range 3 {
		c, ok := poll(tr, setA, i)
		quiet(t, c, ok)
	}
	if got := tr.Current(); !reflect.DeepEqual(got, seed) {
		t.Errorf("Current() = %+v, want %+v", got, seed)
	}
}

func TestTracker_SeededSeesAnApplyBeforeItsFirstPoll(t *testing.T) {
	// A partial baseline has no recordedAt.
	for name, recorded := range map[string]time.Time{"recorded": applied, "partial": {}} {
		t.Run(name, func(t *testing.T) {
			tr := NewTracker(map[string]Deviation{"web": {Since: at(0), Items: setA, RecordedAt: recorded}})

			c, ok := tr.Observe("web", at(10), setA, false, at(11))

			wantChange(t, c, ok, Change{Stack: "web", ByApply: true})
		})
	}
}

func TestTracker_SeedWithoutItemsIsNoDeviation(t *testing.T) {
	tr := NewTracker(map[string]Deviation{"web": {Since: at(0)}})

	if got := tr.Current(); got == nil || len(got) != 0 {
		t.Errorf("Current() = %+v, want an empty map", got)
	}
}

func TestTracker_CurrentAndSeedAreCopies(t *testing.T) {
	seed := map[string]Deviation{"web": {Since: at(0), Items: []Item{{Service: "app", Kind: KindSettings}}}}
	tr := NewTracker(seed)
	seed["web"].Items[0].Service = "seed"
	tr.Current()["web"].Items[0].Service = "current"

	if got := tr.Current()["web"].Items[0].Service; got != "app" {
		t.Errorf("service = %q, want app", got)
	}
}

func TestTracker_Forget(t *testing.T) {
	tr := raised(t)

	c, ok := tr.Forget("web")

	wantChange(t, c, ok, Change{Stack: "web", ByApply: true})
	if got := tr.Current(); len(got) != 0 {
		t.Errorf("Current() = %+v, want empty", got)
	}
	c, ok = tr.Forget("web")
	quiet(t, c, ok)
	c, ok = tr.Forget("unknown")
	quiet(t, c, ok)
}

func TestTracker_ObserveStoppedChangesOnlyOnAnApply(t *testing.T) {
	recorded := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	items := []Item{{Service: "app", Kind: KindImage}}
	tracker := NewTracker(map[string]Deviation{"web": {Items: items, RecordedAt: recorded}})

	if c, changed := tracker.ObserveStopped("web", recorded); changed || len(tracker.Current()["web"].Items) != 1 {
		t.Fatalf("change = %+v, %v; want the deviation kept", c, changed)
	}
	c, changed := tracker.ObserveStopped("web", recorded.Add(time.Minute))
	if !changed || !c.ByApply || c.Deviation != nil || len(tracker.Current()) != 0 {
		t.Errorf("change = %+v, %v; want cleared by apply", c, changed)
	}
}

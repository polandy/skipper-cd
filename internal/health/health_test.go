package health

import (
	"testing"
	"time"
)

func TestPoller_ReplayMarksASnapshotStaleOnlyWhenARefreshFollows(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	p := New(Config{
		Outputter: dockerHost(healthyIn("/repo/app", "app")),
		Stacks:    func() []StackRef { return []StackRef{appStack} },
		Interval:  time.Hour,
		Now:       func() time.Time { return now },
	})
	p.pollOnce(t.Context())

	now = now.Add(clientPollMinInterval - time.Second)
	if p.Replay().Stale || len(p.trigger) != 0 {
		t.Error("a fresh snapshot must be replayed unmarked and without a poll")
	}

	now = now.Add(time.Second)
	got := p.Replay()
	if !got.Stale || got.Stacks["app"].Status != Healthy {
		t.Errorf("Replay() = %+v, want the cached stacks marked stale", got)
	}
	if len(p.trigger) != 1 {
		t.Error("a stale replay must request the refresh it announces")
	}
	if p.Current().Stale {
		t.Error("the mark belongs to the replay only, not to the cached snapshot")
	}
}

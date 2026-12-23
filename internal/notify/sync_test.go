package notify

import (
	"context"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
)

const syncCause = "exit status 128"

func syncTargetOn(format string, on ...string) config.NotificationTarget {
	return config.NotificationTarget{Format: format, URL: "https://t.example/x", On: on}
}

// drain delivers what is queued; a cancelled context makes Run return once the queue is empty.
func drain(a *SyncAlerter) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.Run(ctx)
}

func newTestSyncAlerter(t *testing.T, target config.NotificationTarget) (*SyncAlerter, *fakeDoer) {
	t.Helper()
	doer := &fakeDoer{}
	a, err := NewSyncAlerter([]config.NotificationTarget{target}, doer, 0)
	if err != nil {
		t.Fatal(err)
	}
	return a, doer
}

func TestSyncAlerter_AlertsOnceOnTheThirdFailureAndOnceOnRecovery(t *testing.T) {
	a, doer := newTestSyncAlerter(t, syncTargetOn(config.NotifyFormatGeneric, config.NotifyOnFailed))
	queued := func() int { return len(a.items) }
	for run, want := range []int{0, 0, 1, 1, 1, 1, 1, 1, 1, 1} {
		a.Observe(syncCause)
		if queued() != want {
			t.Fatalf("after failure %d: %d queued, want %d", run+1, queued(), want)
		}
	}
	a.Observe("")
	a.Observe("")
	if queued() != 2 {
		t.Fatalf("queued %d want 2", queued())
	}
	drain(a)
	if doer.count() != 2 || !strings.Contains(doer.bodies[0], `"failures":3`) || !strings.Contains(doer.bodies[1], `"failures":10`) {
		t.Fatalf("%v", doer.bodies)
	}
}

func TestSyncAlerter_ARecoveryBeforeTheThresholdIsSilent(t *testing.T) {
	a, _ := newTestSyncAlerter(t, syncTargetOn(config.NotifyFormatGeneric, config.NotifyOnFailed))
	for _, outcome := range []string{syncCause, syncCause, "", syncCause, syncCause} {
		a.Observe(outcome)
	}
	if n := len(a.items); n != 0 {
		t.Fatalf("queued %d, want 0", n)
	}
	a.Observe(syncCause)
	if n := len(a.items); n != 1 {
		t.Fatalf("queued %d after the third failure since the recovery, want 1", n)
	}
}

func TestSyncAlerter_MessagePerFormat(t *testing.T) {
	signal := syncTargetOn(config.NotifyFormatSignal, config.NotifyOnFailed)
	signal.Number, signal.Recipients = "+1", []string{"+2"}
	tests := []struct {
		target         config.NotificationTarget
		failed, healed string
	}{
		{syncTargetOn(config.NotifyFormatGeneric, config.NotifyOnFailed),
			`{"error":"exit status 128","failed":true,"failures":3,"type":"sync"}`,
			`{"error":"","failed":false,"failures":3,"type":"sync"}`},
		{syncTargetOn(config.NotifyFormatNtfy, config.NotifyOnFailed),
			"3 runs in a row could not sync the deploy repository; nothing deploys until it works again: exit status 128",
			"working again after 3 failed runs"},
		{signal, "git sync failing", "git sync recovered"},
	}
	for _, tt := range tests {
		t.Run(tt.target.Format, func(t *testing.T) {
			a, doer := newTestSyncAlerter(t, tt.target)
			for range syncAlertAfter {
				a.Observe(syncCause)
			}
			a.Observe("")
			drain(a)

			if len(doer.bodies) != 2 {
				t.Fatalf("deliveries = %d, want 2", len(doer.bodies))
			}
			if !strings.Contains(doer.bodies[0], tt.failed) || !strings.Contains(doer.bodies[1], tt.healed) {
				t.Errorf("bodies = %q, want %q and %q", doer.bodies, tt.failed, tt.healed)
			}
		})
	}
}

func TestNewSyncAlerter_SkipsTargetsWithoutFailed(t *testing.T) {
	a, _ := newTestSyncAlerter(t, syncTargetOn(config.NotifyFormatGeneric, config.NotifyOnSuccess))
	if a.Enabled() {
		t.Error("a target without failed in on must not receive sync alerts")
	}
	for range syncAlertAfter {
		a.Observe(syncCause)
	}
	if n := len(a.items); n != 0 {
		t.Errorf("queued %d with no target, want 0", n)
	}
}

func TestNewSyncAlerter_RejectsAnUnknownFormat(t *testing.T) {
	_, err := NewSyncAlerter([]config.NotificationTarget{syncTargetOn("fax", config.NotifyOnFailed)}, &fakeDoer{}, 0)
	if want := `notifications[0]: unknown format "fax"`; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

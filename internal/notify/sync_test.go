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
	// wantMessage is what one delivery carries: exact headers and a body substring.
	type wantMessage struct {
		headers map[string]string
		body    string
	}
	withExtras := func(format string) config.NotificationTarget {
		target := syncTargetOn(format, config.NotifyOnFailed)
		target.Prefix, target.Headers = "nuc", map[string]string{"Authorization": "Bearer t"}
		return target
	}
	signal := withExtras(config.NotifyFormatSignal)
	signal.Headers = nil
	signal.Number, signal.Recipients = "+1", []string{"+2"}
	tests := []struct {
		target         config.NotificationTarget
		failed, healed wantMessage
	}{
		{withExtras(config.NotifyFormatGeneric),
			wantMessage{map[string]string{"Authorization": "Bearer t"}, `{"error":"exit status 128","failed":true,"failures":3,"type":"sync"}`},
			wantMessage{map[string]string{"Authorization": "Bearer t"}, `{"error":"","failed":false,"failures":3,"type":"sync"}`}},
		{withExtras(config.NotifyFormatNtfy),
			wantMessage{map[string]string{"Authorization": "Bearer t", ntfyHdrTitle: "[nuc] git sync failing", ntfyHdrTags: ntfyTagFailed, ntfyHdrPriority: ntfyPrioHigh},
				"3 runs in a row could not sync the deploy repository; nothing deploys until it works again: exit status 128"},
			wantMessage{map[string]string{"Authorization": "Bearer t", ntfyHdrTitle: "[nuc] git sync recovered", ntfyHdrTags: ntfyTagOK, ntfyHdrPriority: ntfyPrioLow},
				"working again after 3 failed runs"}},
		{signal,
			wantMessage{nil, `"message":"[nuc] 🚨 git sync failing\n3 runs in a row`},
			wantMessage{nil, `"message":"[nuc] ✅ git sync recovered\nworking again after 3 failed runs"`}},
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
			for i, want := range []wantMessage{tt.failed, tt.healed} {
				if !strings.Contains(doer.bodies[i], want.body) {
					t.Errorf("delivery %d body = %q, want it to contain %q", i, doer.bodies[i], want.body)
				}
				for name, value := range want.headers {
					if got := doer.reqs[i].Header.Get(name); got != value {
						t.Errorf("delivery %d header %s = %q, want %q", i, name, got, value)
					}
				}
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

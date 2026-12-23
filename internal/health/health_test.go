package health

import (
	"encoding/json"
	"reflect"
	"strings"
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

func TestPollOnce_SnapshotJSONCarriesNoContainers(t *testing.T) {
	web := healthyIn("/repo/app", "web")
	web.Image, web.ImageID, web.ConfigHash = "nginx:1.27", "sha256:0123456789abcdef", "c0ffee"
	web.RestartPolicy, web.Memory, web.NanoCPUs, web.Networks = "always", 1024, 2000, "web,"
	db := healthyIn("/repo/app", "db")
	out := dockerHost(web, db)

	got := pollStacks(out, appStack)

	want := []Container{
		{Service: "db", Name: "db", State: "running"},
		{Service: "web", Name: "web", Image: "nginx:1.27", State: "running", Facts: Facts{
			ImageID: "0123456789ab", ConfigHash: "c0ffee", RestartPolicy: "always",
			Memory: 1024, NanoCPUs: 2000, Networks: []string{"web"},
		}},
	}
	if !reflect.DeepEqual(got.Stacks["app"].Containers, want) {
		t.Errorf("containers = %+v\nwant %+v", got.Stacks["app"].Containers, want)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, leak := range []string{"Containers", "containers", "ImageID", "c0ffee"} {
		if strings.Contains(string(data), leak) {
			t.Errorf("snapshot JSON carries %q: %s", leak, data)
		}
	}
}

func TestPollOnce_UnreadContainerIsLeftOutOfContainers(t *testing.T) {
	out := &fakeOutputter{fn: func(args []string) ([]byte, error) {
		if args[0] == "ps" {
			return []byte("id1\timg\t/repo/app\tweb\tweb\n"), nil
		}
		return nil, nil
	}}

	got := pollStacks(out, appStack)

	if stack := got.Stacks["app"]; stack.Status != Unknown || stack.Containers != nil {
		t.Errorf("got %+v, want an unknown stack without containers", stack)
	}
}

func TestTick_HeadlessInterval(t *testing.T) {
	const headless = 5 * time.Minute
	for _, tc := range []struct {
		name       string
		interval   time.Duration
		subscribed bool
		wantPolls  []int // polls after the ticks at +4, +5, +6 and +10 min
	}{
		{"idle until the headless interval is due", headless, false, []int{0, 1, 1, 2}},
		{"off without an interval", 0, false, []int{0, 0, 0, 0}},
		{"a subscriber polls on every tick", headless, true, []int{1, 2, 3, 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Unix(1_000_000, 0)
			now := start
			out := dockerHost()
			p := New(Config{
				Outputter:        out,
				Stacks:           func() []StackRef { return []StackRef{appStack} },
				Interval:         time.Hour,
				HeadlessInterval: tc.interval,
				HasSubscribers:   func() bool { return tc.subscribed },
				Now:              func() time.Time { return now },
			})
			p.pollOnce(t.Context())
			baseline := len(out.calls) // one ps per poll: the fake lists no container

			for i, minute := range []int{4, 5, 6, 10} {
				now = start.Add(time.Duration(minute) * time.Minute)
				p.tick(t.Context())
				if got := len(out.calls) - baseline; got != tc.wantPolls[i] {
					t.Errorf("after the tick at +%d min: %d polls, want %d", minute, got, tc.wantPolls[i])
				}
			}
		})
	}
}

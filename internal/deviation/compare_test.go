package deviation

import (
	"reflect"
	"testing"
)

const (
	oldID = "aaaaaaaaaaaa"
	newID = "bbbbbbbbbbbb"
)

// svc is the recorded service of the container ctr returns.
func svc() Service {
	return Service{
		Image: "nginx:1.27", ImageID: oldID, ConfigHash: "h1", RestartPolicy: "always",
		Containers: 1, Memory: 1048576, NanoCPUs: 500_000_000, Networks: []string{"back", "web"},
	}
}

func ctr(service, name string, edit ...func(*Container)) Container {
	c := Container{
		Service: service, Name: name, Image: "nginx:1.27", ImageID: oldID, ConfigHash: "h1",
		State: "running", RestartPolicy: "always", Memory: 1048576, NanoCPUs: 500_000_000,
		Networks: []string{"web", "back"},
	}
	for _, e := range edit {
		e(&c)
	}
	return c
}

func image(ref string) func(*Container)  { return func(c *Container) { c.Image = ref } }
func imageID(id string) func(*Container) { return func(c *Container) { c.ImageID = id } }
func hash(h string) func(*Container)     { return func(c *Container) { c.ConfigHash = h } }
func state(s string) func(*Container)    { return func(c *Container) { c.State = s } }

func base(edit ...func(*Service)) Baseline {
	s := svc()
	for _, e := range edit {
		e(&s)
	}
	return Baseline{Services: map[string]Service{"app": s}}
}

// withDB adds a running service, so that "app" can be gone while the stack is not stopped.
func withDB(b Baseline) Baseline {
	b.Services["db"] = svc()
	return b
}

func TestCompare(t *testing.T) {
	db := ctr("db", "s-db-1")
	app := func(edit ...func(*Container)) []Container { return []Container{ctr("app", "s-app-1", edit...)} }
	exited := func(s *Service) { s.Exited = true }
	three := func(s *Service) { s.Containers = 3 }
	replicas := func(n int) []Container {
		return []Container{ctr("app", "s-app-1"), ctr("app", "s-app-2"), ctr("app", "s-app-3")}[:n]
	}
	partial := func(b Baseline) Baseline { b.Partial = true; return b }
	pinned := func(s *Service) { s.ImageID = "" }
	missing := []Item{{Service: "app", Kind: KindMissing, Deployed: "nginx:1.27"}}
	newBuild := []Item{{Service: "app", Kind: KindBuild, Deployed: "nginx:1.27, build " + oldID, Running: "nginx:1.27, build " + newID}}
	settings := []Item{{Service: "app", Kind: KindSettings}}

	tests := []struct {
		name     string
		base     Baseline
		running  []Container
		onDemand []string
		want     []Item
	}{
		{name: "as recorded", base: base(), running: app()},
		{
			name: "extra takes the first container by name", base: base(),
			running: []Container{ctr("app", "s-app-1"), ctr("tool", "s-tool-2", image("b:2")), ctr("tool", "s-tool-1", image("a:1"))},
			want:    []Item{{Service: "tool", Kind: KindExtra, Running: "a:1"}},
		},
		{name: "missing", base: withDB(base()), running: []Container{db}, want: missing},
		{name: "one-shot gone", base: withDB(base(exited)), running: []Container{db}},
		{name: "on-demand stopped", base: withDB(base()), running: []Container{db}, onDemand: []string{"app"}},
		{name: "on demand is another service", base: withDB(base()), running: []Container{db}, onDemand: []string{"db"}, want: missing},
		{name: "scaled at its number", base: base(three), running: replicas(3)},
		{
			name: "count", base: base(three), running: replicas(2),
			want: []Item{{Service: "app", Kind: KindCount, Deployed: "3 containers", Running: "2 containers"}},
		},
		{
			name: "count singular", base: base(), running: replicas(2),
			want: []Item{{Service: "app", Kind: KindCount, Deployed: "1 container", Running: "2 containers"}},
		},
		{name: "count of an exited service", base: base(three, exited), running: replicas(2)},
		{name: "count of an on-demand service", base: base(three), running: replicas(2), onDemand: []string{"app"}},
		{
			name: "image", base: base(), running: app(image("nginx:1.28"), imageID(newID)),
			want: []Item{{Service: "app", Kind: KindImage, Deployed: "nginx:1.27", Running: "nginx:1.28"}},
		},
		{name: "build", base: base(), running: app(imageID(newID)), want: newBuild},
		{name: "tag moved in the registry, container untouched", base: base(), running: app(imageID(oldID))},
		{name: "another reference for the same image", base: base(), running: app(image("nginx:latest"))},
		{name: "digest-pinned, no baseline id", base: base(pinned), running: app(imageID(newID))},
		{name: "no running id", base: base(), running: app(imageID(""))},
		{name: "settings", base: base(), running: app(hash("h2")), want: settings},
		{name: "no baseline hash", base: base(func(s *Service) { s.ConfigHash = "" }), running: app(hash("h2"))},
		{
			name: "restart policy", base: base(), running: app(func(c *Container) { c.RestartPolicy = "" }),
			want: []Item{{
				Service: "app", Kind: KindLimits, Stays: true,
				Deployed: "restart always, memory 1048576, cpus 0.5",
				Running:  "restart no, memory 1048576, cpus 0.5",
			}},
		},
		{
			name: "memory and cpus lifted", base: base(), running: app(func(c *Container) { c.Memory, c.NanoCPUs = 0, 0 }),
			want: []Item{{
				Service: "app", Kind: KindLimits, Stays: true,
				Deployed: "restart always, memory 1048576, cpus 0.5",
				Running:  "restart always, memory unlimited, cpus unlimited",
			}},
		},
		{
			name: "cpus above one", base: base(), running: app(func(c *Container) { c.NanoCPUs = 1_250_000_000 }),
			want: []Item{{
				Service: "app", Kind: KindLimits, Stays: true,
				Deployed: "restart always, memory 1048576, cpus 0.5",
				Running:  "restart always, memory 1048576, cpus 1.25",
			}},
		},
		{
			name: "unset and no restart policy are the same",
			base: base(func(s *Service) { s.RestartPolicy = "" }), running: app(func(c *Container) { c.RestartPolicy = "no" }),
		},
		{
			name: "networks", base: base(), running: app(func(c *Container) { c.Networks = []string{"web", "extra"} }),
			want: []Item{{Service: "app", Kind: KindNetworks, Stays: true, Deployed: "back, web", Running: "extra, web"}},
		},
		{
			name: "no network left", base: base(), running: app(func(c *Container) { c.Networks = nil }),
			want: []Item{{Service: "app", Kind: KindNetworks, Stays: true, Deployed: "back, web", Running: "none"}},
		},
		{name: "empty baseline", base: Baseline{}, running: app()},
		{name: "no running container", base: base(), running: nil},
		{
			name: "only stopped containers", base: withDB(base()),
			running: []Container{ctr("app", "s-app-1", hash("h2"), state("exited"))},
		},
		{
			name: "one running container beside a stopped one", base: withDB(base()),
			running: []Container{ctr("app", "s-app-1", hash("h2"), state("exited")), db},
			want:    settings,
		},
		{
			name: "cpus are not rounded", base: base(), running: app(func(c *Container) { c.NanoCPUs = 501_000_000 }),
			want: []Item{{
				Service: "app", Kind: KindLimits, Stays: true,
				Deployed: "restart always, memory 1048576, cpus 0.5",
				Running:  "restart always, memory 1048576, cpus 0.501",
			}},
		},
		{name: "partial ignores settings", base: partial(base()), running: app(hash("h2"))},
		{name: "partial sees another image id", base: partial(base()), running: app(imageID(newID)), want: newBuild},
		{name: "partial ignores extra and missing", base: partial(withDB(base())), running: []Container{db, ctr("tool", "s-tool-1")}},
		{
			name: "the second container differs", base: base(func(s *Service) { s.Containers = 3 }),
			running: []Container{ctr("app", "s-app-3", hash("h3"), image("c:3"), imageID("cccccccccccc")), ctr("app", "s-app-1"), ctr("app", "s-app-2", image("b:2"), imageID(newID))},
			want: []Item{
				{Service: "app", Kind: KindImage, Deployed: "nginx:1.27", Running: "b:2"},
				{Service: "app", Kind: KindSettings},
			},
		},
		{
			name: "two kinds in table order", base: base(),
			running: app(hash("h2"), imageID(newID)),
			want:    []Item{newBuild[0], settings[0]},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Compare(tt.base, tt.running, tt.onDemand); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Compare() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCompare_ServicesInNameOrder(t *testing.T) {
	names := []string{"svc2", "svc10", "svc1", "svc9", "svc3", "svc8", "svc4", "svc7", "svc5", "svc6"}
	b := Baseline{Services: map[string]Service{}}
	var running []Container
	for _, n := range names {
		b.Services[n] = svc()
		running = append(running, ctr(n, n, hash("h2")))
	}
	var got []string
	for _, i := range Compare(b, running, nil) {
		got = append(got, i.Service)
	}
	want := []string{"svc1", "svc10", "svc2", "svc3", "svc4", "svc5", "svc6", "svc7", "svc8", "svc9"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("service order = %v, want %v", got, want)
	}
}

func TestItemSentence(t *testing.T) {
	tests := []struct {
		item Item
		want string
	}{
		{Item{Kind: KindImage, Deployed: "n:1", Running: "n:2"}, `"app" runs n:2, skipper deployed n:1.`},
		{Item{Kind: KindBuild, Deployed: "n:1, build aaa", Running: "n:1, build bbb"}, `"app" runs another build of n:1.`},
		{Item{Kind: KindSettings}, `"app" runs with other settings than deployed.`},
		{Item{Kind: KindLimits, Deployed: "d", Running: "r"}, `"app": limits changed (r; deployed: d).`},
		{Item{Kind: KindNetworks, Deployed: "a", Running: "a, b"}, `"app": networks changed (a, b; deployed: a).`},
		{Item{Kind: KindMissing, Deployed: "n:1"}, `"app" has no container, skipper deployed n:1.`},
		{Item{Kind: KindExtra, Running: "n:2"}, `"app" runs n:2, but skipper did not deploy it.`},
		{Item{Kind: KindCount, Deployed: "3 containers", Running: "1 container"}, `"app" runs 1 container, skipper deployed 3 containers.`},
		{Item{Kind: "later"}, `"app" differs from what skipper deployed.`},
	}
	for _, tt := range tests {
		tt.item.Service = "app"
		t.Run(string(tt.item.Kind), func(t *testing.T) {
			if got := tt.item.Sentence(); got != tt.want {
				t.Errorf("Sentence() = %s, want %s", got, tt.want)
			}
		})
	}
}

package health

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseList(t *testing.T) {
	ids, listing := parseList([]byte("abc\tnginx:1.27\t/srv/app\tweb\tapp-web-1\n\ndef\tsha256:0123\t/srv/app\tdb\tapp-db-1\r\nghi\n"))

	if want := []string{"abc", "def", "ghi"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
	want := map[string]listed{
		"abc": {Image: "nginx:1.27", WorkingDir: "/srv/app", Service: "web", Name: "app-web-1"},
		"def": {Image: "sha256:0123", WorkingDir: "/srv/app", Service: "db", Name: "app-db-1"},
		"ghi": {},
	}
	if !reflect.DeepEqual(listing, want) {
		t.Errorf("listing = %+v\nwant %+v", listing, want)
	}
}

func TestParseInspect_ReadsComposeLabelsAndState(t *testing.T) {
	out := "abc\t/srv/app/\tweb\t/app-web-1\trunning\thealthy\t0\t\t\t\t0\t0\t\n"

	got, err := parseInspect([]byte(out), map[string]listed{"abc": {Image: "nginx:1.27", WorkingDir: "/srv/app"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := map[string][]psLine{"/srv/app": {{Service: "web", Name: "app-web-1", Image: "nginx:1.27", State: "running", Health: "healthy"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// compose ps reports Health only while running and ExitCode only when exited; inspect always carries both.
func TestParseInspect_GatesHealthAndExitCodeLikeComposePS(t *testing.T) {
	tests := []struct {
		line       string
		wantHealth string
		wantExit   int
	}{
		{"x\t/d\ts\t/n\trunning\tunhealthy\t3\t\t\t\t0\t0\t", "unhealthy", 0},
		{"x\t/d\ts\t/n\texited\tunhealthy\t3\t\t\t\t0\t0\t", "", 3},
		{"x\t/d\ts\t/n\tdead\t\t137\t\t\t\t0\t0\t", "", 137},
		{"x\t/d\ts\t/n\trestarting\tstarting\t1\t\t\t\t0\t0\t", "", 0},
	}
	for _, tt := range tests {
		got, err := parseInspect([]byte(tt.line), nil)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", tt.line, err)
		}
		l := got["/d"][0]
		if l.Health != tt.wantHealth || l.ExitCode != tt.wantExit {
			t.Errorf("%q: health=%q exit=%d, want health=%q exit=%d", tt.line, l.Health, l.ExitCode, tt.wantHealth, tt.wantExit)
		}
	}
}

func TestParseInspect_SortsEachProjectByContainerName(t *testing.T) {
	out := "2\t/d\tb\t/p-b-1\trunning\t\t0\t\t\t\t0\t0\t\n1\t/d\ta\t/p-a-1\trunning\t\t0\t\t\t\t0\t0\t\n"

	got, err := parseInspect([]byte(out), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if lines := got["/d"]; len(lines) != 2 || lines[0].Name != "p-a-1" || lines[1].Name != "p-b-1" {
		t.Errorf("got %+v, want p-a-1 before p-b-1", lines)
	}
}

func TestParseInspect_KeepsAListedContainerWithoutInspectLineAsUnread(t *testing.T) {
	out := "abc\t/srv/app\tweb\t/app-web-1\trunning\t\t0\t\t\t\t0\t0\t\n"
	listing := map[string]listed{
		"abc": {WorkingDir: "/srv/app"},
		"def": {Image: "postgres:16", WorkingDir: "/srv/app/", Service: "db", Name: "app-db-1"},
	}

	got, err := parseInspect([]byte(out), listing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []psLine{
		{Service: "db", Name: "app-db-1", Image: "postgres:16", unread: true},
		{Service: "web", Name: "app-web-1", State: "running"},
	}
	if !reflect.DeepEqual(got["/srv/app"], want) {
		t.Errorf("got %+v\nwant %+v", got["/srv/app"], want)
	}
}

func TestParseInspect_EmptyIsNoProjects(t *testing.T) {
	got, err := parseInspect([]byte("  \n"), nil)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want no projects and no error", got, err)
	}
}

func TestParseInspect_MalformedIsError(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{in: "too\tfew\tcolumns", want: "want 13 columns, got 3"},
		{in: "x\t/d\ts\t/n\texited\t\tNaN\t\t\t\t0\t0\t", want: `exit code "NaN"`},
	} {
		if _, err := parseInspect([]byte(tc.in), nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want it to contain %q", tc.in, err, tc.want)
		}
	}
}

func TestParseInspect_ReadsFacts(t *testing.T) {
	const prefix = "x\t/d\ts\t/n\trunning\t\t0\t"
	const id = "0123456789abcdef0123"
	full := Facts{
		ImageID: "0123456789ab", ConfigHash: "c0ffee", RestartPolicy: "unless-stopped",
		Memory: 536870912, NanoCPUs: 1500000000, Networks: []string{"web"},
	}
	with := func(change func(*Facts)) Facts {
		f := full
		change(&f)
		return f
	}
	for _, tc := range []struct {
		name, columns string
		want          Facts
	}{
		{"full line", "sha256:" + id + "\tc0ffee\tunless-stopped\t536870912\t1500000000\tweb,", full},
		{"image id without prefix", id + "\tc0ffee\tunless-stopped\t536870912\t1500000000\tweb,", full},
		{"no config-hash label", id + "\t\tunless-stopped\t536870912\t1500000000\tweb,", with(func(f *Facts) { f.ConfigHash = "" })},
		{"no networks", id + "\tc0ffee\tunless-stopped\t536870912\t1500000000\t", with(func(f *Facts) { f.Networks = nil })},
		{"networks are sorted", id + "\tc0ffee\tunless-stopped\t536870912\t1500000000\tweb,db,", with(func(f *Facts) { f.Networks = []string{"db", "web"} })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseInspect([]byte(prefix+tc.columns+"\n"), nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if lines := got["/d"]; len(lines) != 1 || !reflect.DeepEqual(lines[0].Facts, tc.want) {
				t.Errorf("got %+v\nwant facts %+v", lines, tc.want)
			}
		})
	}
}

func TestParseInspect_BadFactsAreErrors(t *testing.T) {
	const prefix = "x\t/d\ts\t/n\trunning\t\t0\t"
	for _, tc := range []struct{ name, line, want string }{
		{"memory", prefix + "i\th\tno\tx\t0\t", `docker inspect: memory "x": strconv.ParseInt: parsing "x": invalid syntax`},
		{"nano cpus", prefix + "i\th\tno\t0\ty\t", `docker inspect: nano cpus "y": strconv.ParseInt: parsing "y": invalid syntax`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseInspect([]byte(tc.line), nil)
			if !errors.Is(err, strconv.ErrSyntax) || err.Error() != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
	line := "x\t/d\ts\t/n\trunning\t\t0\ti\th\tno\t0\t0"
	want := `docker inspect: want 13 columns, got 12 in "x\t/d\ts\t/n\trunning\t\t0\ti\th\tno\t0\t0"`
	if _, err := parseInspect([]byte(line), nil); err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestRollup(t *testing.T) {
	tests := []struct {
		name  string
		lines []psLine
		want  Status
	}{
		{
			name:  "healthy when all running and healthy",
			lines: []psLine{{Service: "a", State: "running", Health: "healthy"}, {Service: "b", State: "running", Health: "healthy"}},
			want:  Healthy,
		},
		{
			name:  "healthy when running without a healthcheck",
			lines: []psLine{{Service: "a", State: "running", Health: ""}},
			want:  Healthy,
		},
		{
			name:  "unhealthy when any service unhealthy",
			lines: []psLine{{Service: "a", State: "running", Health: "healthy"}, {Service: "b", State: "running", Health: "unhealthy"}},
			want:  Unhealthy,
		},
		{
			name:  "unhealthy when a service is restarting",
			lines: []psLine{{Service: "a", State: "restarting", Health: ""}},
			want:  Unhealthy,
		},
		{
			name:  "unhealthy when a service exited non-zero",
			lines: []psLine{{Service: "a", State: "exited", ExitCode: 1}},
			want:  Unhealthy,
		},
		{
			// skipper stops on-demand containers after the deploy, often via SIGKILL (137).
			name:  "stopped when an on-demand container exited non-zero",
			lines: []psLine{{Service: "app", Name: "monica-app", State: "exited", ExitCode: 137, onDemand: true}},
			want:  Stopped,
		},
		{
			name:  "unhealthy when an on-demand container is restarting",
			lines: []psLine{{Service: "app", Name: "monica-app", State: "restarting", onDemand: true}},
			want:  Unhealthy,
		},
		{
			name:  "starting when any service still starting and none unhealthy",
			lines: []psLine{{Service: "a", State: "running", Health: "healthy"}, {Service: "b", State: "running", Health: "starting"}},
			want:  Starting,
		},
		{
			name:  "unhealthy dominates starting",
			lines: []psLine{{Service: "a", State: "running", Health: "starting"}, {Service: "b", State: "running", Health: "unhealthy"}},
			want:  Unhealthy,
		},
		{
			name:  "unknown when any container was not read, even beside an unhealthy one",
			lines: []psLine{{Service: "a", State: "running", Health: "unhealthy"}, {Service: "b", unread: true}},
			want:  Unknown,
		},
		{
			name:  "stopped when there are no containers",
			lines: nil,
			want:  Stopped,
		},
		{
			name:  "stopped when all exited cleanly",
			lines: []psLine{{Service: "a", State: "exited", ExitCode: 0}},
			want:  Stopped,
		},
		{
			name:  "health field wins over state",
			lines: []psLine{{Service: "a", State: "running", Health: "unhealthy"}},
			want:  Unhealthy,
		},
		{
			name:  "running service alongside a cleanly-exited one-shot is healthy",
			lines: []psLine{{Service: "app", State: "running", Health: "healthy"}, {Service: "migrate", State: "exited", ExitCode: 0}},
			want:  Healthy,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rollup(tt.lines); got != tt.want {
				t.Errorf("rollup = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestServicesOf(t *testing.T) {
	svcs := servicesOf([]psLine{{Service: "app", Image: "nextcloud:30.0.2", State: "running", Health: "healthy"}})
	if len(svcs) != 1 {
		t.Fatalf("expected 1 service, got %d", len(svcs))
	}
	if svcs[0] != (ServiceHealth{Name: "app", Image: "nextcloud:30.0.2", State: "running", Health: "healthy", Status: Healthy}) {
		t.Errorf("unexpected service: %+v", svcs[0])
	}
	if servicesOf(nil) != nil {
		t.Error("expected nil services for no lines")
	}
}

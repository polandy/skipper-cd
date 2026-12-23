package health

import (
	"context"
	"strings"
	"testing"
	"text/template"
)

// inspectedContainer mirrors the docker CLI's typed inspect struct field names.
type inspectedContainer struct {
	ID         string
	Name       string
	Image      string
	HostConfig struct {
		RestartPolicy    struct{ Name string }
		Memory, NanoCPUs int64
	}
	NetworkSettings struct{ Networks map[string]struct{} }
	Config          *struct{ Labels map[string]string }
	State           *struct {
		Status   string
		Health   *struct{ Status string }
		ExitCode int
	}
}

func TestInspectColumns_ExecuteAgainstTheTypedInspectStruct(t *testing.T) {
	tmpl, err := template.New("inspect").Option("missingkey=error").Parse(inspectArgs[len(inspectArgs)-1])
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	c := inspectedContainer{ID: "abc", Name: "/app-web-1", Image: "sha256:0123"}
	c.HostConfig.RestartPolicy.Name = "always"
	c.HostConfig.Memory, c.HostConfig.NanoCPUs = 1024, 2000
	c.NetworkSettings.Networks = map[string]struct{}{"web": {}, "db": {}}
	c.Config = &struct{ Labels map[string]string }{Labels: map[string]string{workingDirLabel: "/srv/app", serviceLabel: "web", "com.docker.compose.config-hash": "c0ffee"}}
	c.State = &struct {
		Status   string
		Health   *struct{ Status string }
		ExitCode int
	}{Status: "running"}

	var b strings.Builder
	if err := tmpl.Execute(&b, c); err != nil {
		t.Fatalf("template does not fit the typed inspect struct: %v", err)
	}
	if want := "abc\t/srv/app\tweb\t/app-web-1\trunning\t\t0\tsha256:0123\tc0ffee\talways\t1024\t2000\tdb,web,"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestListContainers_RunsExactlyTwoDockerCalls(t *testing.T) {
	out := dockerHost(healthyIn("/srv/app", "web"))

	if _, err := newTestPoller(out, nil, nil, nil).listContainers(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(out.calls) != 2 {
		t.Fatalf("got %d calls, want 2: %v", len(out.calls), out.calls)
	}
	want := strings.Join([]string{
		`{{.ID}}`,
		`{{index .Config.Labels "com.docker.compose.project.working_dir"}}`,
		`{{index .Config.Labels "com.docker.compose.service"}}`,
		`{{.Name}}`,
		`{{.State.Status}}`,
		`{{if .State.Health}}{{.State.Health.Status}}{{end}}`,
		`{{.State.ExitCode}}`,
		`{{.Image}}`,
		`{{index .Config.Labels "com.docker.compose.config-hash"}}`,
		`{{.HostConfig.RestartPolicy.Name}}`,
		`{{.HostConfig.Memory}}`,
		`{{.HostConfig.NanoCPUs}}`,
		`{{range $k, $v := .NetworkSettings.Networks}}{{$k}},{{end}}`,
	}, "\t")
	if args := out.calls[1]; len(args) < 4 || args[2] != "--format" || args[3] != want {
		t.Errorf("inspect argv = %q, want --format %q", args, want)
	}
}

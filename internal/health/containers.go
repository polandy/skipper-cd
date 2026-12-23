package health

import (
	"context"
	"strings"
)

const (
	workingDirLabel = "com.docker.compose.project.working_dir"
	serviceLabel    = "com.docker.compose.service"
	configHashLabel = "com.docker.compose.config-hash"
)

// listArgs lists all compose service containers, stopped ones included, one-off run containers excluded.
var listArgs = []string{
	"ps", "--all", "--no-trunc",
	"--filter", "label=" + workingDirLabel,
	"--filter", "label=com.docker.compose.oneoff=False",
	"--format", strings.Join(listColumns, "\t"),
}

// listColumns are listArgs' tab-separated fields, in parse order.
var listColumns = []string{
	"{{.ID}}",
	"{{.Image}}",
	`{{.Label "` + workingDirLabel + `"}}`,
	`{{.Label "` + serviceLabel + `"}}`,
	"{{.Names}}",
}

// Indexes into inspectColumns, as parseInspect reads them.
const (
	colID = iota
	colWorkingDir
	colService
	colName
	colState
	colHealth
	colExitCode
	colImageID
	colConfigHash
	colRestartPolicy
	colMemory
	colNanoCPUs
	colNetworks
)

// Fields must exist on docker's typed inspect struct (ID, not Id), or a container without healthcheck prints nothing.
var inspectColumns = []string{
	colID:         "{{.ID}}",
	colWorkingDir: `{{index .Config.Labels "` + workingDirLabel + `"}}`,
	colService:    `{{index .Config.Labels "` + serviceLabel + `"}}`,
	colName:       "{{.Name}}",
	colState:      "{{.State.Status}}",
	colHealth:     "{{if .State.Health}}{{.State.Health.Status}}{{end}}",
	colExitCode:   "{{.State.ExitCode}}",

	colImageID:       "{{.Image}}",
	colConfigHash:    `{{index .Config.Labels "` + configHashLabel + `"}}`,
	colRestartPolicy: "{{.HostConfig.RestartPolicy.Name}}",
	colMemory:        "{{.HostConfig.Memory}}",
	colNanoCPUs:      "{{.HostConfig.NanoCPUs}}",
	colNetworks:      "{{range $k, $v := .NetworkSettings.Networks}}{{$k}},{{end}}",
}

// inspectArgs precede the container IDs in the batched inspect.
var inspectArgs = []string{"inspect", "--format", strings.Join(inspectColumns, "\t")}

// listContainers reads all container state in two docker calls (ADR-0069); only an inspect that printed nothing fails.
func (p *Poller) listContainers(ctx context.Context) (map[string][]psLine, error) {
	out, err := p.out.Output(ctx, "", "docker", listArgs...)
	if err != nil {
		return nil, err
	}
	ids, listing := parseList(out)
	if len(ids) == 0 {
		return map[string][]psLine{}, nil
	}
	return inspectContainers(ctx, p.out, ids, listing)
}

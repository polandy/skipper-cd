package applink

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// containerRef is one running compose container, keyed by its project working_dir label.
type containerRef struct {
	ID         string
	WorkingDir string
}

var psColumns = []string{
	`{{.ID}}`,
	`{{.Label "com.docker.compose.project.working_dir"}}`,
}

// Running containers only: a stopped stack has nothing Traefik routes to.
var psArgs = []string{
	"ps",
	"--filter", "label=com.docker.compose.project",
	"--format", strings.Join(psColumns, "\t"),
}

// Homelab setups run Traefik with exposedByDefault=false, so a missing label means not exposed.
const enableLabel = "traefik.enable"

var routerRuleKey = regexp.MustCompile(`^traefik\.http\.routers\.[^.]+\.rule$`)

// Handles both v2 `Host(a) || Host(b)` and v3 variadic `Host(a,b)`; HostRegexp is skipped as it names no single clickable host.
var (
	hostCall    = regexp.MustCompile(`Host\(([^)]*)\)`)
	hostLiteral = regexp.MustCompile("`([^`]*)`")
)

func (d *Detector) listContainers(ctx context.Context) ([]containerRef, error) {
	out, err := d.out.Output(ctx, "", "docker", psArgs...)
	if err != nil {
		return nil, err
	}
	return parsePS(out), nil
}

// parsePS skips lines with no ID or no working_dir label.
func parsePS(out []byte) []containerRef {
	var refs []containerRef
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		id, dir, _ := strings.Cut(line, "\t")
		if id == "" || dir == "" {
			continue
		}
		refs = append(refs, containerRef{ID: id, WorkingDir: dir})
	}
	return refs
}

func (d *Detector) inspectLabels(ctx context.Context, refs []containerRef) ([]map[string]string, error) {
	args := make([]string, 0, len(refs)+2)
	args = append(args, "inspect", "--format", `{{json .Config.Labels}}`)
	for _, r := range refs {
		args = append(args, r.ID)
	}
	out, err := d.out.Output(ctx, "", "docker", args...)
	if err != nil {
		return nil, err
	}
	return parseLabelLines(out), nil
}

// parseLabelLines yields a nil map for a "null" or unparsable line rather than failing the batch.
func parseLabelLines(out []byte) []map[string]string {
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	maps := make([]map[string]string, len(lines))
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var m map[string]string
		if json.Unmarshal([]byte(line), &m) == nil {
			maps[i] = m
		}
	}
	return maps
}

// hostsByWorkingDir collects Host() literals of traefik.enable=true containers per working_dir, tolerating vanished containers.
func hostsByWorkingDir(refs []containerRef, labelMaps []map[string]string) map[string][]string {
	sets := map[string]map[string]struct{}{}
	for i, ref := range refs {
		if i >= len(labelMaps) {
			break
		}
		labels := labelMaps[i]
		if labels[enableLabel] != "true" {
			continue
		}
		for key, val := range labels {
			if !routerRuleKey.MatchString(key) {
				continue
			}
			for _, host := range extractHosts(val) {
				set, ok := sets[ref.WorkingDir]
				if !ok {
					set = map[string]struct{}{}
					sets[ref.WorkingDir] = set
				}
				set[host] = struct{}{}
			}
		}
	}

	result := make(map[string][]string, len(sets))
	for dir, set := range sets {
		hosts := make([]string, 0, len(set))
		for h := range set {
			hosts = append(hosts, h)
		}
		sort.Strings(hosts)
		result[dir] = hosts
	}
	return result
}

// extractHosts pulls the hostnames out of a rule's Host(...) calls.
func extractHosts(rule string) []string {
	var hosts []string
	for _, call := range hostCall.FindAllStringSubmatch(rule, -1) {
		for _, m := range hostLiteral.FindAllStringSubmatch(call[1], -1) {
			if h := strings.TrimSpace(m[1]); h != "" {
				hosts = append(hosts, h)
			}
		}
	}
	return hosts
}

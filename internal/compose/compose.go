// Package compose is a minimal read-only docker-compose.yml parser modelling only the fields skipper reads.
package compose

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/regularfile"
)

// FileName is the compose file skipper reads per stack.
const FileName = "docker-compose.yml"

// MaxFileBytes caps a compose file read: the file comes from a Git push.
const MaxFileBytes = 1 << 20

// DefaultDockerfile is compose's default when build: names no dockerfile.
const DefaultDockerfile = "Dockerfile"

// File is a parsed docker-compose.yml.
type File struct {
	Include  []any              `yaml:"include"`
	Services map[string]Service `yaml:"services"`
	Networks map[string]any     `yaml:"networks"`
}

// Service is one compose service. Only the fields skipper acts on are read.
type Service struct {
	Image         string       `yaml:"image"`
	Build         any          `yaml:"build"`
	Ports         []any        `yaml:"ports"`
	Healthcheck   *Healthcheck `yaml:"healthcheck"`
	ContainerName string       `yaml:"container_name"`
	Extends       any          `yaml:"extends"`
}

// Healthcheck keeps timings as written so an uninterpolated `${VAR}` falls back to Docker's default.
type Healthcheck struct {
	Interval    string `yaml:"interval"`
	Timeout     string `yaml:"timeout"`
	StartPeriod string `yaml:"start_period"`
	Retries     string `yaml:"retries"`
}

// Docker's healthcheck defaults, used for any timing a healthcheck leaves out.
const (
	defaultHealthInterval = 30 * time.Second
	defaultHealthTimeout  = 30 * time.Second
	defaultHealthRetries  = 3
)

// ReadinessBudget is start_period + (retries+1) × interval + timeout, Docker's time to decide.
func (h *Healthcheck) ReadinessBudget() time.Duration {
	if h == nil {
		return 0
	}
	retries, err := strconv.Atoi(h.Retries)
	if err != nil || retries <= 0 {
		retries = defaultHealthRetries
	}
	interval := durationOr(h.Interval, defaultHealthInterval)
	return durationOr(h.StartPeriod, 0) + time.Duration(retries+1)*interval + durationOr(h.Timeout, defaultHealthTimeout)
}

// durationOr parses a compose duration, or returns def when it is empty, invalid or not positive.
func durationOr(s string, def time.Duration) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

// PublishesPorts reports whether the service publishes any host port.
func (s Service) PublishesPorts() bool { return len(s.Ports) > 0 }

// HasHealthcheck reports whether the service defines a compose healthcheck.
func (s Service) HasHealthcheck() bool { return s.Healthcheck != nil }

// ReadinessBudget is the longest service readiness budget in the file; 0 without any healthcheck.
func (f *File) ReadinessBudget() time.Duration {
	var budget time.Duration
	for _, svc := range f.Services {
		budget = max(budget, svc.Healthcheck.ReadinessBudget())
	}
	return budget
}

// HasContainerName reports whether the service pins a container_name, which compose cannot scale.
func (s Service) HasContainerName() bool { return s.ContainerName != "" }

// Parse reads and parses a docker-compose.yml.
func Parse(path string) (*File, error) {
	data, err := regularfile.ReadFile(path, MaxFileBytes, regularfile.FollowLinks)
	if err != nil {
		return nil, fmt.Errorf("read compose file: %w", err)
	}
	return parseBytes(data)
}

func parseBytes(data []byte) (*File, error) {
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse compose file: %w", err)
	}
	return &f, nil
}

// maxReferencedFiles bounds the include/extends walk, which a Git push controls.
const maxReferencedFiles = 64

// ReferencedFiles returns the files the compose file at path pulls in through include: and extends: file:,
// transitively, as existing regular paths (a missing or interpolated one is left to compose to report).
func ReferencedFiles(path string) []string {
	var out []string
	seen := map[string]bool{filepath.Clean(path): true}
	queue := []string{filepath.Clean(path)}
	for len(queue) > 0 && len(out) < maxReferencedFiles {
		cur := queue[0]
		queue = queue[1:]
		f, err := Parse(cur)
		if err != nil {
			continue // compose itself reports an unparseable file at up
		}
		for _, ref := range f.references(filepath.Dir(cur)) {
			if seen[ref] {
				continue
			}
			seen[ref] = true
			if info, err := os.Stat(ref); err != nil || !info.Mode().IsRegular() {
				continue
			}
			out = append(out, ref)
			queue = append(queue, ref)
		}
	}
	return out
}

// references lists the paths include: and extends: file: name, resolved against dir; env_file of an include entry counts too.
func (f *File) references(dir string) []string {
	raw := f.includePaths()
	for _, inc := range f.Include {
		if entry, ok := inc.(map[string]any); ok {
			raw = append(raw, stringsOf(entry["env_file"])...)
		}
	}
	for _, svc := range f.Services {
		if ext, ok := svc.Extends.(map[string]any); ok {
			raw = append(raw, stringsOf(ext["file"])...)
		}
	}
	return resolvePaths(raw, dir)
}

// includePaths lists the compose files include: names, as written.
func (f *File) includePaths() []string {
	var raw []string
	for _, inc := range f.Include {
		switch v := inc.(type) {
		case string:
			raw = append(raw, v)
		case map[string]any:
			raw = append(raw, stringsOf(v["path"])...)
		}
	}
	return raw
}

// resolvePaths makes paths absolute against dir, leaving out interpolated ones.
func resolvePaths(raw []string, dir string) []string {
	var out []string
	for _, r := range raw {
		if r == "" || strings.Contains(r, "$") {
			continue
		}
		if !filepath.IsAbs(r) {
			r = filepath.Join(dir, r)
		}
		out = append(out, filepath.Clean(r))
	}
	return out
}

// stringsOf reads a YAML scalar string or a list of them.
func stringsOf(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

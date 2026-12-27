// Package compose is a minimal read-only docker-compose.yml parser modelling only the fields skipper reads.
package compose

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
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

	extends []any // every document's extends:, set for several documents only
}

// UsesExtends reports whether compose resolves any extends:, also one a later document replaced or reset.
func (f *File) UsesExtends() bool { return len(f.extendsEntries()) > 0 }

func (f *File) extendsEntries() []any {
	if f.extends != nil {
		return f.extends
	}
	var out []any
	for _, svc := range f.Services {
		if svc.Extends != nil {
			out = append(out, svc.Extends)
		}
	}
	return out
}

// Service is one compose service. Only the fields skipper acts on are read.
type Service struct {
	Image         string       `yaml:"image"`
	Build         any          `yaml:"build"`
	Ports         []any        `yaml:"ports"`
	Healthcheck   *Healthcheck `yaml:"healthcheck"`
	ContainerName string       `yaml:"container_name"`
	Extends       any          `yaml:"extends"`
	Environment   any          `yaml:"environment"`
	Volumes       []any        `yaml:"volumes"`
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

// EnvNames returns the names of the service's environment entries, never a value.
func (s Service) EnvNames() []string {
	var names []string
	switch env := s.Environment.(type) {
	case map[string]any:
		for key := range env {
			names = append(names, key)
		}
	case map[any]any: // yaml.v3's shape once any key is not a string
		for key := range env {
			names = append(names, fmt.Sprint(key))
		}
	case []any:
		for _, entry := range stringsOf(env) {
			name, _, _ := strings.Cut(entry, "=")
			names = append(names, name)
		}
	}
	return sortedNames(names)
}

// VolumeTargets returns the container paths of the service's volumes.
func (s Service) VolumeTargets() []string {
	var targets []string
	for _, volume := range s.Volumes {
		switch v := volume.(type) {
		case string:
			parts := splitShortVolume(v)
			targets = append(targets, parts[min(1, len(parts)-1)])
		case map[string]any:
			if target, ok := v["target"].(string); ok {
				targets = append(targets, target)
			}
		}
	}
	return sortedNames(targets)
}

// splitShortVolume cuts source:target[:mode] at its colons, but not at those inside ${...}.
func splitShortVolume(v string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '{':
			depth++
		case v[i] == '}':
			depth--
		case v[i] == ':' && depth == 0:
			parts = append(parts, v[start:i])
			start = i + 1
		}
	}
	return append(parts, v[start:])
}

// sortedNames sorts names, without duplicates and empty ones.
func sortedNames(names []string) []string {
	slices.Sort(names)
	names = slices.DeleteFunc(slices.Compact(names), func(n string) bool { return n == "" })
	if len(names) == 0 {
		return nil
	}
	return names
}

// Parse reads and parses a docker-compose.yml.
func Parse(path string) (*File, error) {
	data, err := regularfile.ReadFile(path, MaxFileBytes, regularfile.FollowLinks)
	if err != nil {
		return nil, fmt.Errorf("read compose file: %w", err)
	}
	return ParseBytes(data)
}

// ParseBytes parses the content of a compose file, all its YAML documents merged.
func ParseBytes(data []byte) (*File, error) {
	var f File
	merged, found, err := mergeDocuments(data)
	switch {
	case err != nil:
	case merged == nil:
		err = yaml.Unmarshal(data, &f)
	default:
		err = merged.Decode(&f)
	}
	if err != nil {
		if firstDocumentReads(data) {
			err = fmt.Errorf("%w: %w", ErrLaterDocument, err)
		}
		return nil, fmt.Errorf("parse compose file: %w", err)
	}
	if found != nil {
		f.Include, f.extends = found.include, found.extends
	}
	return &f, nil
}

// ParseFirstDocument reads path as an older skipper did, ignoring every document after the first.
func ParseFirstDocument(path string) (*File, error) {
	data, err := regularfile.ReadFile(path, MaxFileBytes, regularfile.FollowLinks)
	if err != nil {
		return nil, fmt.Errorf("read compose file: %w", err)
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse compose file: %w", err)
	}
	return &f, nil
}

// maxReferencedFiles bounds the include/extends walk, which a Git push controls; later documents get as many again.
const maxReferencedFiles = 64

// ErrTooManyReferences marks later documents that lead to more files than the walk follows.
var ErrTooManyReferences = errors.New("later YAML documents name too many files")

// ReferencedFiles returns the files the compose file at path pulls in through include: and extends: file:,
// transitively, as existing regular paths (a missing or interpolated one is left to compose to report).
// What the first documents name is walked as for single-document files; later documents add their own.
// The error wraps ErrLaterDocument or ErrTooManyReferences; the list is then incomplete.
func ReferencedFiles(path string) ([]string, error) {
	first := newReferenceWalk(path)
	first.run(ParseFirstDocument, maxReferencedFiles, func() int { return len(first.files) })
	if !first.severalDocuments() {
		return first.files, nil
	}

	all := newReferenceWalk(path)
	named := map[string]bool{}
	for _, file := range first.files {
		named[file] = true
	}
	var later []string
	further := func() int {
		for ; all.counted < len(all.files); all.counted++ {
			if file := all.files[all.counted]; !named[file] {
				later = append(later, file)
			}
		}
		return len(later)
	}
	all.run(Parse, maxReferencedFiles+1, further)
	err := all.unreadable()
	if further() > maxReferencedFiles {
		err = cmp.Or(err, fmt.Errorf("%s: %w: more than %d beyond the first documents; name fewer files in include and extends", path, ErrTooManyReferences, maxReferencedFiles))
	}
	return append(first.files, later...), err
}

// ReferencedFilesOfFirstDocuments is ReferencedFiles as an older skipper saw it, see ParseFirstDocument.
func ReferencedFilesOfFirstDocuments(path string) []string {
	walk := newReferenceWalk(path)
	walk.run(ParseFirstDocument, maxReferencedFiles, func() int { return len(walk.files) })
	return walk.files
}

// referenceWalk follows include: and extends: breadth first.
type referenceWalk struct {
	queue, parsed, files []string
	seen, composeFiles   map[string]bool // composeFiles are named as one, also if env_file names them too
	broken               map[string]error
	counted              int
}

func newReferenceWalk(path string) *referenceWalk {
	root := filepath.Clean(path)
	return &referenceWalk{queue: []string{root}, seen: map[string]bool{root: true}, composeFiles: map[string]bool{root: true}, broken: map[string]error{}}
}

// run parses queued files until size reaches limit.
func (w *referenceWalk) run(parse func(string) (*File, error), limit int, size func() int) {
	for len(w.queue) > 0 && size() < limit {
		cur := w.queue[0]
		w.queue = w.queue[1:]
		w.parsed = append(w.parsed, cur)
		f, err := parse(cur)
		if errors.Is(err, ErrLaterDocument) {
			w.broken[cur] = err
			f, err = ParseFirstDocument(cur)
		}
		if err != nil {
			continue // compose itself reports an unparseable file at up
		}
		dir := filepath.Dir(cur)
		for _, ref := range resolvePaths(f.composeReferences(), dir) {
			w.composeFiles[ref] = true
		}
		for _, ref := range f.references(dir) {
			if w.seen[ref] {
				continue
			}
			w.seen[ref] = true
			if info, err := os.Stat(ref); err != nil || !info.Mode().IsRegular() {
				continue
			}
			w.files = append(w.files, ref)
			w.queue = append(w.queue, ref)
		}
	}
}

// severalDocuments reports whether any parsed file holds more than one document.
func (w *referenceWalk) severalDocuments() bool {
	return slices.ContainsFunc(w.parsed, func(path string) bool {
		data, err := regularfile.ReadFile(path, MaxFileBytes, regularfile.FollowLinks)
		if err != nil {
			return false // Parse reads nothing from it either
		}
		merged, _, err := mergeDocuments(data)
		return merged != nil || err != nil
	})
}

// unreadable is the error of the first broken compose file; an env file is none.
func (w *referenceWalk) unreadable() error {
	for _, path := range w.parsed {
		if err := w.broken[path]; err != nil && w.composeFiles[path] {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

// references lists the paths include: and extends: file: name, resolved against dir; env_file of an include entry counts too.
func (f *File) references(dir string) []string {
	return resolvePaths(append(f.composeReferences(), f.includeEnvFiles()...), dir)
}

// composeReferences lists the compose files include: and extends: file: name, as written.
func (f *File) composeReferences() []string {
	raw := f.includePaths()
	for _, extends := range f.extendsEntries() {
		if ext, ok := extends.(map[string]any); ok {
			raw = append(raw, stringsOf(ext["file"])...)
		}
	}
	return raw
}

// IncludedEnvFiles returns the env_file entries of the include: sections of the compose file at path and the files it pulls in.
func IncludedEnvFiles(path string) []string {
	var out []string
	files, _ := ReferencedFiles(path) // the deploy reports the error; what reads is still named
	for _, file := range append([]string{path}, files...) {
		f, err := Parse(file)
		if errors.Is(err, ErrLaterDocument) {
			f, err = ParseFirstDocument(file)
		}
		if err != nil {
			continue // it names no input either
		}
		out = append(out, resolvePaths(f.includeEnvFiles(), filepath.Dir(file))...)
	}
	return out
}

// includeEnvFiles lists the env files include: names, as written.
func (f *File) includeEnvFiles() []string {
	var raw []string
	for _, inc := range f.Include {
		if entry, ok := inc.(map[string]any); ok {
			raw = append(raw, stringsOf(entry["env_file"])...)
		}
	}
	return raw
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

// ParseRecorded reads a version that is deployed or being restored, see ParseRecordedBytes.
func ParseRecorded(path string) (*File, error) {
	data, err := regularfile.ReadFile(path, MaxFileBytes, regularfile.FollowLinks)
	if err != nil {
		return nil, fmt.Errorf("read compose file: %w", err)
	}
	return ParseRecordedBytes(data)
}

// ParseRecordedBytes is ParseBytes for every reader of a version that already runs: a file refused for its
// later documents reads as the older skipper that deployed it did, from its first document alone.
// Refusing a new version is the deploy's job, through ReferencedFiles.
func ParseRecordedBytes(data []byte) (*File, error) {
	f, err := ParseBytes(data)
	if !errors.Is(err, ErrLaterDocument) {
		return f, err
	}
	slog.Debug("reading a compose file from its first document alone", "err", err)
	var first File
	if err := yaml.Unmarshal(data, &first); err != nil {
		return nil, fmt.Errorf("parse compose file: %w", err)
	}
	return &first, nil
}

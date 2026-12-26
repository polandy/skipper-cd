package updatenotes

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/fsatomic"
	"github.com/polandy/skipper-cd/internal/redact"
)

const storeVersion = 1

// Errors of SetDone.
var (
	ErrUnknownStep   = errors.New("updatenotes: no such step")
	ErrUnknownRecord = ErrNoRecord
)

type storeFile struct {
	Version int      `yaml:"version"`
	Records []Record `yaml:"records"`
}

// Store keeps the records in a state file.
type Store struct {
	path string

	mu      sync.Mutex
	records map[string]Record
}

// OpenStore reads the file at path; a missing or unreadable one is an empty store.
func OpenStore(path string) *Store {
	s := &Store{path: path, records: map[string]Record{}}
	var f storeFile
	data, err := os.ReadFile(path)
	if err == nil {
		err = yaml.Unmarshal(data, &f)
	}
	if err == nil && f.Version > storeVersion {
		err = fmt.Errorf("version %d is newer than %d", f.Version, storeVersion)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		slog.Warn("update notes state unreadable, starting empty", "path", path, "err", err)
	default:
		for _, r := range f.Records {
			s.records[Key(r.Stack, r.Service)] = r
		}
	}
	return s
}

// Key names the record of one service.
func Key(stack, service string) string { return stack + "/" + service }

// Get returns the record of one service.
func (s *Store) Get(stack, service string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[Key(stack, service)]
	return r.mapText(keep), ok
}

// All returns every record, ordered by key.
func (s *Store) All() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sorted()
}

// Put stores r with secrets masked; on a failed write it is kept in memory.
func (s *Store) Put(r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[Key(r.Stack, r.Service)] = r.mapText(redact.FreeText)
	return s.save()
}

// Merge stores r after merge has moved into it what the stored record of the service holds, in one step.
func (s *Store) Merge(r Record, merge func(old Record, r *Record)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := Key(r.Stack, r.Service)
	merge(s.records[key].mapText(keep), &r)
	s.records[key] = r.mapText(redact.FreeText)
	return s.save()
}

// Update changes the stored record of a service in one step; without one it does nothing.
func (s *Store) Update(stack, service string, change func(*Record)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := Key(stack, service)
	stored, ok := s.records[key]
	if !ok {
		return nil
	}
	r := stored.mapText(keep)
	change(&r)
	s.records[key] = r.mapText(redact.FreeText)
	return s.save()
}

// SetDone ticks or unticks one step of a service's record; on a failed write nothing changes.
func (s *Store) SetDone(stack, service, stepID string, done bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := Key(stack, service)
	old, ok := s.records[key]
	if !ok {
		return ErrUnknownRecord
	}
	if !slices.ContainsFunc(old.Steps, func(step Step) bool { return step.ID == stepID }) {
		return ErrUnknownStep
	}
	r := old.mapText(keep)
	r.Done = slices.DeleteFunc(r.Done, func(id string) bool { return id == stepID })
	if done {
		r.Done = append(r.Done, stepID)
	}
	s.records[key] = r
	if err := s.save(); err != nil {
		s.records[key] = old
		return err
	}
	return nil
}

// Keep drops every record whose key is not in keys.
func (s *Store) Keep(keys map[string]bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.records)
	maps.DeleteFunc(s.records, func(key string, _ Record) bool { return !keys[key] })
	if len(s.records) == before {
		return nil
	}
	return s.save()
}

func (s *Store) sorted() []Record {
	var out []Record
	for _, key := range slices.Sorted(maps.Keys(s.records)) {
		out = append(out, s.records[key].mapText(keep))
	}
	return out
}

func (s *Store) save() error {
	data, err := yaml.Marshal(storeFile{Version: storeVersion, Records: s.sorted()})
	if err != nil {
		return fmt.Errorf("marshal update notes state: %w", err)
	}
	if err := fsatomic.WriteFile(s.path, data, fsatomic.PrivateFileMode); err != nil {
		return fmt.Errorf("save update notes state: %w", err)
	}
	return nil
}

func keep(text string) string { return text }

// mapText is a deep copy with f applied to every free text; stack, service, image, running and target tags and step IDs stay as they are.
func (r Record) mapText(f func(string) string) Record {
	apply := func(texts ...*string) {
		for _, t := range texts {
			*t = f(*t)
		}
	}
	all := func(texts []string) []string {
		texts = slices.Clone(texts)
		for i := range texts {
			apply(&texts[i])
		}
		return texts
	}
	apply(&r.Level, &r.Rule, &r.Line, &r.Stop, &r.Why, &r.Model)
	r.Done = slices.Clone(r.Done)
	r.Steps = slices.Clone(r.Steps)
	for i := range r.Steps {
		s := &r.Steps[i]
		apply(&s.Text, &s.Why, &s.Quote, &s.Version, &s.URL, &s.Touches)
	}
	r.Releases = slices.Clone(r.Releases)
	for i := range r.Releases {
		ref := &r.Releases[i]
		apply(&ref.Tag, &ref.URL)
		ref.Words, ref.Names = all(ref.Words), all(ref.Names)
	}
	r.Dropped = slices.Clone(r.Dropped)
	for i := range r.Dropped {
		apply(&r.Dropped[i].Text, &r.Dropped[i].Reason)
	}
	return r
}

// Package updatenotes says what an available update asks of the operator (see docs/dev/update-notes-spec.md).
package updatenotes

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

const stepIDLen = 12

// When places a step relative to the change in Git.
type When string

// The times a step belongs to.
const (
	WhenFirst  When = "first"
	WhenBefore When = "before"
	WhenChange When = "change"
	WhenAfter  When = "after"
)

// Origin says where a step comes from.
type Origin string

// The origins of a step.
const (
	OriginRule  Origin = "rule"
	OriginNotes Origin = "notes"
)

// Step is one thing to do or check; ID is stable across runs.
type Step struct {
	ID      string `json:"id"`
	When    When   `json:"when"`
	Text    string `json:"text"`
	Why     string `json:"why,omitempty"` // rule steps only
	Origin  Origin `json:"origin"`
	Quote   string `json:"quote,omitempty"` // notes steps only
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
	Touches string `json:"touches,omitempty"`
	Backup  bool   `json:"backup,omitempty"`
}

// StepID names a step by its origin and key.
func StepID(origin Origin, key string) string {
	sum := sha256.Sum256([]byte(string(origin) + "\n" + key))
	return hex.EncodeToString(sum[:])[:stepIDLen]
}

// State is what is known about an update's notes.
type State string

// The states of a record.
const (
	StateNotRead State = "not_read"
	StateReading State = "reading"
	StateNothing State = "nothing"
	StateTodo    State = "todo"
	StateUnclear State = "unclear"
	StateNoNotes State = "no_notes"
	StateOffline State = "offline"
)

// ReleaseRef is one release between the running and the target version.
type ReleaseRef struct {
	Tag      string   `json:"tag" yaml:"tag"`
	URL      string   `json:"url" yaml:"url"`
	Words    []string `json:"words,omitempty" yaml:"words,omitempty"`
	Names    []string `json:"names,omitempty" yaml:"names,omitempty"`
	LinkOnly bool     `json:"link_only,omitempty" yaml:"link_only,omitempty"`
	Cut      bool     `json:"cut,omitempty" yaml:"cut,omitempty"`
	Read     bool     `json:"read,omitempty" yaml:"read,omitempty"`     // set by the model stage
	Unseen   bool     `json:"unseen,omitempty" yaml:"unseen,omitempty"` // added by a rebuild after the reading
}

// Dropped is a statement of the model that was not kept, or a release that could not be read (Text is its tag).
type Dropped struct {
	Text   string `json:"text" yaml:"text"`
	Reason string `json:"reason" yaml:"reason"`
}

// Record is everything known about one available update.
type Record struct {
	Stack    string       `json:"stack" yaml:"stack"`
	Service  string       `json:"service" yaml:"service"`
	Image    string       `json:"image" yaml:"image"`
	Running  string       `json:"running" yaml:"running"`
	Target   string       `json:"target" yaml:"target"`
	Level    string       `json:"level" yaml:"level"`
	Rule     string       `json:"rule" yaml:"rule"`
	Line     string       `json:"line" yaml:"line"`
	Stop     string       `json:"stop" yaml:"stop"`
	State    State        `json:"state" yaml:"state"`
	Why      string       `json:"why" yaml:"why"` // one sentence for unclear, no_notes, offline
	Steps    []Step       `json:"steps" yaml:"steps"`
	Done     []string     `json:"done" yaml:"done"`         // IDs of ticked steps
	Releases []ReleaseRef `json:"releases" yaml:"releases"` // oldest first
	Dropped  []Dropped    `json:"dropped" yaml:"dropped"`
	Model    string       `json:"model" yaml:"model"`
	ReadAt   time.Time    `json:"read_at" yaml:"read_at"`
	Seconds  float64      `json:"seconds" yaml:"seconds"`
	BuiltAt  time.Time    `json:"built_at" yaml:"built_at"`
	// FetchOwed says the release notes still have to be fetched.
	FetchOwed bool `json:"-" yaml:"fetch_owed,omitempty"`
	// TriedAt is the last request for this service's notes.
	TriedAt time.Time `json:"-" yaml:"tried_at,omitempty"`
}

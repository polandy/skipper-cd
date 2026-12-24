// Package updatenotes says what an available update asks of the operator (see docs/dev/update-notes-spec.md).
package updatenotes

import (
	"crypto/sha256"
	"encoding/hex"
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

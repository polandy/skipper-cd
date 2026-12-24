// Package audit keeps a durable per-stack log of terminal deploy outcomes beyond the event ring (ADR-0033).
package audit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/fsatomic"
)

const (
	// DefaultPerStackCap is per stack so a busy stack cannot evict a quiet one's history.
	DefaultPerStackCap = 200
	auditFileName      = "deploy-audit.jsonl"
	// compactionSlack amortises compaction instead of rewriting on every append.
	compactionSlack = 8
)

// auditableStatuses are the terminal outcomes worth an audit record.
var auditableStatuses = map[events.Status]bool{
	events.StatusSuccess:             true,
	events.StatusFailed:              true,
	events.StatusRolledBack:          true,
	events.StatusRolledBackUnhealthy: true,
	events.StatusHealed:              true,
	events.StatusHealExhausted:       true,
	// Not a deploy, but the durable answer to when a stack stopped being managed.
	events.StatusRemoved: true,
}

// Record is one terminal deploy outcome for one stack: metadata only, no diffs.
type Record struct {
	Stack     string        `json:"stack"`
	Timestamp time.Time     `json:"timestamp"`
	Status    events.Status `json:"status"`
	// ID is the deploy event's id, so a consumer (the peer fan-in) can fetch its diff.
	ID           int64  `json:"id,omitempty"`
	DurationMs   int64  `json:"duration_ms,omitempty"`
	CommitSHA    string `json:"commit_sha,omitempty"`
	ChangedFiles int    `json:"changed_files,omitempty"`
	Error        string `json:"error,omitempty"`
	// RepeatCount is >= 2 for a collapsed standing failure (ADR-0056); FirstSeen is then the oldest occurrence.
	RepeatCount int `json:"repeat_count,omitempty"`
	// FirstSeen is when the collapsed run started; zero unless RepeatCount is set.
	FirstSeen time.Time `json:"first_seen,omitzero"`
	// Run and Head are the deploy event's run and the commit it worked on; unset outside a run.
	Run  int64  `json:"run,omitempty"`
	Head string `json:"head,omitempty"`
}

// repeatsOf reports whether r merely repeats prev and so collapses into it (ADR-0056).
func (r Record) repeatsOf(prev Record) bool {
	return events.Repeatable(r.Status) && r.Status == prev.Status && r.Error == prev.Error
}

// absorb returns r carrying prev's run (ADR-0056).
func (r Record) absorb(prev Record) Record {
	s := r.span().AbsorbInto(prev.span())
	r.RepeatCount, r.FirstSeen, r.Timestamp = s.Count, s.FirstSeen, s.Latest
	if r.CommitSHA == prev.CommitSHA && r.ChangedFiles == prev.ChangedFiles {
		r.Run, r.Head = prev.Run, prev.Head
	}
	return r
}

// span reads the record's collapsed-run bookkeeping.
func (r Record) span() events.Span {
	return events.Span{Count: r.RepeatCount, FirstSeen: r.FirstSeen, Latest: r.Timestamp}
}

// collapseRuns folds each run of repeats into its newest record; idempotent.
func collapseRuns(recs []Record) []Record {
	out := make([]Record, 0, len(recs))
	for _, r := range recs {
		if n := len(out); n > 0 && r.repeatsOf(out[n-1]) {
			out[n-1] = r.absorb(out[n-1])
			continue
		}
		out = append(out, r)
	}
	return out
}

// Log is a thread-safe, per-stack bounded audit trail persisted as NDJSON.
type Log struct {
	mu          sync.RWMutex
	byStack     map[string][]Record // per stack, chronological (oldest first)
	filePath    string
	perStackCap int
	diskLines   int // approximate line count of the backing file
}

// NewLog loads the audit log from stateDir; an empty stateDir keeps it in memory only.
func NewLog(stateDir string) *Log { return newLog(stateDir, DefaultPerStackCap) }

func newLog(stateDir string, perStackCap int) *Log {
	l := &Log{byStack: map[string][]Record{}, perStackCap: perStackCap}
	if stateDir != "" {
		l.filePath = filepath.Join(stateDir, auditFileName)
		l.load()
	}
	return l
}

// Record stores a terminal outcome; persistence is best-effort and never fails a deploy.
func (l *Log) Record(e events.DeployEvent) {
	if !auditableStatuses[e.Status] {
		return
	}
	rec := recordFromEvent(e)

	l.mu.Lock()
	defer l.mu.Unlock()

	// A repeat replaces the last record so a standing failure cannot evict real history (ADR-0056).
	recs := l.byStack[rec.Stack]
	collapsed := false
	if n := len(recs); n > 0 && rec.repeatsOf(recs[n-1]) {
		rec = rec.absorb(recs[n-1])
		recs = recs[:n-1]
		collapsed = true
	}
	recs = append(recs, rec)
	if over := len(recs) - l.perStackCap; over > 0 {
		recs = recs[over:] // drop this stack's oldest, not another stack's
	}
	l.byStack[rec.Stack] = recs

	if collapsed {
		// Only a rewrite drops the superseded line from disk.
		l.compact()
		return
	}
	l.appendLine(rec)
}

// recordFromEvent projects a DeployEvent onto a compact audit record.
func recordFromEvent(e events.DeployEvent) Record {
	r := Record{
		Stack:        e.Stack,
		Timestamp:    e.Timestamp,
		Status:       e.Status,
		ID:           e.ID,
		DurationMs:   e.DurationMs,
		ChangedFiles: len(e.ChangedFiles),
		Error:        e.Error,
		Run:          e.Run,
		Head:         e.Head,
	}
	if len(e.Commits) > 0 {
		r.CommitSHA = e.Commits[0].SHA // newest (HEAD) — git log is newest-first
	}
	return r
}

// Stack returns one stack's records, newest first. limit <= 0 returns all.
func (l *Log) Stack(name string, limit int) []Record {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return newestFirst(l.byStack[name], limit)
}

// Recent returns records across all stacks, newest first. limit <= 0 returns all.
func (l *Log) Recent(limit int) []Record {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var all []Record
	for _, recs := range l.byStack {
		all = append(all, recs...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Timestamp.After(all[j].Timestamp) })
	if limit > 0 && limit < len(all) {
		all = all[:limit]
	}
	return all
}

// newestFirst reverses a chronological slice and applies an optional limit.
func newestFirst(recs []Record, limit int) []Record {
	count := len(recs)
	if limit > 0 && limit < count {
		count = limit
	}
	out := make([]Record, 0, count)
	for i := len(recs) - 1; i >= 0 && len(out) < count; i-- {
		out = append(out, recs[i])
	}
	return out
}

// --- persistence (caller holds l.mu) ---

// appendLine writes one record and compacts once the file outgrows the live records.
func (l *Log) appendLine(rec Record) {
	if l.filePath == "" {
		return
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	f, err := os.OpenFile(l.filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fsatomic.PrivateFileMode)
	if err != nil {
		return
	}
	if _, err := f.Write(append(line, '\n')); err == nil {
		l.diskLines++
	}
	f.Close()

	if l.diskLines > 2*l.totalLocked()+compactionSlack {
		l.compact()
	}
}

// compact atomically rewrites the file from the capped in-memory state, time-sorted.
func (l *Log) compact() {
	if l.filePath == "" {
		return
	}
	all := make([]Record, 0, l.totalLocked())
	for _, recs := range l.byStack {
		all = append(all, recs...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Timestamp.Before(all[j].Timestamp) })

	var buf bytes.Buffer
	for _, r := range all {
		line, err := json.Marshal(r)
		if err != nil {
			continue
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := fsatomic.WriteFile(l.filePath, buf.Bytes(), fsatomic.PrivateFileMode); err != nil {
		return
	}
	l.diskLines = len(all)
}

// load skips torn lines from a crash mid-append, trims each stack to cap and compacts.
func (l *Log) load() {
	data, err := os.ReadFile(l.filePath)
	if err != nil {
		return // no file yet, or unreadable — start empty
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var r Record
		if err := json.Unmarshal(line, &r); err != nil {
			continue // skip malformed / torn line
		}
		l.byStack[r.Stack] = append(l.byStack[r.Stack], r)
	}
	for s, recs := range l.byStack {
		// Fold first: an older log holds a past flood as separate lines.
		recs = collapseRuns(recs)
		if over := len(recs) - l.perStackCap; over > 0 {
			recs = recs[over:]
		}
		l.byStack[s] = recs
	}
	l.compact()
}

func (l *Log) totalLocked() int {
	n := 0
	for _, recs := range l.byStack {
		n += len(recs)
	}
	return n
}

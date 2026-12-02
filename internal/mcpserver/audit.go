package mcpserver

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/polandy/skipper-cd/internal/regularfile"
)

const (
	// maxAuthInfoBytes caps the read of the SSH_USER_AUTH file.
	maxAuthInfoBytes = 16 << 10
	// maxAuditErrorRunes caps the error text of one audit line.
	maxAuditErrorRunes = 300
)

// AuditLog writes one JSON line per tool call, never the answer itself.
type AuditLog struct {
	mu     sync.Mutex
	w      io.Writer
	client string
	now    func() time.Time
}

// NewAuditLog returns an audit log writing to w that names the caller client.
func NewAuditLog(w io.Writer, client string) *AuditLog {
	return &AuditLog{w: w, client: client, now: time.Now}
}

// auditLine is one audit record.
type auditLine struct {
	Time       time.Time `json:"time"`
	Client     string    `json:"client,omitempty"`
	Tool       string    `json:"tool"`
	Args       any       `json:"args"`
	Status     string    `json:"status"`
	Outcome    string    `json:"outcome,omitempty"`
	Error      string    `json:"error,omitempty"`
	Bytes      int       `json:"bytes"`
	DurationMs int64     `json:"duration_ms"`
}

// log records one call and a mutation's outcome; a nil log records nothing.
func (a *AuditLog) log(tool string, args any, outcome string, err error, bytes int, took time.Duration) {
	if a == nil {
		return
	}
	line := auditLine{Time: a.now().UTC(), Client: a.client, Tool: tool, Args: auditArgs(args), Status: "ok", Outcome: outcome, Bytes: bytes, DurationMs: took.Milliseconds()}
	if err != nil {
		line.Status, line.Error = "error", capRunes(clean(err.Error()), maxAuditErrorRunes, "…")
	}
	b, mErr := json.Marshal(line)
	if mErr != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_, _ = a.w.Write(append(b, '\n')) // stderr is the only sink; nowhere left to report a failed write
}

// SSHKeyFingerprint returns the SHA256 fingerprint of the first key in an SSH_USER_AUTH file, or empty.
func SSHKeyFingerprint(path string) string {
	if path == "" {
		return ""
	}
	data, err := regularfile.ReadFile(path, maxAuthInfoBytes, regularfile.FollowLinks)
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "publickey" {
			continue
		}
		key, err := base64.StdEncoding.DecodeString(f[2])
		if err != nil {
			continue
		}
		sum := sha256.Sum256(key)
		return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
	}
	return ""
}

// auditArgs is args with every string cleaned like an identifier, so a pasted secret or a huge value stays out of the log.
func auditArgs(args any) any {
	b, err := json.Marshal(args)
	if err != nil {
		return nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil
	}
	return identStrings(v)
}

func identStrings(v any) any {
	switch x := v.(type) {
	case string:
		return ident(x)
	case map[string]any:
		for k, e := range x {
			x[k] = identStrings(e)
		}
	case []any:
		for i, e := range x {
			x[i] = identStrings(e)
		}
	}
	return v
}

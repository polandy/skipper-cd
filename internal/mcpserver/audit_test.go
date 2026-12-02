package mcpserver

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditLog_OneLinePerCallWithoutTheAnswer(t *testing.T) {
	h := connect(t, scenario(), nil)
	h.ok(t, "skipper_deploy", map[string]any{"id": 3}, &deployOut{})
	h.call(t, "skipper_stack", map[string]any{"stack": "nope"})

	var lines []auditLine
	sc := bufio.NewScanner(strings.NewReader(h.audit.String()))
	for sc.Scan() {
		var l auditLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("not a JSON line: %s", sc.Text())
		}
		lines = append(lines, l)
	}
	if len(lines) != 2 {
		t.Fatalf("got %d audit lines, want 2:\n%s", len(lines), h.audit)
	}
	ok, failed := lines[0], lines[1]
	if ok.Tool != "skipper_deploy" || ok.Status != "ok" || ok.Client != "test-client" || ok.Bytes == 0 {
		t.Errorf("ok line = %+v", ok)
	}
	if failed.Tool != "skipper_stack" || failed.Status != "error" || !strings.Contains(failed.Error, "unknown stack") {
		t.Errorf("error line = %+v", failed)
	}
	for _, leak := range []string{"traefik:3", "Mallory", "rolled back"} {
		if strings.Contains(h.audit.String(), leak) {
			t.Errorf("audit log carries answer content %q", leak)
		}
	}
}

func TestAuditLog_NilRecordsNothing(t *testing.T) {
	var a *AuditLog
	a.log("skipper_overview", nil, "", nil, 1, time.Second)
}

func TestSSHKeyFingerprint(t *testing.T) {
	dir := t.TempDir()
	auth := filepath.Join(dir, "auth")
	// "AAAA" decodes to three zero bytes; the want is sha256sum of those, base64 unpadded.
	if err := os.WriteFile(auth, []byte("password\npublickey ssh-ed25519 AAAA\npublickey ssh-rsa AAAB\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := SSHKeyFingerprint(auth), "SHA256:cJ6AyISHokEeHuTfufIqhhSS0gxHZRUMDHlKvXD4FHw"; got != want {
		t.Errorf("fingerprint = %q, want %q", got, want)
	}
	for _, path := range []string{"", filepath.Join(dir, "missing")} {
		if got := SSHKeyFingerprint(path); got != "" {
			t.Errorf("SSHKeyFingerprint(%q) = %q, want empty", path, got)
		}
	}
}

func TestAuditLog_ArgsAreRedactedAndCut(t *testing.T) {
	h := connect(t, scenario(), nil)
	h.call(t, "skipper_stack", map[string]any{"stack": "x TOKEN=" + plantedSecret + strings.Repeat("z", 5000)})
	got := h.audit.String()
	if strings.Contains(got, plantedSecret) || strings.Contains(got, strings.Repeat("z", maxIdentRunes+1)) {
		t.Errorf("audit args not redacted or cut: %d bytes", len(got))
	}
	if !strings.Contains(got, `"stack":"x TOKEN=***`) {
		t.Errorf("audit line lost the argument: %s", got)
	}
}

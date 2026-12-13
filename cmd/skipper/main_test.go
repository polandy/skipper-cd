package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/health"
)

func TestResolveCommit(t *testing.T) {
	buildInfo := func(rev string, modified bool) (*debug.BuildInfo, bool) {
		info := &debug.BuildInfo{}
		if rev != "" {
			info.Settings = append(info.Settings, debug.BuildSetting{Key: "vcs.revision", Value: rev})
		}
		info.Settings = append(info.Settings, debug.BuildSetting{
			Key:   "vcs.modified",
			Value: map[bool]string{true: "true", false: "false"}[modified],
		})
		return info, true
	}

	tests := []struct {
		name     string
		injected string
		info     *debug.BuildInfo
		ok       bool
		want     string
	}{
		{name: "injected wins", injected: "abcdef1", want: "abcdef1"},
		{name: "injected is truncated", injected: "0123456789abcdef0123", want: "0123456789ab"},
		{name: "nix dirtyShortRev keeps suffix", injected: "338c45c-dirty", want: "338c45c-dirty"},
		{name: "falls back to build info", info: mustInfo(buildInfo("fedcba9876543210", false)), ok: true, want: "fedcba987654"},
		{name: "dirty tree suffixed", info: mustInfo(buildInfo("fedcba9876543210", true)), ok: true, want: "fedcba987654-dirty"},
		{name: "no build info", info: nil, ok: false, want: ""},
		{name: "build info without revision", info: mustInfo(buildInfo("", false)), ok: true, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveCommit(tt.injected, tt.info, tt.ok); got != tt.want {
				t.Errorf("resolveCommit(%q, …) = %q, want %q", tt.injected, got, tt.want)
			}
		})
	}
}

func mustInfo(info *debug.BuildInfo, _ bool) *debug.BuildInfo { return info }

func TestNewLogHandler_JSONFormatEmitsJSON(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(newLogHandler(config.LogFormatJSON, &buf))

	logger.Info("hello", "stack", "gitea")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("expected JSON log output, got %q: %v", buf.String(), err)
	}
	if entry["msg"] != "hello" {
		t.Errorf("expected msg 'hello', got %v", entry["msg"])
	}
	if entry["stack"] != "gitea" {
		t.Errorf("expected stack 'gitea', got %v", entry["stack"])
	}
}

func TestNewLogHandler_TextFormatEmitsLogfmt(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(newLogHandler(config.LogFormatText, &buf))

	logger.Info("hello", "stack", "gitea")

	out := buf.String()
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("expected text output, got JSON: %q", out)
	}
	if !strings.Contains(out, "msg=hello") || !strings.Contains(out, "stack=gitea") {
		t.Errorf("expected logfmt keys in output, got %q", out)
	}
}

func TestNewLogHandler_PrettyIsTheDefault(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(newLogHandler(config.LogFormatPretty, &buf))

	logger.Info("hello", "stack", "gitea")

	out := buf.String()
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("expected pretty output, got JSON: %q", out)
	}
	if !strings.Contains(out, "hello") || !strings.Contains(out, "stack=gitea") {
		t.Errorf("expected the message and its attrs rendered, got %q", out)
	}

	var fallback bytes.Buffer
	slog.New(newLogHandler("", &fallback)).Info("hello")
	if strings.HasPrefix(strings.TrimSpace(fallback.String()), "{") {
		t.Errorf("expected an empty format to fall back to pretty, got JSON: %q", fallback.String())
	}
}

func TestNewLogHandler_EveryFormatLogsAtTheFixedInfoThreshold(t *testing.T) {
	// No prettylog anchor, so every format renders these verbatim.
	const debugMsg = "reconcile tick skipped: deploy already in progress"
	const infoMsg = "web UI enabled"

	for _, format := range []string{config.LogFormatPretty, config.LogFormatText, config.LogFormatJSON} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(newLogHandler(format, &buf))

			logger.Debug(debugMsg)
			if buf.Len() != 0 {
				t.Errorf("expected debug below the threshold, got %q", buf.String())
			}
			// Positive control: the empty buffer above means the threshold gated the record.
			logger.Info(infoMsg)
			if !strings.Contains(buf.String(), infoMsg) {
				t.Errorf("expected info to pass the threshold, got %q", buf.String())
			}
		})
	}
}

func TestHealthzHandler_OKWhileNoSyncRan(t *testing.T) {
	deployer := deploy.New(deploy.Config{})

	rec := httptest.NewRecorder()
	healthzHandler(deployer, deployHangBase)(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

// failingSyncer always fails, simulating an unreachable git remote.
type failingSyncer struct{}

func (failingSyncer) Sync(context.Context) error { return errors.New("remote unreachable") }

func TestHealthzHandler_ServiceUnavailableAfterFailedSync(t *testing.T) {
	deployer := deploy.New(deploy.Config{Syncer: failingSyncer{}, StateDir: t.TempDir()})
	deployer.SyncAndDeployAll(context.Background(), &config.Config{})

	rec := httptest.NewRecorder()
	healthzHandler(deployer, deployHangBase)(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "remote unreachable") {
		t.Errorf("body must not leak the sync error, got %q", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "last repository sync failed") {
		t.Errorf("expected generic failure text, got %q", rec.Body.String())
	}
}

// An os.Exit in the server goroutine would skip the graceful path mid-deploy.
func TestStartServer_ListenFailureIsReportedNotFatal(t *testing.T) {
	// Hold the wildcard address: macOS permits a wildcard bind beside a held 127.0.0.1 listener.
	held, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	port := held.Addr().(*net.TCPAddr).Port

	fail := make(chan error, 2)
	srv := startServer("test", net.JoinHostPort("", strconv.Itoa(port)), http.NewServeMux(), fail)
	defer func() { _ = srv.Close() }()

	var got error
	select {
	case got = <-fail:
	default:
		t.Fatal("listen failure not reported by the time startServer returned")
	}
	if got == nil {
		t.Fatal("expected a listen error")
	}
	if !strings.Contains(got.Error(), "test server") {
		t.Errorf("error should name the server it came from; got %v", got)
	}
}

// No clean-Shutdown-stays-silent test: it would be an absence assertion with no positive signal.

func TestServicesOf(t *testing.T) {
	snap := health.Snapshot{Stacks: map[string]health.StackHealth{
		"web":  {Services: []health.ServiceHealth{{Name: "app"}, {Name: "db"}}},
		"bare": {},
	}}

	cases := []struct {
		name  string
		stack string
		want  []string
	}{
		{"names in reported order", "web", []string{"app", "db"}},
		{"stack without service detail", "bare", []string{}},
		{"stack not in snapshot", "ghost", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := servicesOf(snap, tc.stack)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("servicesOf(%q) = %v, want nil", tc.stack, got)
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("servicesOf(%q) = %v, want %v", tc.stack, got, tc.want)
			}
		})
	}
}

func TestStackAutosyncConfig(t *testing.T) {
	cfg := &config.Config{Stacks: []config.Stack{
		{Name: "inherit"},
		{Name: "on", Autosync: ptr(true)},
		{Name: "off", Autosync: ptr(false)},
	}}

	m := stackAutosyncConfig(cfg)

	if len(m) != 3 {
		t.Fatalf("map has %d entries, want 3: %v", len(m), m)
	}
	if m["inherit"] != nil {
		t.Errorf("inherit = %v, want nil (inherit global)", *m["inherit"])
	}
	if m["on"] == nil || !*m["on"] {
		t.Errorf("on = %v, want true", m["on"])
	}
	if m["off"] == nil || *m["off"] {
		t.Errorf("off = %v, want false", m["off"])
	}
}

func TestStartServer_BoundsRequestReadAndIdleTimeButNotWrites(t *testing.T) {
	srv := startServer("test", "127.0.0.1:0", http.NewServeMux(), make(chan error, 1))
	defer func() { _ = srv.Close() }()

	if srv.ReadTimeout != readTimeout || srv.IdleTimeout != idleTimeout {
		t.Errorf("ReadTimeout = %v, IdleTimeout = %v; want %v, %v", srv.ReadTimeout, srv.IdleTimeout, readTimeout, idleTimeout)
	}
	if srv.WriteTimeout != 0 {
		t.Errorf("WriteTimeout = %v, want none: it would cut the SSE streams", srv.WriteTimeout)
	}
}

type fakeHealth struct {
	err     error
	running time.Duration
	active  bool
}

func (f fakeHealth) Health() error                     { return f.err }
func (f fakeHealth) RunningFor() (time.Duration, bool) { return f.running, f.active }

func TestHealthzHandler_ReportsADeployThatHangsPastTheLimit(t *testing.T) {
	const limit = time.Hour
	tests := []struct {
		name     string
		src      fakeHealth
		wantCode int
		wantBody string
	}{
		{"idle", fakeHealth{}, http.StatusOK, "ok"},
		{"within the limit", fakeHealth{running: limit, active: true}, http.StatusOK, "ok"},
		{"past the limit", fakeHealth{running: limit + time.Minute, active: true}, http.StatusServiceUnavailable, "deploy running for 1h1m0s, past the 1h0m0s limit"},
		{"a long idle value is ignored", fakeHealth{running: 5 * limit}, http.StatusOK, "ok"},
		{"sync error wins", fakeHealth{err: errors.New("remote unreachable"), running: 5 * limit, active: true}, http.StatusServiceUnavailable, "last repository sync failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			healthzHandler(tt.src, limit)(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if rec.Code != tt.wantCode || !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("got %d %q, want %d containing %q", rec.Code, rec.Body.String(), tt.wantCode, tt.wantBody)
			}
		})
	}
}

func TestDeployHangLimit_AddsTheNixOSRebuildTimeout(t *testing.T) {
	plain := &config.Config{}
	if got := deployHangLimit(plain); got != deployHangBase {
		t.Errorf("without nixos_rebuild: %v, want %v", got, deployHangBase)
	}
	nixos := &config.Config{NixOSRebuild: &config.NixOSRebuild{TimeoutSeconds: 7200}}
	if got, want := deployHangLimit(nixos), deployHangBase+2*time.Hour; got != want {
		t.Errorf("with a 2h rebuild: %v, want %v", got, want)
	}
}

package webhook_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/webhook"
)

func newTestConfig(t *testing.T, secret string) *config.Config {
	t.Helper()
	return &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		WebhookSecret: secret,
		Stacks:        []config.Stack{},
	}
}

func TestHandler_RejectsNonPostRequests(t *testing.T) {
	mux := http.NewServeMux()
	trigger := &fakeTrigger{}
	mux.HandleFunc("POST /webhook", trigger.handler(context.Background(), newTestConfig(t, testSecret)))

	req := httptest.NewRequest(http.MethodGet, "/webhook", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rec.Code)
	}
	trigger.assertNotTriggered(t, rec)
}

func TestHandler_RejectsOversizedBody(t *testing.T) {
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, testSecret))

	body := bytes.NewReader(make([]byte, webhook.MaxBodyBytes+1))
	req := httptest.NewRequest(http.MethodPost, "/webhook", body)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected 413, got %d", rec.Code)
	}
	trigger.assertNotTriggered(t, rec)
}

func TestHandler_RejectsBodyReadFailure(t *testing.T) {
	// A body read failure that is not a size limit is a bad request, not a deploy.
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, testSecret))

	req := httptest.NewRequest(http.MethodPost, "/webhook", iotest.ErrReader(errors.New("read error")))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "failed to read request body") {
		t.Errorf("expected 'failed to read request body' in response, got %q", body)
	}
	trigger.assertNotTriggered(t, rec)
}

func TestHandler_RejectsRequestWithoutSecret(t *testing.T) {
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, ""))

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rec.Code)
	}
	trigger.assertNotTriggered(t, rec)
}

func TestHandler_AcceptsRequestWithValidSignature(t *testing.T) {
	secret := "supersecret"
	body := []byte(`{"ref":"refs/heads/master"}`)

	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, secret))

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBuffer(body))
	req.Header.Set("X-Gitea-Signature", computeSignature(body, secret))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
	trigger.assertTriggered(t)
}

func TestHandler_AcceptsRequestWithHubSignature256(t *testing.T) {
	secret := "supersecret"
	body := []byte(`{"ref":"refs/heads/master"}`)

	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, secret))

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBuffer(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+computeSignature(body, secret))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
	trigger.assertTriggered(t)
}

func TestHandler_RejectsRequestWithInvalidSignature(t *testing.T) {
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, "supersecret"))

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	req.Header.Set("X-Gitea-Signature", "invalidsignature")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
	trigger.assertNotTriggered(t, rec)
}

func TestHandler_RejectsMissingSignatureWhenSecretIsConfigured(t *testing.T) {
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), newTestConfig(t, "supersecret"))

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
	trigger.assertNotTriggered(t, rec)
}

// fakeTrigger is the deployer and the launcher: launch runs the deploy before the handler returns, so both records are settled when a test reads them.
type fakeTrigger struct {
	launched []string          // names passed to launch
	runs     []context.Context // contexts of the SyncAndDeployAll calls
}

func (f *fakeTrigger) SyncAndDeployAll(ctx context.Context, _ *config.Config) {
	f.runs = append(f.runs, ctx)
}

func (f *fakeTrigger) launch(name string, fn func()) {
	f.launched = append(f.launched, name)
	fn()
}

// handler returns the webhook handler wired to f.
func (f *fakeTrigger) handler(runCtx context.Context, cfg *config.Config) http.HandlerFunc {
	return webhook.HandlerWithLauncher(runCtx, cfg, f, f.launch)
}

// assertTriggered returns the context of the one deploy run.
func (f *fakeTrigger) assertTriggered(t *testing.T) context.Context {
	t.Helper()
	if len(f.launched) != 1 || f.launched[0] != "webhook-deploy" || len(f.runs) != 1 {
		t.Fatalf("launched %v with %d deploy runs, want one webhook-deploy", f.launched, len(f.runs))
	}
	return f.runs[0]
}

func (f *fakeTrigger) assertNotTriggered(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if len(f.launched) != 0 {
		t.Errorf("launched %v, want nothing", f.launched)
	}
	if body := rec.Body.String(); strings.Contains(body, "deploy triggered") {
		t.Errorf("response claims a deploy: %q", body)
	}
}

func TestHandler_TriggersDeployForConfiguredBranch(t *testing.T) {
	cfg := newTestConfig(t, testSecret)
	cfg.Branch = "main"
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), cfg)

	rec := httptest.NewRecorder()
	handler(rec, signedPost(`{"ref":"refs/heads/main"}`))

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
	trigger.assertTriggered(t)
}

func TestHandler_IgnoresPushToOtherBranch(t *testing.T) {
	cfg := newTestConfig(t, testSecret)
	cfg.Branch = "main"
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), cfg)

	rec := httptest.NewRecorder()
	handler(rec, signedPost(`{"ref":"refs/heads/feature/foo"}`))

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for ignored branch, got %d", rec.Code)
	}
	trigger.assertNotTriggered(t, rec)
}

func TestHandler_TriggersDeployWhenPayloadHasNoRef(t *testing.T) {
	// Manual curl or non-push payloads carry no ref — deploy to be safe.
	cfg := newTestConfig(t, testSecret)
	cfg.Branch = "main"
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), cfg)

	rec := httptest.NewRecorder()
	handler(rec, signedPost(`{}`))

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
	trigger.assertTriggered(t)
}

func TestHandler_TriggersDeployWhenBodyIsNotJSON(t *testing.T) {
	cfg := newTestConfig(t, testSecret)
	cfg.Branch = "main"
	trigger := &fakeTrigger{}
	handler := trigger.handler(context.Background(), cfg)

	rec := httptest.NewRecorder()
	handler(rec, signedPost("not json"))

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
	trigger.assertTriggered(t)
}

func computeSignature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

const testSecret = "supersecret"

// signedPost builds a POST /webhook request validly signed with testSecret.
func signedPost(body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString(body))
	req.Header.Set("X-Gitea-Signature", computeSignature([]byte(body), testSecret))
	return req
}

func TestHandler_RunsTheDeployUnderTheGivenContext(t *testing.T) {
	cfg := newTestConfig(t, testSecret)
	runCtx, cancel := context.WithCancel(context.Background())
	trigger := &fakeTrigger{}
	handler := trigger.handler(runCtx, cfg)

	handler(httptest.NewRecorder(), signedPost(`{"ref":"refs/heads/main"}`))
	got := trigger.assertTriggered(t)

	if got.Err() != nil {
		t.Fatalf("context cancelled before the owner cancelled it: %v", got.Err())
	}
	cancel()
	if !errors.Is(got.Err(), context.Canceled) {
		t.Errorf("deploy context after cancel = %v, want context.Canceled", got.Err())
	}
}

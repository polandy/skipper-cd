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
	"time"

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
	mux.HandleFunc("POST /webhook", webhook.Handler(context.Background(), newTestConfig(t, ""), newFakeTrigger()))

	req := httptest.NewRequest(http.MethodGet, "/webhook", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rec.Code)
	}
}

func TestHandler_RejectsOversizedBody(t *testing.T) {
	handler := webhook.Handler(context.Background(), newTestConfig(t, testSecret), newFakeTrigger())

	body := bytes.NewReader(make([]byte, webhook.MaxBodyBytes+1))
	req := httptest.NewRequest(http.MethodPost, "/webhook", body)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected 413, got %d", rec.Code)
	}
}

func TestHandler_RejectsBodyReadFailure(t *testing.T) {
	// A body read failure that is not a size limit is a bad request, not a deploy.
	trigger := newFakeTrigger()
	handler := webhook.Handler(context.Background(), newTestConfig(t, testSecret), trigger)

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
	trigger := newFakeTrigger()
	handler := webhook.Handler(context.Background(), newTestConfig(t, ""), trigger)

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

	handler := webhook.Handler(context.Background(), newTestConfig(t, secret), newFakeTrigger())

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBuffer(body))
	req.Header.Set("X-Gitea-Signature", computeSignature(body, secret))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
}

func TestHandler_AcceptsRequestWithHubSignature256(t *testing.T) {
	secret := "supersecret"
	body := []byte(`{"ref":"refs/heads/master"}`)

	handler := webhook.Handler(context.Background(), newTestConfig(t, secret), newFakeTrigger())

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBuffer(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+computeSignature(body, secret))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d", rec.Code)
	}
}

func TestHandler_RejectsRequestWithInvalidSignature(t *testing.T) {
	handler := webhook.Handler(context.Background(), newTestConfig(t, "supersecret"), newFakeTrigger())

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	req.Header.Set("X-Gitea-Signature", "invalidsignature")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestHandler_RejectsMissingSignatureWhenSecretIsConfigured(t *testing.T) {
	handler := webhook.Handler(context.Background(), newTestConfig(t, "supersecret"), newFakeTrigger())

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

// fakeTrigger records SyncAndDeployAll calls; the channel lets tests wait for the deploy goroutine.
type fakeTrigger struct {
	called chan context.Context
}

func newFakeTrigger() *fakeTrigger {
	return &fakeTrigger{called: make(chan context.Context, 1)}
}

func (f *fakeTrigger) SyncAndDeployAll(ctx context.Context, _ *config.Config) {
	select {
	case f.called <- ctx:
	default:
	}
}

// assertTriggered returns the context the deploy run was started with.
func (f *fakeTrigger) assertTriggered(t *testing.T) context.Context {
	t.Helper()
	select {
	case ctx := <-f.called:
		return ctx
	case <-time.After(2 * time.Second):
		t.Fatal("expected deploy to be triggered")
		return nil
	}
}

// assertNotTriggered needs no timing window: anything but 202 returns before the goroutine starts.
func (f *fakeTrigger) assertNotTriggered(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code == http.StatusAccepted {
		t.Fatal("expected deploy NOT to be triggered, handler answered 202")
	}
	select {
	case <-f.called:
		t.Fatal("expected deploy NOT to be triggered")
	default:
	}
}

func TestHandler_TriggersDeployForConfiguredBranch(t *testing.T) {
	cfg := newTestConfig(t, testSecret)
	cfg.Branch = "main"
	trigger := newFakeTrigger()
	handler := webhook.Handler(context.Background(), cfg, trigger)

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
	trigger := newFakeTrigger()
	handler := webhook.Handler(context.Background(), cfg, trigger)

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
	trigger := newFakeTrigger()
	handler := webhook.Handler(context.Background(), cfg, trigger)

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
	trigger := newFakeTrigger()
	handler := webhook.Handler(context.Background(), cfg, trigger)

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
	trigger := newFakeTrigger()
	handler := webhook.Handler(runCtx, cfg, trigger)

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

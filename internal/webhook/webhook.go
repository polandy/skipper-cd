// Package webhook receives HMAC-signed push events and triggers a deployment.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/safego"
)

// MaxBodyBytes caps the webhook request body; larger ones get 413.
const MaxBodyBytes = 1 << 20 // 1 MiB

// Reasons a webhook is rejected, reported on metrics.WebhooksRejected.
const (
	rejectReasonTooLarge  = "too_large"
	rejectReasonSignature = "signature"
	rejectReasonDisabled  = "disabled"
)

// deployTrigger starts a full sync+deploy run.
type deployTrigger interface {
	SyncAndDeployAll(ctx context.Context, cfg *config.Config)
}

// Handler verifies Gitea/GitHub signatures, ignores other branches and answers 202 before the deploy runs; the mux route enforces POST.
// The deploy runs under runCtx, which the owner cancels to stop a run that outlives shutdown.
func Handler(runCtx context.Context, cfg *config.Config, deployer deployTrigger) http.HandlerFunc {
	return newHandler(runCtx, cfg, deployer, newLogThrottle(time.Now, rejectLogBurst, rejectLogWindow), safego.Go)
}

// newHandler is Handler with the bad-signature log throttle and the launcher of the background deploy injected; the metric still counts every rejection.
func newHandler(runCtx context.Context, cfg *config.Config, deployer deployTrigger, sigLog *logThrottle, launch func(name string, fn func())) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// An empty secret would accept a trivially forged signature, so the endpoint is disabled.
		if cfg.WebhookSecret == "" {
			metrics.WebhooksRejected.WithLabelValues(rejectReasonDisabled).Inc()
			http.Error(w, "webhook disabled: set webhook_secret to enable push-triggered deploys", http.StatusForbidden)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
		if err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				metrics.WebhooksRejected.WithLabelValues(rejectReasonTooLarge).Inc()
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "failed to read request body", http.StatusBadRequest)
			return
		}

		signature := extractSignature(r)
		if err := verifyHMACSignature(body, signature, cfg.WebhookSecret); err != nil {
			metrics.WebhooksRejected.WithLabelValues(rejectReasonSignature).Inc()
			if ok, suppressed := sigLog.allow(); ok {
				slog.Warn("webhook rejected: invalid signature", "err", err, "suppressed_previous_window", suppressed)
			}
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}

		metrics.WebhooksReceived.Inc()

		if ref, ok := pushRef(body); ok && !refMatchesBranch(ref, cfg.Branch) {
			slog.Info("webhook ignored, push is for a different branch", "ref", ref, "branch", cfg.Branch)
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "ignoring push to %s\n", ref)
			return
		}

		slog.Info("webhook accepted, starting deploy in background")

		// No run-wide deadline: each command has its own timeout.
		launch("webhook-deploy", func() { deployer.SyncAndDeployAll(runCtx, cfg) })

		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintln(w, "deploy triggered")
	}
}

// pushRef extracts the ref from a push payload; ok=false (no JSON or no ref) deploys to be safe.
func pushRef(body []byte) (string, bool) {
	var payload struct {
		Ref string `json:"ref"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Ref == "" {
		return "", false
	}
	return payload.Ref, true
}

// refMatchesBranch reports whether ref points at branch; an empty branch matches all.
func refMatchesBranch(ref, branch string) bool {
	return branch == "" || ref == "refs/heads/"+branch
}

// extractSignature returns the hex HMAC from X-Gitea-Signature or X-Hub-Signature-256.
func extractSignature(r *http.Request) string {
	if sig := r.Header.Get("X-Gitea-Signature"); sig != "" {
		return sig
	}
	if sig := r.Header.Get("X-Hub-Signature-256"); sig != "" {
		return strings.TrimPrefix(sig, "sha256=")
	}
	return ""
}

func verifyHMACSignature(body []byte, signature, secret string) error {
	signer := hmac.New(sha256.New, []byte(secret))
	signer.Write(body)
	expected := hex.EncodeToString(signer.Sum(nil))

	// hmac.Equal compares in constant time to prevent timing attacks.
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return fmt.Errorf("signature mismatch")
	}
	return nil
}

package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

type bodyDoer struct{ sent []string }

func (d *bodyDoer) Do(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	d.sent = append(d.sent, req.Header.Get("Actions")+"\n"+string(body))
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestUpdateAlerter_SaysWhatTheRulesSayAndNeverTheModelText(t *testing.T) {
	n := testUpdateNotes(t, nil)
	record := updatenotes.Record{
		Stack: "db", Service: "postgres", Running: "16", Target: "17", State: updatenotes.State("todo"),
		Steps: []updatenotes.Step{{ID: "n1", Text: "MODEL-TEXT-91", Quote: "QUOTE-91", Origin: updatenotes.Origin("notes")}},
	}
	if err := n.store.Put(record); err != nil {
		t.Fatal(err)
	}
	n.cfg.UIURL = "https://skipper.example.org"
	n.cfg.Notifications = []config.NotificationTarget{
		{Format: config.NotifyFormatSignal, URL: "http://signal.example", Number: "+49111", Recipients: []string{"+49222"}},
		{Format: config.NotifyFormatNtfy, URL: "https://ntfy.example/skipper"},
		{Format: config.NotifyFormatGeneric, URL: "https://target.example/u"},
	}
	doer := &bodyDoer{}
	alerter, err := buildUpdateAlerter(n.cfg, doer)
	if err != nil {
		t.Fatal(err)
	}

	alerter.Fire(updatecheck.Alert{Stack: "db", Service: "postgres", Image: "postgres:16@sha256:a", Running: "16", Latest: "17"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	alerter.Run(ctx) // drains

	if len(doer.sent) != 3 {
		t.Fatalf("sent = %d messages, want 3", len(doer.sent))
	}
	const line = "major. A database major: the data of 16 does not start under 17. It needs a dump and a restore."
	for _, message := range doer.sent {
		if !strings.Contains(message, "db/postgres") && !strings.Contains(message, "16 → 17") {
			t.Errorf("message was not rendered for the update: %q", message)
		}
		if !strings.Contains(message, line) {
			t.Errorf("message = %q, want it to say %q", message, line)
		}
		if !strings.Contains(message, "https://skipper.example.org/#updates/db/postgres/needs") {
			t.Errorf("message = %q, want the steps link", message)
		}
		for _, leak := range []string{"MODEL-TEXT-91", "QUOTE-91"} {
			if strings.Contains(message, leak) {
				t.Errorf("message carries %s: %q", leak, message)
			}
		}
	}
}

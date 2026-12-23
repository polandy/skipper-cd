package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// recordingDoer records every request and answers with the given function.
type recordingDoer struct {
	requests []*http.Request
	bodies   []string
	answer   func(*http.Request) (*http.Response, error)
}

func (d *recordingDoer) Do(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	d.requests = append(d.requests, req)
	d.bodies = append(d.bodies, string(body))
	return d.answer(req)
}

type reply struct {
	status int
	body   string
}

func (r reply) do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.body))}, nil
}

const okBody = `{"message":{"role":"assistant","content":"{\"steps\":[]}"},"prompt_eval_count":120,"eval_count":7,"done":true}`

// sentOnce fails unless exactly one request was sent: the client does not retry.
func sentOnce(t *testing.T, doer *recordingDoer) {
	t.Helper()
	if len(doer.requests) != 1 {
		t.Errorf("sent %d requests, want 1", len(doer.requests))
	}
}

func chatRequest() Request {
	return Request{
		Messages: []Message{{Role: "system", Content: "be brief"}, {Role: "user", Content: "hello"}},
		Schema:   json.RawMessage(`{"type":"object"}`),
	}
}

func chat(t *testing.T, doer Doer) (Answer, error) {
	t.Helper()
	return New("http://models:11434", "small:1b", doer).Chat(t.Context(), chatRequest())
}

func sentBody(t *testing.T, doer *recordingDoer) map[string]any {
	t.Helper()
	if len(doer.bodies) != 1 {
		t.Fatalf("sent %d requests, want 1", len(doer.bodies))
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(doer.bodies[0]), &body); err != nil {
		t.Fatalf("decode sent body: %v", err)
	}
	return body
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestChat_SendsExactlyTheAllowedFields(t *testing.T) {
	doer := &recordingDoer{answer: reply{http.StatusOK, okBody}.do}
	if _, err := chat(t, doer); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	body := sentBody(t, doer)

	want := []string{"format", "messages", "model", "options", "stream", "think"}
	if got := sortedKeys(body); !slices.Equal(got, want) {
		t.Fatalf("body keys = %v, want %v", got, want)
	}
	wantBody := map[string]any{
		"model": "small:1b",
		"messages": []any{
			map[string]any{"role": "system", "content": "be brief"},
			map[string]any{"role": "user", "content": "hello"},
		},
		"format":  map[string]any{"type": "object"},
		"stream":  false,
		"think":   false,
		"options": map[string]any{"temperature": float64(0)},
	}
	if !reflect.DeepEqual(body, wantBody) {
		t.Errorf("body = %v, want %v", body, wantBody)
	}
}

func TestChat_PostsJSONToTheChatAddress(t *testing.T) {
	for _, base := range []string{"http://models:11434/ollama", "http://models:11434/ollama/"} {
		doer := &recordingDoer{answer: reply{http.StatusOK, okBody}.do}
		client := New(base, "small:1b", doer)
		if _, err := client.Chat(t.Context(), chatRequest()); err != nil {
			t.Fatalf("Chat(%q): %v", base, err)
		}
		req := doer.requests[0]
		if req.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", req.Method)
		}
		if got, want := req.URL.String(), "http://models:11434/ollama/api/chat"; got != want {
			t.Errorf("base %q: URL = %s, want %s", base, got, want)
		}
		if got := req.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if got := client.Model(); got != "small:1b" {
			t.Errorf("Model() = %q, want small:1b", got)
		}
	}
}

func TestChat_ReturnsContentAndTokenCounts(t *testing.T) {
	doer := &recordingDoer{answer: reply{http.StatusOK, okBody}.do}
	answer, err := chat(t, doer)
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	sentOnce(t, doer)
	if deadline, ok := doer.requests[0].Context().Deadline(); ok {
		t.Errorf("request has the deadline %v, want only the caller's context", deadline)
	}
	want := Answer{Content: `{"steps":[]}`, PromptTokens: 120, OutputTokens: 7}
	if answer != want {
		t.Errorf("answer = %+v, want %+v", answer, want)
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestChat_TransportErrorIsOffline(t *testing.T) {
	cause := errors.New("connection refused")
	for name, answer := range map[string]func(*http.Request) (*http.Response, error){
		"while sending": func(*http.Request) (*http.Response, error) { return nil, cause },
		"while reading the answer": func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(failingReader{cause})}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			doer := &recordingDoer{answer: answer}
			_, err := chat(t, doer)
			sentOnce(t, doer)
			if !errors.Is(err, ErrOffline) || !errors.Is(err, cause) {
				t.Errorf("err = %v, want ErrOffline wrapping %v", err, cause)
			}
		})
	}
}

func TestChat_PassedDeadlineIsTimeout(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	doer := &recordingDoer{answer: func(req *http.Request) (*http.Response, error) {
		return nil, req.Context().Err()
	}}
	_, err := New("http://models:11434", "small:1b", doer).Chat(ctx, chatRequest())
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("err = %v, want ErrTimeout", err)
	}
}

func TestChat_CancelStopsTheRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	seen := make(chan error, 1)
	doer := &recordingDoer{answer: func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		seen <- req.Context().Err()
		return nil, req.Context().Err()
	}}
	result := make(chan error, 1)
	go func() {
		_, err := New("http://models:11434", "small:1b", doer).Chat(ctx, chatRequest())
		result <- err
	}()

	<-started
	cancel()

	if err := <-result; !errors.Is(err, context.Canceled) || errors.Is(err, ErrOffline) {
		t.Errorf("err = %v, want context.Canceled and not ErrOffline", err)
	}
	if err := <-seen; !errors.Is(err, context.Canceled) {
		t.Errorf("doer saw %v, want context.Canceled", err)
	}
}

func TestChat_NotFoundIsNoModel(t *testing.T) {
	doer := &recordingDoer{answer: reply{http.StatusNotFound, `{"error":"model not found"}`}.do}
	_, err := chat(t, doer)
	sentOnce(t, doer)
	if !errors.Is(err, ErrNoModel) {
		t.Errorf("err = %v, want ErrNoModel", err)
	}
}

func TestChat_OtherStatusNamesIt(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusCreated:             "llm: server answered 201",
		http.StatusInternalServerError: "llm: server answered 500",
	} {
		doer := &recordingDoer{answer: reply{status, okBody}.do}
		_, err := chat(t, doer)
		sentOnce(t, doer)
		if err == nil || err.Error() != want {
			t.Errorf("status %d: err = %v, want %q", status, err, want)
		}
	}
}

func TestChat_UnusableBodyIsBadAnswer(t *testing.T) {
	for name, body := range map[string]string{
		"empty":         "",
		"not JSON":      "<html>",
		"trailing data": okBody + "x",
		"no message":    `{"done":true}`,
		"empty content": `{"message":{"content":""}}`,
	} {
		t.Run(name, func(t *testing.T) {
			answer, err := chat(t, &recordingDoer{answer: reply{http.StatusOK, body}.do})
			if !errors.Is(err, ErrBadAnswer) {
				t.Errorf("err = %v, want ErrBadAnswer", err)
			}
			if answer != (Answer{}) {
				t.Errorf("answer = %+v, want the zero value", answer)
			}
		})
	}
}

func TestChat_AnswerOverTheLimitIsTooLarge(t *testing.T) {
	const limit = 64 * 1024
	padded := func(size int) string { return okBody + strings.Repeat(" ", size-len(okBody)) }

	if _, err := chat(t, &recordingDoer{answer: reply{http.StatusOK, padded(limit)}.do}); err != nil {
		t.Errorf("answer of exactly %d bytes: %v", limit, err)
	}
	_, err := chat(t, &recordingDoer{answer: reply{http.StatusOK, padded(limit + 1)}.do})
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

func TestChat_RequestThatCannotBeBuiltSendsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		base, schema, want string
	}{
		"schema is not JSON": {"http://models:11434", "{", "llm: encode request: "},
		"base is not an URL": {"://models", "{}", "llm: build request: "},
	} {
		t.Run(name, func(t *testing.T) {
			doer := &recordingDoer{answer: reply{http.StatusOK, okBody}.do}
			_, err := New(tc.base, "small:1b", doer).Chat(t.Context(), Request{Schema: json.RawMessage(tc.schema)})
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("err = %v, want prefix %q", err, tc.want)
			}
			if len(doer.requests) != 0 {
				t.Errorf("sent %d requests, want none", len(doer.requests))
			}
		})
	}
}

func TestChat_EmptySchemaSendsNoFormat(t *testing.T) {
	doer := &recordingDoer{answer: reply{http.StatusOK, okBody}.do}
	if _, err := New("http://models:11434", "small:1b", doer).Chat(t.Context(), Request{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	want := []string{"messages", "model", "options", "stream", "think"}
	if got := sortedKeys(sentBody(t, doer)); !slices.Equal(got, want) {
		t.Errorf("body keys = %v, want %v", got, want)
	}
}

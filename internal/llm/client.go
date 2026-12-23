// Package llm sends one chat request to an Ollama-compatible server (docs/dev/update-notes-spec.md).
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	chatPath       = "/api/chat"
	maxAnswerBytes = 64 * 1024
)

// The ways Chat fails that a caller can tell apart.
var (
	ErrOffline   = errors.New("llm: the model server did not answer")
	ErrNoModel   = errors.New("llm: the server does not know the model")
	ErrTimeout   = errors.New("llm: no answer within the time limit")
	ErrTooLarge  = errors.New("llm: answer larger than the limit")
	ErrBadAnswer = errors.New("llm: the server's answer is not the expected JSON")
)

// Message is one turn of the chat.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request is what the caller asks the model.
type Request struct {
	Messages []Message
	Schema   json.RawMessage // sent as "format"
}

// Answer is the model's reply with its token counts.
type Answer struct {
	Content      string
	PromptTokens int
	OutputTokens int
}

// Doer sends an HTTP request; *http.Client is one.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Client talks to one model on one server.
type Client struct {
	url   string
	model string
	doer  Doer
}

// New returns a client for model on the server at baseURL.
func New(baseURL, model string, doer Doer) *Client {
	return &Client{url: strings.TrimRight(baseURL, "/") + chatPath, model: model, doer: doer}
}

// Model returns the name of the model the client asks.
func (c *Client) Model() string { return c.model }

// The server is shared: a further field (keep_alive, num_ctx, tools) could reload its model for everyone.
type chatBody struct {
	Model    string          `json:"model"`
	Messages []Message       `json:"messages"`
	Format   json.RawMessage `json:"format,omitempty"`
	Stream   bool            `json:"stream"`
	Think    bool            `json:"think"`
	Options  chatOptions     `json:"options"`
}

type chatOptions struct {
	Temperature float64 `json:"temperature"`
}

type chatReply struct {
	Message         Message `json:"message"`
	PromptEvalCount int     `json:"prompt_eval_count"`
	EvalCount       int     `json:"eval_count"`
}

// Chat sends one request and returns the answer. The context sets the time limit.
func (c *Client) Chat(ctx context.Context, r Request) (Answer, error) {
	body, err := json.Marshal(chatBody{Model: c.model, Messages: r.Messages, Format: r.Schema})
	if err != nil {
		return Answer{}, fmt.Errorf("llm: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return Answer{}, fmt.Errorf("llm: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.doer.Do(req)
	if err != nil {
		return Answer{}, transportError(ctx, err)
	}
	// The body is only read, so a failed close loses nothing.
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		return readAnswer(ctx, resp.Body)
	case http.StatusNotFound:
		return Answer{}, ErrNoModel
	default:
		return Answer{}, fmt.Errorf("llm: server answered %d", resp.StatusCode)
	}
}

func readAnswer(ctx context.Context, body io.Reader) (Answer, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxAnswerBytes+1))
	if err != nil {
		return Answer{}, transportError(ctx, err)
	}
	if len(data) > maxAnswerBytes {
		return Answer{}, ErrTooLarge
	}
	var resp chatReply
	if err := json.Unmarshal(data, &resp); err != nil {
		return Answer{}, fmt.Errorf("%w: %w", ErrBadAnswer, err)
	}
	if resp.Message.Content == "" {
		return Answer{}, ErrBadAnswer
	}
	return Answer{Content: resp.Message.Content, PromptTokens: resp.PromptEvalCount, OutputTokens: resp.EvalCount}, nil
}

// transportError lets an ended context take precedence over the failure it caused.
func transportError(ctx context.Context, cause error) error {
	switch ctxErr := ctx.Err(); {
	case errors.Is(ctxErr, context.DeadlineExceeded):
		return ErrTimeout
	case ctxErr != nil:
		return ctxErr
	default:
		return fmt.Errorf("%w: %w", ErrOffline, cause)
	}
}

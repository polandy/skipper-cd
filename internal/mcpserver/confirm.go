package mcpserver

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Elicitation actions of the MCP spec.
const (
	elicitAccept  = "accept"
	elicitDecline = "decline"
	elicitCancel  = "cancel"
)

// multiRoundTripVersion is the first protocol version that asks the user through the call's result (SEP-2322), not a server request.
const multiRoundTripVersion = "2026-07-28"

// confirmInput is the input request ID of the one confirmation a mutation asks for.
const confirmInput = "confirm"

// confirmValidity bounds how long a confirmation request may be answered.
const confirmValidity = 10 * time.Minute

// errCannotConfirm refuses a mutation the client cannot put before the user.
var errCannotConfirm = errors.New("this MCP client offers no elicitation, so the user cannot confirm the call; skipper-mcp makes no change without that confirmation")

// confirmSchema asks for nothing beyond the answer itself: accepting the form is the confirmation.
var confirmSchema = map[string]any{"type": "object", "properties": map[string]any{}}

// newConfirmKey returns the per-process key that signs confirmation request states.
func newConfirmKey() []byte {
	key := make([]byte, sha256.Size)
	if _, err := rand.Read(key); err != nil {
		panic(fmt.Sprintf("reading random bytes for the confirmation key: %v", err))
	}
	return key
}

// verdict is the user's answer to a confirmation.
type verdict int

const (
	confirmed verdict = iota
	notConfirmed
	// asking means the call must return its confirmation request; the client calls again with the answer.
	asking
)

// confirmer puts one mutating call before the user, by a server request on older protocols and by an input request from 2026-07-28 on.
type confirmer struct {
	req  *mcp.CallToolRequest
	key  []byte
	now  func() time.Time
	tool string
	args []byte

	ask   *mcp.ElicitParams
	state string
}

// confirm asks the user to confirm message; a decline or a cancel is an answer, a client without elicitation an error.
func (c *confirmer) confirm(ctx context.Context, message string) (verdict, string, error) {
	caps := c.req.ClientCapabilities()
	if caps == nil || caps.Elicitation == nil {
		return notConfirmed, "", errCannotConfirm
	}
	if c.req.ProtocolVersion() < multiRoundTripVersion {
		res, err := c.req.Session.Elicit(ctx, &mcp.ElicitParams{Message: message, RequestedSchema: confirmSchema})
		if err != nil {
			return notConfirmed, "", fmt.Errorf("asking the user to confirm: %w", err)
		}
		return answer(res.Action)
	}
	// An answer counts only for the very question this server signed, over these arguments, while it is fresh.
	if res, ok := c.req.Params.InputResponses[confirmInput].(*mcp.ElicitResult); ok && c.signed(c.req.Params.RequestState, message) {
		return answer(res.Action)
	}
	c.ask = &mcp.ElicitParams{Message: message, RequestedSchema: confirmSchema}
	c.state = c.sign(message, c.now().Add(confirmValidity))
	return asking, "", nil
}

// result is the input-required answer that carries the confirmation request.
func (c *confirmer) result() *mcp.CallToolResult {
	return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{confirmInput: c.ask}, RequestState: c.state}
}

func answer(action string) (verdict, string, error) {
	switch action {
	case elicitAccept:
		return confirmed, "", nil
	case elicitDecline:
		return notConfirmed, "the user declined", nil
	case elicitCancel:
		return notConfirmed, "the user cancelled", nil
	}
	return notConfirmed, "the user did not confirm", nil
}

// sign returns "<expiry unix>.<mac>", binding the request state to the tool, its arguments and the question.
func (c *confirmer) sign(message string, expires time.Time) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	return exp + "." + base64.RawURLEncoding.EncodeToString(c.mac(exp, message))
}

// signed reports whether state is this server's unexpired signature over this call and message.
func (c *confirmer) signed(state, message string) bool {
	exp, sig, ok := strings.Cut(state, ".")
	if !ok {
		return false
	}
	unix, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || !c.now().Before(time.Unix(unix, 0)) {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	return err == nil && hmac.Equal(got, c.mac(exp, message))
}

func (c *confirmer) mac(exp, message string) []byte {
	m := hmac.New(sha256.New, c.key)
	for _, part := range [][]byte{[]byte(c.tool), c.args, []byte(message), []byte(exp)} {
		m.Write([]byte(strconv.Itoa(len(part)) + ":"))
		m.Write(part)
	}
	return m.Sum(nil)
}

// newConfirmer returns the confirmer of one call to tool with arguments in.
func newConfirmer(req *mcp.CallToolRequest, key []byte, now func() time.Time, tool string, in any) (*confirmer, error) {
	args, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("encoding the arguments of %s: %w", tool, err)
	}
	return &confirmer{req: req, key: key, now: now, tool: tool, args: args}, nil
}

package prettylog

import (
	"testing"

	"github.com/polandy/skipper-cd/internal/logmsgtest"
)

func TestAnchors_AreAllLoggedByTheCode(t *testing.T) {
	logged := logmsgtest.Logged(t, "..", "../../cmd")
	keys := []string{MsgRunComplete, MsgStacksResolved, MsgStackDiscovered, MsgStacksDisabled}
	for msg := range anchors {
		keys = append(keys, msg)
	}
	for _, msg := range keys {
		if !logged[msg] {
			t.Errorf("anchor %q: nothing logs this message", msg)
		}
	}
}

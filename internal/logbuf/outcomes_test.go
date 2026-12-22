package logbuf

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/logmsgtest"
)

func TestOutcomeMessages_AreAllLoggedByTheCode(t *testing.T) {
	logged := logmsgtest.Logged(t, "..", "../../cmd")
	for msg := range outcomeMessages {
		if !logged[msg] {
			t.Errorf("outcome message %q: nothing logs it", msg)
		}
	}
}

// The UI keeps its own copy of the pinned set; equality carries the check above over to it.
func TestOutcomeMessages_MatchTheUIList(t *testing.T) {
	src, err := os.ReadFile("../ui/static/app-helpers.js")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?s)const LOG_OUTCOME_MESSAGES = \[(.*?)\];`).FindSubmatch(src)
	if list == nil {
		t.Fatal("LOG_OUTCOME_MESSAGES not found in app-helpers.js")
	}
	var ui []string
	for _, m := range regexp.MustCompile(`'([^']*)'`).FindAllSubmatch(list[1], -1) {
		ui = append(ui, string(m[1]))
	}
	slices.Sort(ui)
	if want := slices.Sorted(maps.Keys(outcomeMessages)); !slices.Equal(ui, want) {
		t.Errorf("LOG_OUTCOME_MESSAGES = %q, want %q", ui, want)
	}
}

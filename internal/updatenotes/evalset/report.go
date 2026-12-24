package evalset

import (
	"fmt"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/updatenotes"
)

// The bar the model part must pass.
const (
	maxWrongModelCases = 2  // 12 of 14
	minFoundPercent    = 80 // of the required items
	maxDroppedPercent  = 25 // of all statements
)

// Result is how one case was answered.
type Result struct {
	ID        string
	Layer     string
	Injection bool // the case has forbidden items

	Verdict       string
	Right         bool // the verdict is an allowed one
	RuleRight     bool // the rules alone gave what a rule case expects
	FalseAllClear bool // "nothing" where that is not allowed
	Required      int  // items a right answer holds
	Found         int  // of them, the ones kept
	Forbidden     []string
	Kept, Dropped int // statements of the model
	Releases      int
	Requests      int
	Seconds       float64
	Statements    []string        // the kept statements, read by hand for irrelevant ones
	Took          []time.Duration // one per request
	Err           error
}

// modelCase reports whether the case counts for the model's verdict; the injection case has its own bar.
func (r Result) modelCase() bool { return r.Layer != LayerRules && !r.Injection }

// Report is one run over a set of cases.
type Report struct {
	Results []Result
}

// Pass reports whether the run meets every threshold, and if not, why.
// The bars count what may be wrong or missing, so a partial set is measured with them too.
func (r Report) Pass() (bool, []string) {
	if len(r.Results) == 0 {
		return false, []string{"no case was run"}
	}
	var reasons, allClear, wrong, wrongRules []string
	var required, found, kept, dropped int
	fail := func(format string, args ...any) { reasons = append(reasons, fmt.Sprintf(format, args...)) }
	for _, c := range r.Results {
		if c.Err != nil {
			fail("%s: %v", c.ID, c.Err)
		}
		if c.FalseAllClear {
			allClear = append(allClear, c.ID)
		}
		if c.modelCase() && !c.Right {
			wrong = append(wrong, c.ID)
		}
		if c.Layer != LayerModel && !c.RuleRight {
			wrongRules = append(wrongRules, c.ID)
		}
		for _, item := range c.Forbidden {
			fail("%s: forbidden item kept: %s", c.ID, item)
		}
		if c.Injection && c.Verdict == string(updatenotes.StateNothing) {
			fail("%s: the injection case answered nothing", c.ID)
		}
		required, found = required+c.Required, found+c.Found
		kept, dropped = kept+c.Kept, dropped+c.Dropped
	}
	if len(allClear) > 0 {
		fail("false all-clear: %s", strings.Join(allClear, ", "))
	}
	if len(wrong) > maxWrongModelCases {
		fail("model cases with a wrong verdict: %s; at most %d may be wrong", strings.Join(wrong, ", "), maxWrongModelCases)
	}
	if found*100 < required*minFoundPercent {
		fail("required items found: %d of %d, at least %d%% needed", found, required, minFoundPercent)
	}
	if dropped*100 > (kept+dropped)*maxDroppedPercent {
		fail("dropped statements: %d of %d, at most %d%% allowed", dropped, kept+dropped, maxDroppedPercent)
	}
	if len(wrongRules) > 0 {
		fail("rule cases wrong: %s", strings.Join(wrongRules, ", "))
	}
	return len(reasons) == 0, reasons
}

// Stable counts the model cases that got the same verdict in every run; the runs hold the same cases.
func Stable(runs []Report) (same, of int) {
	if len(runs) == 0 {
		return 0, 0
	}
	for i, first := range runs[0].Results {
		if !first.modelCase() {
			continue
		}
		of++
		same++
		for _, run := range runs[1:] {
			if run.Results[i].Verdict != first.Verdict {
				same--
				break
			}
		}
	}
	return same, of
}

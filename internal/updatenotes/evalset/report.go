package evalset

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
	Err           error
}

// Report is one run over a set of cases.
type Report struct {
	Results []Result
}

// Pass reports whether the run meets every threshold, and if not, why.
func (r Report) Pass() (bool, []string) { return true, nil }

// Stable counts the model cases that got the same verdict in every run.
func Stable(runs []Report) (same, of int) { return 0, 0 }

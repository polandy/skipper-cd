package updatenotes

// Summary is what rides the stacks state: one line per update, no steps.
type Summary struct {
	Stacks map[string]map[string]Line `json:"stacks"`
	Model  string                     `json:"model,omitempty"` // the model's name when one is configured; never the address
}

// Line is one update in the Summary.
type Line struct {
	Target  string `json:"target"`
	State   State  `json:"state"`
	Rule    string `json:"rule,omitempty"`
	Text    string `json:"text,omitempty"` // Why, else the rule's line
	Steps   int    `json:"steps"`
	Done    int    `json:"done"`
	Notes   int    `json:"notes"`   // releases in between
	Flagged int    `json:"flagged"` // of those, with an upgrade word or a stack name
	ByModel bool   `json:"by_model,omitempty"`
}

// Summarize is nil for no records and no model.
func Summarize(records []Record, model string) *Summary { return nil }

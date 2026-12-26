package updatenotes

import "cmp"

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
	// Progress is the parts read and to read, while reading.
	Progress [2]int `json:"progress,omitzero"`
	// Asking is the release tag of each part being read, in order.
	Asking []string `json:"asking,omitempty"`
}

// Summarize is nil for no records and no model.
func Summarize(records []Record, model string) *Summary {
	if len(records) == 0 && model == "" {
		return nil
	}
	s := &Summary{Stacks: map[string]map[string]Line{}, Model: model}
	for _, r := range records {
		if s.Stacks[r.Stack] == nil {
			s.Stacks[r.Stack] = map[string]Line{}
		}
		s.Stacks[r.Stack][r.Service] = lineOf(r)
	}
	return s
}

// WithProgress marks the updates whose notes are being read.
func (s *Summary) WithProgress(progress func(stack, service string) (done, of int, asking []string, ok bool)) *Summary {
	if s == nil {
		return nil
	}
	for stack, services := range s.Stacks {
		for service, line := range services {
			if done, of, asking, ok := progress(stack, service); ok {
				line.State, line.Progress, line.Asking = StateReading, [2]int{done, of}, asking
				services[service] = line
			}
		}
	}
	return s
}

func lineOf(r Record) Line {
	flagged := 0
	for _, release := range r.Releases {
		if len(release.Words) > 0 || len(release.Names) > 0 {
			flagged++
		}
	}
	return Line{
		Target: r.Target, State: r.State, Rule: r.Rule, Text: cmp.Or(r.Why, r.Line),
		Steps: len(r.Steps), Done: len(r.Done), Notes: len(r.Releases), Flagged: flagged, ByModel: r.Model != "",
	}
}

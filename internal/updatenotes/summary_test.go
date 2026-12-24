package updatenotes

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSummarize_NilWithoutRecordsAndModel(t *testing.T) {
	if got := Summarize(nil, ""); got != nil {
		t.Errorf("Summarize(nil, \"\") = %+v, want nil", got)
	}
}

func TestSummarize_ModelAloneGivesAnEmptySummary(t *testing.T) {
	got := Summarize(nil, "gemma")

	want := &Summary{Stacks: map[string]map[string]Line{}, Model: "gemma"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Summarize = %+v, want %+v", got, want)
	}
}

func TestSummarize_LineCountsStepsDoneNotesAndFlagged(t *testing.T) {
	records := []Record{
		{
			Stack: "db", Service: "postgres", Target: "17.0", State: StateTodo, Rule: "postgres major", Line: "dump first",
			Steps: []Step{{ID: "a"}, {ID: "b"}, {ID: "c"}}, Done: []string{"b"},
			Releases: []ReleaseRef{{Tag: "16.5"}, {Tag: "16.6", Words: []string{"breaking"}}, {Tag: "17.0", Names: []string{"PGDATA"}}},
			Model:    "gemma",
		},
		{Stack: "db", Service: "web", Target: "2.10", State: StateNotRead},
	}

	got := Summarize(records, "")

	want := &Summary{Stacks: map[string]map[string]Line{"db": {
		"postgres": {
			Target: "17.0", State: StateTodo, Rule: "postgres major", Text: "dump first",
			Steps: 3, Done: 1, Notes: 3, Flagged: 2, ByModel: true,
		},
		"web": {Target: "2.10", State: StateNotRead},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Summarize = %+v, want %+v", got, want)
	}
}

func TestSummary_JSONKeys(t *testing.T) {
	summary := Summarize([]Record{{
		Stack: "db", Service: "pg", Target: "17", State: StateTodo, Rule: "r", Line: "l",
		Steps: []Step{{ID: "a"}}, Done: []string{"a"}, Releases: []ReleaseRef{{Tag: "17", Words: []string{"breaking"}}},
		Model: "gemma",
	}}, "gemma")

	got, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}

	want := `{"stacks":{"db":{"pg":{"target":"17","state":"todo","rule":"r","text":"l",` +
		`"steps":1,"done":1,"notes":1,"flagged":1,"by_model":true}}},"model":"gemma"}`
	if string(got) != want {
		t.Errorf("json = %s, want %s", got, want)
	}
}

func TestSummarize_TextIsWhyElseTheRuleLine(t *testing.T) {
	records := []Record{
		{Stack: "s", Service: "why", Line: "the line", Why: "the why"},
		{Stack: "s", Service: "line", Line: "the line"},
	}

	got := Summarize(records, "").Stacks["s"]

	for service, want := range map[string]string{"why": "the why", "line": "the line"} {
		if got[service].Text != want {
			t.Errorf("%s: Text = %q, want %q", service, got[service].Text, want)
		}
	}
}

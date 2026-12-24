package updatenotes

import "testing"

func TestVerdict(t *testing.T) {
	read := func(tag string) ReleaseRef { return ReleaseRef{Tag: tag, Read: true} }
	badForm := func(tag string) Dropped { return Dropped{Text: tag, Reason: reasonBadForm} }
	unproven := Dropped{Text: "Do it.", Reason: reasonNotFound}
	for _, c := range []struct {
		name  string
		rec   Record
		state State
		why   string
	}{
		{"any step is todo, whatever else is open", Record{
			Steps: []Step{{Origin: OriginRule}}, Releases: []ReleaseRef{{Tag: "2.0"}}, Dropped: []Dropped{unproven},
		}, StateTodo, ""},
		{"all read without a step", Record{Releases: []ReleaseRef{read("1.1"), read("v2.0")}}, StateNothing, ""},
		{"a database patch, read", Record{Rule: ruleDatabasePatch, Releases: []ReleaseRef{read("2.0")}}, StateNothing, ""},
		{"a database patch, not read", Record{Rule: ruleDatabasePatch, Releases: []ReleaseRef{{Tag: "2.0"}}}, StateUnclear,
			"0 of 1 release notes were read. The others were left out by the limit; 0 of them contain upgrade words."},
		{"a passed version and an unknown kind do not count", Record{Releases: []ReleaseRef{read("2.0")}, Dropped: []Dropped{
			{Text: "a", Reason: reasonUnknownKind}, {Text: "b", Reason: "names 0.9, which 1.0 has already passed"},
		}}, StateNothing, ""},
		{"a failed part before everything else", Record{
			Releases: []ReleaseRef{{Tag: "1.1"}, {Tag: "1.2", LinkOnly: true}, {Tag: "1.3"}, {Tag: "2.0", Read: true, Cut: true}},
			Dropped:  []Dropped{unproven, badForm("1.1"), badForm("1.1")},
		}, StateUnclear, "1 of 4 release notes were read and name no step. " +
			"One could not be read: the model's answer did not match the form skipper expects, twice."},
		{"two failed releases", Record{
			Releases: []ReleaseRef{{Tag: "1.1"}, {Tag: "2.0"}}, Dropped: []Dropped{badForm("1.1"), {Text: "2.0", Reason: reasonNoText}},
		}, StateUnclear, "0 of 2 release notes were read and name no step. " +
			"2 could not be read: the model's answer did not match the form skipper expects, twice."},
		{"left out before link only", Record{Releases: []ReleaseRef{
			{Tag: "1.1", LinkOnly: true, Words: []string{"breaking"}}, {Tag: "1.2", Words: []string{"breaking"}}, {Tag: "1.3"}, read("2.0"),
		}}, StateUnclear, "1 of 4 release notes were read. The others were left out by the limit; 1 of them contains upgrade words."},
		{"link only before cut", Record{Releases: []ReleaseRef{
			{Tag: "1.1", Read: true, Cut: true}, {Tag: "2.0", LinkOnly: true},
		}}, StateUnclear, "The notes of 2.0 are only a link, no text. skipper does not follow it."},
		{"cut before unproven", Record{
			Releases: []ReleaseRef{{Tag: "2.0", Read: true, Cut: true}}, Dropped: []Dropped{unproven},
		}, StateUnclear, "The notes of 2.0 were cut at the size limit."},
		{"unproven statements", Record{
			Releases: []ReleaseRef{read("2.0")}, Dropped: []Dropped{unproven, {Text: "x", Reason: reasonTooShort}},
		}, StateUnclear, "The model named 2 things without a passage from the notes. They were dropped; read the notes yourself."},
		{"no release at all", Record{}, StateUnclear, "There are no release notes of 2.0, so what it asks for is not known."},
		{"no release of the target", Record{Releases: []ReleaseRef{read("1.1"), read("latest")}}, StateUnclear,
			"There are no release notes of 2.0, so what it asks for is not known."},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.rec.Running, c.rec.Target = "1.0", "2.0"
			state, why := Verdict(c.rec)
			if state != c.state || why != c.why {
				t.Errorf("Verdict = %q, %q\nwant      %q, %q", state, why, c.state, c.why)
			}
		})
	}
}

func TestVerdict_TargetIsFoundWithoutItsVariant(t *testing.T) {
	for target, release := range map[string]string{"2.0-alpine": "v2.0", "v2.0": "2.0", "nightly": "nightly"} {
		if state, why := Verdict(Record{Target: target, Releases: []ReleaseRef{{Tag: release, Read: true}}}); state != StateNothing {
			t.Errorf("%s with release %s: %q, %q", target, release, state, why)
		}
	}
}

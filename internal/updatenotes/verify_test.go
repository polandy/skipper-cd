package updatenotes

import (
	"strings"
	"testing"
)

// readItems reads one note of version 3.0, running 1.5, with one answer.
func readItems(t *testing.T, text string, facts Facts, items ...[4]string) Record {
	t.Helper()
	n := note("3.0", text)
	return mustRead(t, answers(says(t, items...)), recordOf("1.5", n), facts, n)
}

func onlyStep(t *testing.T, r Record) Step {
	t.Helper()
	if len(r.Steps) != 1 || len(r.Dropped) != 0 {
		t.Fatalf("steps = %+v, dropped = %+v, want one step", r.Steps, r.Dropped)
	}
	return r.Steps[0]
}

func wantDropped(t *testing.T, r Record, want ...Dropped) {
	t.Helper()
	if len(r.Steps) != 0 {
		t.Errorf("steps = %+v, want none", r.Steps)
	}
	wantEqual(t, "dropped", r.Dropped, want)
}

func TestVerify_KeptItemBecomesAStep(t *testing.T) {
	got := onlyStep(t, readItems(t, "Breaking: please run a Backup first.", Facts{},
		[4]string{"before", " Back up. ", "please run a Backup first", ""}))
	wantEqual(t, "step", got, Step{
		ID: StepID(OriginNotes, "3.0\nplease run a backup first"), When: WhenBefore, Text: "Back up.", Origin: OriginNotes,
		Quote: "please run a Backup first", Version: "3.0", URL: "https://notes.example/3.0", Backup: true,
	})
}

func TestVerify_MarkupQuotesAndSpacesDoNotMatter(t *testing.T) {
	for _, quote := range []string{
		`the "OLD" setting was removed`,
		"The “OLD” setting\n  was removed",
		"> ## the *\"OLD\"* `setting` was __removed__",
	} {
		r := readItems(t, "Breaking: The **“OLD”** setting\nwas `removed`.", Facts{}, [4]string{"change", "Remove it.", quote, ""})
		if step := onlyStep(t, r); step.ID != StepID(OriginNotes, "3.0\n"+`the "old" setting was removed`) || step.Quote != quote {
			t.Errorf("%q: step = %+v", quote, step)
		}
	}
}

func TestVerify_DropsAChangedCharacter(t *testing.T) {
	r := readItems(t, "Breaking:\n+ image: example/db:2", Facts{}, [4]string{"change", "Change the image.", "- image: example/db:2", ""})
	wantDropped(t, r, Dropped{Text: "Change the image.", Reason: "quote not found in the notes"})
	wantState(t, r, StateUnclear,
		"The model named 1 thing without a passage from the notes. It was dropped; read the notes yourself.")
}

func TestVerify_DropsAQuoteFromAnotherRelease(t *testing.T) {
	first, second := note("2.0", "Breaking: run the first migration."), note("3.0", "Breaking: nothing else.")
	r := mustRead(t, answers(noItems, says(t, [4]string{"after", "Migrate.", "run the first migration", ""})),
		recordOf("1.5", first, second), Facts{}, first, second)
	wantDropped(t, r, Dropped{Text: "Migrate.", Reason: "quote not found in the notes"})
}

func TestVerify_DropsAShortQuote(t *testing.T) {
	const text = "Breaking: a b cdefghi and a b cdefghij and incompatible migrations."
	for quote, kept := range map[string]bool{
		"":                        false,
		"***":                     false,
		"a b cdefghi":             false, // 11 characters
		"a b cdefghij":            true,
		"incompatible migrations": false, // two words
	} {
		r := readItems(t, text, Facts{}, [4]string{"after", "Do it.", quote, ""})
		if kept {
			onlyStep(t, r)
			continue
		}
		wantDropped(t, r, Dropped{Text: "Do it.", Reason: "quote too short"})
	}
}

func TestVerify_DropsAnUnknownKind(t *testing.T) {
	r := readItems(t, "Breaking: run the migration.", Facts{}, [4]string{"first", "Migrate.", "run the migration", ""})
	wantDropped(t, r, Dropped{Text: "Migrate.", Reason: "unknown kind"})
}

func TestVerify_MasksAndCutsTextAndQuote(t *testing.T) {
	quote := "set password=hunter2hunter2 now " + strings.Repeat("é", 500)
	r := readItems(t, "Breaking: "+quote, Facts{},
		[4]string{"change", "Set password=hunter2hunter2 " + strings.Repeat("ü", 300), quote, ""},
		[4]string{"change", "Use token=abcdefgh12345678 " + strings.Repeat("ö", 300), "not in there at all", ""})
	if len(r.Steps) != 1 || len(r.Dropped) != 1 {
		t.Fatalf("steps = %+v, dropped = %+v", r.Steps, r.Dropped)
	}
	wantEqual(t, "text", r.Steps[0].Text, "Set password=*** "+strings.Repeat("ü", 183))
	wantEqual(t, "quote", r.Steps[0].Quote, "set password=*** now "+strings.Repeat("é", 379))
	wantEqual(t, "dropped text", r.Dropped[0].Text, "Use token=*** "+strings.Repeat("ö", 186))
}

func TestVerify_EmptyTextShowsTheQuote(t *testing.T) {
	r := readItems(t, "Breaking: run the migration.", Facts{}, [4]string{"after", " ", "run the migration", ""})
	if step := onlyStep(t, r); step.Text != "run the migration" {
		t.Errorf("text = %q, want the quote", step.Text)
	}
}

func TestVerify_TouchesOnlyANameOfTheStackInTheQuote(t *testing.T) {
	facts := Facts{EnvNames: []string{"DB_HOST", "DB_PORT"}, Volumes: []string{"/data"}, Images: []string{"ghcr.io/team/postgres"}}
	for _, c := range []struct{ name, quote, fact, want string }{
		{"the model's fact", "move DB_HOST and DB_PORT away", "DB_PORT", "DB_PORT"},
		{"no fact", "move DB_PORT and DB_HOST away", "", "DB_HOST"},
		{"fact not in the quote", "move the folder /data away", "DB_HOST", "/data"},
		{"fact not of the stack", "move SMTP_HOST and postgres away", "SMTP_HOST", "postgres"},
		{"part of a longer word", "move OLD_DB_HOST_NAME away now", "", ""},
		{"nothing of the stack", "move everything away now", "everything", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			step := onlyStep(t, readItems(t, "Breaking: "+c.quote, facts, [4]string{"change", "Move it.", c.quote, c.fact}))
			if step.Touches != c.want {
				t.Errorf("touches = %q, want %q", step.Touches, c.want)
			}
		})
	}
}

func TestVerify_BackupIsReadFromTheQuote(t *testing.T) {
	for quote, want := range map[string]bool{
		"please Back up your data": true,
		"take a **backup** first":  true,
		"create a dump of it":      true,
		"run the migration now":    false,
	} {
		step := onlyStep(t, readItems(t, "Breaking: "+quote, Facts{}, [4]string{"before", "Make a backup.", quote, ""}))
		if step.Backup != want {
			t.Errorf("%q: backup = %v, want %v", quote, step.Backup, want)
		}
	}
}

func TestVerify_IntermediateVersion(t *testing.T) {
	for _, c := range []struct{ name, running, target, quote, stop, dropped string }{
		{"ahead", "1.5", "3.0", "upgrade to 2.0 before this one", "2.0", ""},
		{"numbers, not text", "1.9", "3.0", "upgrade to 1.10 or 1.9.4 before this", "1.10", ""},
		{"highest below the target", "1.5", "3.0", "from 1.2 go to 2.0, then 2.4.1, then 3.0", "2.4.1", ""},
		{"passed", "2.0.1", "3.0", "upgrade from 1.9 to v2.0 before this", "", "names 2.0, which 2.0.1 has already passed"},
		{"just reached", "2.0", "3.0", "upgrade to 2.0.0 before this one", "", "names 2.0.0, which 2.0 has already passed"},
		{"only the target ahead", "1.5", "3.0", "from 1.2 you can go to 3.0", "", ""},
		{"no version", "1.5", "3.0", "install the previous major first", "", ""},
		{"date versions", "2025.1.0", "2026.3.0", "upgrade to 2025.10.0 before this one", "2025.10.0", ""},
		{"unreadable number", "1.5", "3.0", "upgrade to 99999999999999999999.1 before", "", ""},
		{"running without a version", "latest", "3.0", "upgrade to 2.0 before this one", "2.0", ""},
		{"target without a version", "1.5", "stable", "upgrade to 2.0 before this one", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := note(c.target, "Breaking: "+c.quote)
			r := mustRead(t, answers(says(t, [4]string{"intermediate", "Stop there.", c.quote, ""})), recordOf(c.running, n), Facts{}, n)
			if r.Stop != c.stop {
				t.Errorf("stop = %q, want %q", r.Stop, c.stop)
			}
			if c.dropped != "" {
				wantDropped(t, r, Dropped{Text: "Stop there.", Reason: c.dropped})
				wantState(t, r, StateNothing, "")
				return
			}
			if step := onlyStep(t, r); step.When != WhenFirst {
				t.Errorf("when = %q, want first", step.When)
			}
		})
	}
}

func TestVerify_HighestStopOfAllItemsWins(t *testing.T) {
	r := readItems(t, "Breaking: go to 2.10 first. Then go to 2.9 next.", Facts{},
		[4]string{"intermediate", "2.10", "go to 2.10 first", ""}, [4]string{"intermediate", "2.9", "go to 2.9 next", ""})
	if len(r.Steps) != 2 || r.Stop != "2.10" {
		t.Errorf("stop = %q with %d steps, want 2.10 with 2", r.Stop, len(r.Steps))
	}
}

func TestVerify_StopOfARuleStays(t *testing.T) {
	n := note("8.0", "Breaking: go to 7.0 first.")
	rec := recordOf("5.0", n)
	rec.Rule, rec.Stop = ruleOneMajor, "6.0"
	r := mustRead(t, answers(says(t, [4]string{"intermediate", "Stop there.", "go to 7.0 first", ""})), rec, Facts{}, n)
	onlyStep(t, r)
	if r.Stop != "6.0" {
		t.Errorf("stop = %q, want the rule's 6.0", r.Stop)
	}
}

func TestVerify_SameQuoteIsOneStep(t *testing.T) {
	first, second := note("2.0", "Breaking: run the *migration* now."), note("3.0", "Breaking: Run the migration now.")
	r := mustRead(t, answers(
		says(t, [4]string{"before", "one", "run the *migration* now", ""}, [4]string{"after", "two", "run the migration now", ""}),
		says(t, [4]string{"after", "three", "Run the migration now", ""}),
	), recordOf("1.5", first, second), Facts{}, first, second)
	if step := onlyStep(t, r); step.Text != "one" || step.Version != "2.0" {
		t.Errorf("step = %+v, want the first one", step)
	}
}

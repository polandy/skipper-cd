package updatenotes

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/polandy/skipper-cd/internal/redact"
)

const (
	maxTextChars  = 200
	maxQuoteChars = 400
	minQuoteChars = 12
	minQuoteWords = 3
)

// Why a statement or a part of the notes is in Record.Dropped; Verdict tells them apart.
const (
	reasonNotFound    = "quote not found in the notes"
	reasonTooShort    = "quote too short"
	reasonUnknownKind = "unknown kind"
	reasonBadForm     = "the model's answer did not match the form skipper expects, twice"
	reasonNoAnswer    = "the model server gave no usable answer, twice"
	reasonNoText      = "its text is missing"
)

const kindIntermediate = "intermediate"

var whenOfKind = map[string]When{
	kindIntermediate: WhenFirst, "before": WhenBefore, "change": WhenChange, "after": WhenAfter,
}

var whenOrder = []When{WhenFirst, WhenBefore, WhenChange, WhenAfter}

var (
	asksForBackup = regexp.MustCompile(`back ?up|\bdump`)
	versionNumber = regexp.MustCompile(`\d+\.\d+(\.\d+)*`)
)

// keeper turns the model's statements into steps of rec, as far as the notes prove them.
type keeper struct {
	rec    *Record
	facts  Facts
	quotes map[string]bool // normalised quotes of the kept steps
	steps  []Step
}

// take checks the statements the model made about p.
func (k *keeper) take(p part, items []item) {
	source := normalise(p.text)
	for _, it := range items {
		quote := normalise(it.quote)
		if reason := objection(it.kind, quote, source); reason != "" {
			k.drop(it, reason)
			continue
		}
		if k.quotes[quote] {
			continue
		}
		if it.kind == kindIntermediate {
			highest, stop := versionsIn(it.quote, k.rec.Running, k.rec.Target)
			running := versionOf(k.rec.Running)
			if highest != "" && running != nil && compareVersions(versionOf(highest), running) <= 0 {
				k.drop(it, fmt.Sprintf("names %s, which %s has already passed", highest, k.rec.Running))
				continue
			}
			if !stopIsByRule(*k.rec) && compareVersions(versionOf(stop), versionOf(k.rec.Stop)) > 0 {
				k.rec.Stop = stop
			}
		}
		k.quotes[quote] = true
		k.steps = append(k.steps, k.stepOf(it, quote, p.note))
	}
}

// finish adds the kept steps behind the rule steps, by release and then by time.
func (k *keeper) finish() {
	place := func(s Step) int {
		release := slices.IndexFunc(k.rec.Releases, func(r ReleaseRef) bool { return r.Tag == s.Version })
		return release*len(whenOrder) + slices.Index(whenOrder, s.When)
	}
	slices.SortStableFunc(k.steps, func(a, b Step) int { return cmp.Compare(place(a), place(b)) })
	k.rec.Steps = append(k.rec.Steps, k.steps...)
}

func (k *keeper) drop(it item, reason string) {
	k.rec.Dropped = append(k.rec.Dropped, Dropped{Text: it.shownText(), Reason: reason})
}

func (k *keeper) stepOf(it item, quote string, note Note) Step {
	return Step{
		ID:      StepID(OriginNotes, note.Tag+"\n"+quote),
		When:    whenOfKind[it.kind],
		Text:    it.shownText(),
		Origin:  OriginNotes,
		Quote:   cutChars(redact.FreeText(it.quote), maxQuoteChars),
		Version: note.Tag,
		URL:     note.URL,
		Touches: touches(it.fact, it.quote, k.facts.Names()),
		Backup:  asksForBackup.MatchString(quote),
	}
}

// shownText is the masked text; the quote stands in for an empty one.
func (it item) shownText() string {
	text := cmp.Or(strings.TrimSpace(it.text), strings.TrimSpace(it.quote))
	return cutChars(redact.FreeText(text), maxTextChars)
}

// objection says why a statement is not kept; quote and source are normalised.
func objection(kind, quote, source string) string {
	switch {
	case !strings.Contains(source, quote):
		return reasonNotFound
	case utf8.RuneCountInString(quote) < minQuoteChars || len(strings.Fields(quote)) < minQuoteWords:
		return reasonTooShort
	case whenOfKind[kind] == "":
		return reasonUnknownKind
	}
	return ""
}

var markup = strings.NewReplacer(
	"“", `"`, "”", `"`, "„", `"`, "‟", `"`, "‘", "'", "’", "'", "‚", "'", "‛", "'",
	"*", "", "_", "", "`", "", ">", "", "#", "",
)

// normalise drops what differs between a passage and its copy without changing the words.
func normalise(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(markup.Replace(text)), " "))
}

// touches is the name of the stack the quote contains, preferably the one the model named.
func touches(fact, quote string, names []string) string {
	if slices.Contains(names, fact) && strings.Contains(quote, fact) {
		return fact
	}
	for _, name := range names {
		if containsToken(quote, name) {
			return name
		}
	}
	return ""
}

// requiredStop is the highest version between running and target that a first step's quote names.
func requiredStop(steps []Step, running, target string) string {
	stop := ""
	for _, s := range steps {
		if s.When != WhenFirst {
			continue
		}
		if _, named := versionsIn(s.Quote, running, target); compareVersions(versionOf(named), versionOf(stop)) > 0 {
			stop = named
		}
	}
	return stop
}

// versionsIn returns the highest version in quote and the highest one between running and target; "" for none.
func versionsIn(quote, running, target string) (highest, stop string) {
	from, to := versionOf(running), versionOf(target)
	for _, text := range versionNumber.FindAllString(quote, -1) {
		v := versionOf(text)
		if v == nil {
			continue
		}
		if highest == "" || compareVersions(v, versionOf(highest)) > 0 {
			highest = text
		}
		between := to != nil && compareVersions(v, to) < 0 && compareVersions(v, from) > 0
		if between && (stop == "" || compareVersions(v, versionOf(stop)) > 0) {
			stop = text
		}
	}
	return highest, stop
}

// versionOf reads the dotted numbers a tag starts with, dates included; nil when there are none.
func versionOf(tag string) []int {
	m := leadingVersion.FindStringSubmatch(tag)
	if m == nil {
		return nil
	}
	var nums []int
	for _, digits := range strings.Split(m[1], ".") {
		n, err := strconv.Atoi(digits)
		if err != nil {
			return nil
		}
		nums = append(nums, n)
	}
	return nums
}

// compareVersions counts a missing number as 0.
func compareVersions(a, b []int) int {
	for len(a) < len(b) {
		a = append(a, 0)
	}
	for len(b) < len(a) {
		b = append(b, 0)
	}
	return slices.Compare(a, b)
}

func cutChars(text string, limit int) string {
	if chars := []rune(text); len(chars) > limit {
		return string(chars[:limit])
	}
	return text
}

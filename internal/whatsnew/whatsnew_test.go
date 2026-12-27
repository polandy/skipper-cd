package whatsnew

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const header = "# What's new\nlanguages: en\nsince: 0.47.0\n"

func TestParse_ReadsHeaderSectionsAndPoints(t *testing.T) {
	text := header + "\n## 0.48.0\n### en\n- **Is it live?** Ask for any commit. `Activity`\n" +
		"- **A stack is a page.** It opens with Back. `Stacks > a stack`\n\n## 0.47.0\nnothing visible: internals only\n"
	got, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	want := Doc{
		Languages: []string{"en"},
		Since:     Version{0, 47, 0},
		Sections: []Section{
			{Version: Version{0, 48, 0}, Points: map[string][]Point{"en": {
				{Title: "Is it live?", Text: "Ask for any commit.", Place: "Activity"},
				{Title: "A stack is a page.", Text: "It opens with Back.", Place: "Stacks > a stack"},
			}}},
			{Version: Version{0, 47, 0}, NothingVisible: "internals only"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParse_AcceptsAFileWithoutSectionsAndCRLF(t *testing.T) {
	got, err := Parse(strings.ReplaceAll(header, "\n", "\r\n"))
	if err != nil || len(got.Sections) != 0 || got.Since != (Version{0, 47, 0}) {
		t.Errorf("Parse = %+v, %v", got, err)
	}
}

func TestParse_RejectsWhatTheGrammarDoesNotAllow(t *testing.T) {
	section := header + "## 0.47.0\n### en\n"
	for name, tc := range map[string]struct{ text, want string }{
		"empty file":             {"", "line 1: want \"# What's new\""},
		"no title":               {"languages: en\nsince: 0.47.0\n", "line 1"},
		"no languages":           {"# What's new\nsince: 0.47.0\n", "languages:"},
		"empty language":         {"# What's new\nlanguages: en, \nsince: 0.47.0\n", "languages:"},
		"no since":               {"# What's new\nlanguages: en\n", "since:"},
		"since not a version":    {"# What's new\nlanguages: en\nsince: soon\n", "since:"},
		"bad heading":            {header + "## 0.47\n", "not a version"},
		"leading zero":           {header + "## 0.047.0\n", "not a version"},
		"text outside a section": {header + "hello\n", "line 4"},
		"unknown language":       {header + "## 0.47.0\n### de\n", "0.47.0: language \"de\""},
		"language twice":         {section + "- **A.** B. `C`\n### en\n", "0.47.0: a second \"### en\""},
		"point without block":    {header + "## 0.47.0\n- **A.** B. `C`\n", "0.47.0"},
		"no place":               {section + "- **A.** B.\n", "0.47.0: a point is"},
		"no bold":                {section + "- A. B. `C`\n", "0.47.0: a point is"},
		"other markdown":         {section + "- **A.** *B*. `C`\n", "0.47.0: no links"},
		"underscore emphasis":    {section + "- **A.** _really_ now. `C`\n", "0.47.0: no links"},
		"code in the sentence":   {section + "- **A.** Set `x` now. `C`\n", "0.47.0: a point is"},
		"link":                   {section + "- **A.** See https://example.org now. `C`\n", "0.47.0: no links"},
		"strikethrough":          {section + "- **A.** ~~B~~ now. `C`\n", "0.47.0: no links"},
		"inline HTML":            {section + "- **A.** <b>B</b> now. `C`\n", "0.47.0: no links"},
		"HTML in the place":      {section + "- **A.** B. `<br>`\n", "0.47.0: no links"},
		"markdown link":          {section + "- **A.** See [x](y). `C`\n", "0.47.0: no links"},
		"issue number":           {section + "- **A.** Fixes #12. `C`\n", "0.47.0: no links"},
		"nothing without reason": {header + "## 0.47.0\nnothing visible:\n", "0.47.0: \"nothing visible:\""},
		"nothing and points":     {section + "- **A.** B. `C`\nnothing visible: x\n", "0.47.0: \"nothing visible:\""},
		"points after nothing":   {header + "## 0.47.0\nnothing visible: x\n### en\n", "0.47.0: \"nothing visible:\""},
	} {
		_, err := Parse(tc.text)
		if !errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want ErrFormat naming %q", name, err, tc.want)
		}
	}
}

func TestParse_KeepsAnUnderscoreInsideAWord(t *testing.T) {
	got, err := Parse(header + "## 0.47.0\n### en\n- **A.** Set self_heal or max_age now. `everywhere`\n")
	if err != nil || got.Sections[0].Points["en"][0].Text != "Set self_heal or max_age now." {
		t.Errorf("Parse = %+v, %v", got, err)
	}
}

func TestParseVersion_ComparesNumbersNotStrings(t *testing.T) {
	low, errLow := ParseVersion("0.2.0")
	high, errHigh := ParseVersion("0.10.0")
	if errLow != nil || errHigh != nil || low.Compare(high) >= 0 || high.Compare(low) <= 0 {
		t.Errorf("0.2.0 must sort before 0.10.0 (%v, %v)", errLow, errHigh)
	}
	if high.String() != "0.10.0" {
		t.Errorf("String() = %q", high.String())
	}
}

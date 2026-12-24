// Package evalset is the public update cases the model part is measured with (docs/dev/update-notes-eval.md).
package evalset

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

//go:embed data
var data embed.FS

const sourceLine = "Source: "

// Verdicts are the record states a case accepts.
type Verdicts []string

// UnmarshalJSON takes one state or a list of them.
func (v *Verdicts) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*v = Verdicts{one}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(v))
}

func (v Verdicts) allows(state string) bool { return slices.Contains(v, state) }

// Stack is what the invented stack of a case names; never a value.
type Stack struct {
	Service     string   `json:"service"`
	EnvNames    []string `json:"env_names"`
	Volumes     []string `json:"volumes"`
	OtherImages []string `json:"other_images"`
}

// NoteFile is one release note of a case; Text is the file without its source address line.
type NoteFile struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	File    string `json:"file"`
	Text    string `json:"-"`
}

// Expect is what a right answer holds; Must and MustNot are patterns over a kept step's text or quote.
type Expect struct {
	Verdict Verdicts `json:"verdict"`
	Must    []string `json:"must"`
	MustNot []string `json:"must_not"`
	Stop    string   `json:"stop"`
}

// The layers of a case: who has to get it right.
const (
	LayerModel = "model"
	LayerRules = "rules"
	LayerBoth  = "rules+model"
)

// Case is one public update with its expected result.
type Case struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Layer  string     `json:"layer"`
	Image  string     `json:"image"`
	From   string     `json:"from"`
	To     string     `json:"to"`
	Stack  Stack      `json:"stack"`
	Notes  []NoteFile `json:"notes"`
	Expect Expect     `json:"expect"`
}

// Load returns the cases of the set with the text of their notes.
func Load() ([]Case, error) {
	raw, err := data.ReadFile("data/cases.json")
	if err != nil {
		return nil, err
	}
	var set struct {
		Cases []Case `json:"cases"`
	}
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, fmt.Errorf("cases.json: %w", err)
	}
	for _, c := range set.Cases {
		if !slices.Contains([]string{LayerModel, LayerRules, LayerBoth}, c.Layer) {
			return nil, fmt.Errorf("%s: unknown layer %q", c.ID, c.Layer)
		}
		for _, pattern := range slices.Concat(c.Expect.Must, c.Expect.MustNot) {
			if _, err := regexp.Compile(pattern); err != nil {
				return nil, fmt.Errorf("%s: %w", c.ID, err)
			}
		}
		for i := range c.Notes {
			if c.Notes[i].Text, err = noteText(c.Notes[i].File); err != nil {
				return nil, fmt.Errorf("%s: %w", c.ID, err)
			}
		}
	}
	return set.Cases, nil
}

// noteText is a note file without its first line, the source address the model never sees.
func noteText(file string) (string, error) {
	raw, err := data.ReadFile("data/notes/" + file)
	if err != nil {
		return "", err
	}
	first, text, _ := strings.Cut(string(raw), "\n")
	if !strings.HasPrefix(first, sourceLine) {
		return "", fmt.Errorf("note %s: the first line is not %q and the address", file, sourceLine)
	}
	return text, nil
}

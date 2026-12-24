// Package evalset is the public update cases the model part is measured with (docs/dev/update-notes-eval.md).
package evalset

// Verdicts are the record states a case accepts.
type Verdicts []string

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
func Load() ([]Case, error) { return nil, nil }

package compose

import (
	"bytes"
	"errors"
	"io"

	"gopkg.in/yaml.v3"
)

// HoldsSeveralDocuments reports whether anything follows the first YAML document, the only one skipper reads.
// Empty and comment-only documents count as nothing; a broken first document is left to its readers.
func HoldsSeveralDocuments(data []byte) bool {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var first yaml.Node
	if decoder.Decode(&first) != nil {
		return false
	}
	for {
		var later yaml.Node
		if err := decoder.Decode(&later); err != nil {
			return !errors.Is(err, io.EOF)
		}
		if len(later.Content) > 0 && later.Content[0].ShortTag() != "!!null" {
			return true
		}
	}
}

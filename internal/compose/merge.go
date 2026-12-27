package compose

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// Flatten returns the one document compose merges the YAML documents of data into; a single document comes back as is.
func Flatten(data []byte) ([]byte, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var documents []yaml.Node
	for {
		var document yaml.Node
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		documents = append(documents, document)
	}
	if len(documents) < 2 {
		return data, nil
	}
	merged := map[string]any{}
	for i, document := range documents {
		var next map[string]any // stays nil for an empty document
		if err := document.Decode(&next); err != nil {
			return nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		expandShortForms(next)
		applyTags(document.Content[0], merged, next)
		merged = mergeMaps(merged, next)
	}
	return yaml.Marshal(merged)
}

// applyTags honours compose's !reset (the key goes) and !override (nothing earlier survives) in a later document.
func applyTags(node *yaml.Node, merged, next map[string]any) {
	if node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		switch value.Tag {
		case "!reset":
			delete(merged, key)
			delete(next, key)
		case "!override":
			delete(merged, key)
		default:
			earlier, _ := merged[key].(map[string]any)
			later, _ := next[key].(map[string]any)
			applyTags(value, earlier, later)
		}
	}
}

// mergeMaps merges later over earlier: mappings by key, lists appended, anything else replaced unless later is null.
func mergeMaps(earlier, later map[string]any) map[string]any {
	for key, value := range later {
		switch v := value.(type) {
		case nil:
			if _, set := earlier[key]; set {
				continue
			}
		case map[string]any:
			if old, ok := earlier[key].(map[string]any); ok {
				value = mergeMaps(old, v)
			}
		case []any:
			if old, ok := earlier[key].([]any); ok {
				value = append(old, v...)
			}
		}
		earlier[key] = value
	}
	return earlier
}

// expandShortForms writes each service's build:, extends: and environment: as a mapping, so documents merge whatever form they use.
func expandShortForms(document map[string]any) {
	services, _ := document["services"].(map[string]any)
	for _, definition := range services {
		service, _ := definition.(map[string]any)
		for key, field := range map[string]string{"build": "context", "extends": "service"} {
			if short, ok := service[key].(string); ok {
				service[key] = map[string]any{field: short}
			}
		}
		switch environment := service["environment"].(type) {
		case []any:
			service["environment"] = environmentMap(environment)
		case map[any]any: // yaml.v3's shape once any name is not a string
			named := map[string]any{}
			for name, value := range environment {
				named[fmt.Sprint(name)] = value
			}
			service["environment"] = named
		}
	}
}

// environmentMap reads the NAME=value list form; a bare NAME has a null value.
func environmentMap(entries []any) map[string]any {
	named := map[string]any{}
	for _, entry := range stringsOf(entries) {
		name, value, set := strings.Cut(entry, "=")
		if set {
			named[name] = value
		} else {
			named[name] = nil
		}
	}
	return named
}

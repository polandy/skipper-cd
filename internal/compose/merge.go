package compose

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"gopkg.in/yaml.v3"
)

// Flatten returns the one document compose merges the YAML documents of data into; a single document comes back as is.
func Flatten(data []byte) ([]byte, error) {
	flat, _, err := flatten(data)
	return flat, err
}

// references are what compose resolves in each document on its own, so no later one takes them back.
type references struct{ include, extends []any }

// collect adds the include: and extends: entries of one document.
func (r *references) collect(document map[string]any) {
	include, _ := document["include"].([]any)
	r.include = append(r.include, include...)
	for _, service := range servicesOf(document) {
		if extends, ok := service["extends"].(map[string]any); ok {
			r.extends = append(r.extends, maps.Clone(extends)) // merging writes into the original
		}
	}
}

// flatten is Flatten with the references of several documents; nil for a single one.
func flatten(data []byte) ([]byte, *references, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var documents []yaml.Node
	for {
		var document yaml.Node
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		documents = append(documents, document)
	}
	if len(documents) < 2 {
		return data, nil, nil
	}
	merged, found := map[string]any{}, &references{}
	for i, document := range documents {
		var next map[string]any // stays nil for an empty document
		if err := document.Decode(&next); err != nil {
			return nil, nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		expandShortForms(next)
		found.collect(next)
		applyTags(document.Content[0], merged, next)
		dropReplaced(merged, next)
		merged = mergeMaps(merged, next)
	}
	flat, err := yaml.Marshal(merged)
	return flat, found, err
}

// servicesOf returns the services of a document that are mappings, by name.
func servicesOf(document map[string]any) map[string]map[string]any {
	services, _ := document["services"].(map[string]any)
	out := map[string]map[string]any{}
	for name, definition := range services {
		if service, ok := definition.(map[string]any); ok {
			out[name] = service
		}
	}
	return out
}

// dropReplaced removes what compose replaces whole instead of merging: command, entrypoint and healthcheck.test.
func dropReplaced(merged, next map[string]any) {
	earlier := servicesOf(merged)
	for name, later := range servicesOf(next) {
		for _, key := range []string{"command", "entrypoint"} {
			if later[key] != nil {
				delete(earlier[name], key)
			}
		}
		if check, _ := later["healthcheck"].(map[string]any); check["test"] != nil {
			old, _ := earlier[name]["healthcheck"].(map[string]any)
			delete(old, "test")
		}
	}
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
				old = append(old, v...)
				value = old
			}
		}
		earlier[key] = value
	}
	return earlier
}

// expandShortForms writes each service field that has a short and a long form in one of them, so documents merge whatever form they use.
func expandShortForms(document map[string]any) {
	for _, service := range servicesOf(document) {
		for key, field := range map[string]string{"build": "context", "extends": "service"} {
			if short, ok := service[key].(string); ok {
				service[key] = map[string]any{field: short}
			}
		}
		for _, key := range []string{"environment", "labels"} {
			switch written := service[key].(type) {
			case []any:
				service[key] = pairsMap(written)
			case map[any]any: // yaml.v3's shape once any name is not a string
				named := map[string]any{}
				for name, value := range written {
					named[fmt.Sprint(name)] = value
				}
				service[key] = named
			}
		}
		expandNames(service, "networks", func() any { return nil })
		expandNames(service, "depends_on", func() any { return map[string]any{"condition": "service_started", "required": true} })
		if file, ok := service["env_file"].(string); ok {
			service["env_file"] = []any{file}
		}
	}
}

// expandNames turns a list of names under key into a mapping, each with the value of the long form.
func expandNames(service map[string]any, key string, long func() any) {
	list, ok := service[key].([]any)
	if !ok {
		return
	}
	named := map[string]any{}
	for _, name := range stringsOf(list) {
		named[name] = long()
	}
	service[key] = named
}

// pairsMap reads the NAME=value list form; a bare NAME has a null value.
func pairsMap(entries []any) map[string]any {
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

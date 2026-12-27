package compose

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ErrLaterDocument marks a file whose first YAML document reads, but not the file as a whole.
var ErrLaterDocument = errors.New("a later YAML document cannot be read")

// maxExpandedBytes bounds the size of several documents with every alias written out.
const maxExpandedBytes = 8 * MaxFileBytes

// documentEnd is YAML's "..." line; yaml.v3 wants a "---" before the next document.
var documentEnd = regexp.MustCompile(`^\.\.\.([ \t]+(#.*)?)?\r?$`)

// Decode decodes into out the one document compose merges the YAML documents of data into.
func Decode(data []byte, out any) error {
	merged, _, err := mergeDocuments(data)
	if err != nil {
		return err
	}
	if merged == nil {
		return yaml.Unmarshal(data, out)
	}
	return merged.Decode(out)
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

// firstDocumentReads reports whether data's first document alone is a compose file.
func firstDocumentReads(data []byte) bool {
	var f File
	return yaml.Unmarshal(data, &f) == nil
}

// mergeDocuments merges several documents and collects their references; both are nil for a single one.
func mergeDocuments(data []byte) (*yaml.Node, *references, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(separateDocuments(data)))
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
		return nil, nil, nil
	}
	if err := checkExpandedSize(documents); err != nil {
		return nil, nil, err
	}
	merged, found := map[string]any{}, &references{}
	for i, document := range documents {
		var next map[string]any // stays nil for an empty document
		if err := decodeDocument(&document, i == 0, merged, &next); err != nil {
			return nil, nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		expandShortForms(next)
		found.collect(next)
		dropReplaced(merged, next)
		merged = mergeMaps(merged, next)
	}
	return nodeOf(merged), found, nil
}

// decodeDocument applies one document's tags to merged and decodes it into next, refusing what a single file would be refused for.
func decodeDocument(document *yaml.Node, first bool, merged map[string]any, next *map[string]any) error {
	applyTags(document.Content[0], merged, true)
	if !first {
		pruneReset(document) // the first document is checked as written
	}
	if err := document.Decode(&File{}); err != nil {
		return err
	}
	pruneReset(document)
	return document.Decode(next)
}

// nodeOf builds the node of a decoded value; yaml.Marshal cannot write every string so that it reads back.
func nodeOf(value any) *yaml.Node {
	scalar := func(tag, text string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: text} }
	switch v := value.(type) {
	case nil:
		return scalar("!!null", "null")
	case string:
		return scalar("!!str", v)
	case bool:
		return scalar("!!bool", strconv.FormatBool(v))
	case int, int64, uint64:
		return scalar("!!int", fmt.Sprint(v))
	case float64:
		switch {
		case math.IsNaN(v):
			return scalar("!!float", ".nan")
		case math.IsInf(v, 1):
			return scalar("!!float", ".inf")
		case math.IsInf(v, -1):
			return scalar("!!float", "-.inf")
		}
		return scalar("!!float", strconv.FormatFloat(v, 'g', -1, 64))
	case time.Time:
		return scalar("!!timestamp", v.Format(time.RFC3339Nano))
	case []any:
		node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range v {
			node.Content = append(node.Content, nodeOf(item))
		}
		return node
	case map[string]any:
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			node.Content = append(node.Content, nodeOf(key), nodeOf(v[key]))
		}
		return node
	case map[any]any: // yaml.v3's shape once any key is not a string
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		byText := func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }
		for _, key := range slices.SortedFunc(maps.Keys(v), byText) {
			node.Content = append(node.Content, nodeOf(key), nodeOf(v[key]))
		}
		return node
	default: // yaml.v3 decodes into no other type
		return scalar("!!str", fmt.Sprint(v))
	}
}

// separateDocuments adds the "---" yaml.v3 misses after a "..." line.
func separateDocuments(data []byte) []byte {
	var out [][]byte
	ended := false
	for _, line := range bytes.Split(data, []byte("\n")) {
		content := bytes.TrimSpace(line)
		switch {
		case documentEnd.Match(line):
			ended = true
		case !ended || len(content) == 0 || content[0] == '#':
		default:
			if !bytes.HasPrefix(line, []byte("---")) && content[0] != '%' {
				out = append(out, []byte("---"))
			}
			ended = false
		}
		out = append(out, line)
	}
	return bytes.Join(out, []byte("\n"))
}

// expandedSize estimates a node written out: its bytes, and the lines that each level above indents.
type expandedSize struct{ bytes, lines int }

// indentWidth is what one level of indentation adds to a written line.
const indentWidth = 4

// checkExpandedSize refuses documents whose aliases multiply beyond maxExpandedBytes, before anything decodes them.
func checkExpandedSize(documents []yaml.Node) error {
	sizes := map[*yaml.Node]expandedSize{}
	tooLarge := fmt.Errorf("the documents expand to more than %d bytes; use fewer aliases", maxExpandedBytes)
	var measure func(node *yaml.Node) (expandedSize, error)
	measure = func(node *yaml.Node) (expandedSize, error) {
		if node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		if size, seen := sizes[node]; seen {
			return size, nil
		}
		sizes[node] = expandedSize{bytes: maxExpandedBytes + 1} // an anchor inside itself
		size := expandedSize{bytes: 1 + len(node.Value), lines: 1 + strings.Count(node.Value, "\n")}
		for _, child := range node.Content {
			of, err := measure(child)
			if err != nil {
				return size, err
			}
			size.bytes += of.bytes + indentWidth*of.lines
			size.lines += of.lines
			if size.bytes > maxExpandedBytes {
				return size, tooLarge
			}
		}
		if size.bytes > maxExpandedBytes {
			return size, tooLarge
		}
		sizes[node] = size
		return size, nil
	}
	total := 0
	for i := range documents {
		size, err := measure(&documents[i])
		if err != nil {
			return err
		}
		if total += size.bytes; total > maxExpandedBytes {
			return tooLarge
		}
	}
	return nil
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
	earlier, _ := merged["services"].(map[string]any)
	for name, later := range servicesOf(next) {
		old, _ := earlier[name].(map[string]any)
		for _, key := range []string{"command", "entrypoint"} {
			if later[key] != nil {
				delete(old, key)
			}
		}
		if check, _ := later["healthcheck"].(map[string]any); check["test"] != nil {
			oldCheck, _ := old["healthcheck"].(map[string]any)
			delete(oldCheck, "test")
		}
	}
}

// resolved follows an alias to the node it names.
func resolved(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return node.Alias
	}
	return node
}

// applyTags removes from the earlier documents what a later one's !reset or !override discards, through aliases and a single merge key below the root.
func applyTags(node *yaml.Node, merged map[string]any, root bool) {
	node = resolved(node)
	if node.Kind != yaml.MappingNode || len(merged) == 0 {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], resolved(node.Content[i+1])
		switch {
		case key.ShortTag() == "!!merge":
			if !root { // compose ignores tags behind a root merge key and in a list of merges
				applyTags(value, merged, false)
			}
		case value.Tag == "!reset" || value.Tag == "!override":
			delete(merged, key.Value)
		default:
			earlier, _ := merged[key.Value].(map[string]any)
			applyTags(value, earlier, false)
		}
	}
}

// pruneReset drops every key with a !reset value, also where it is only an anchor's definition, as compose does.
func pruneReset(node *yaml.Node) {
	if node.Kind == yaml.MappingNode {
		kept := make([]*yaml.Node, 0)
		for i := 0; i+1 < len(node.Content); i += 2 {
			if resolved(node.Content[i+1]).Tag != "!reset" {
				kept = append(kept, node.Content[i], node.Content[i+1])
			}
		}
		node.Content = kept
	}
	for _, child := range node.Content {
		pruneReset(child)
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

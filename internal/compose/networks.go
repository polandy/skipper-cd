package compose

import (
	"fmt"
	"path/filepath"
	"strings"
)

// OwnedNetworks returns the non-external networks the compose file at path and its include: files declare, as written; read serves the files, so any revision can be asked for.
// A network declared in several files carries every definition, in reading order.
func OwnedNetworks(path string, read func(path string) ([]byte, error)) (map[string][]any, error) {
	networks := map[string][]any{}
	queue := []string{filepath.Clean(path)}
	seen := map[string]bool{queue[0]: true}
	for i := 0; i < len(queue) && i <= 2*maxReferencedFiles; i++ {
		data, err := read(queue[i])
		if err != nil {
			return nil, fmt.Errorf("read compose file %s: %w", queue[i], err)
		}
		f, err := ParseRecordedBytes(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", queue[i], err)
		}
		for name, definition := range f.Networks {
			if !isExternal(definition) {
				networks[name] = append(networks[name], definition)
			}
		}
		for _, inc := range resolvePaths(f.localIncludes(), filepath.Dir(queue[i])) {
			if !seen[inc] {
				seen[inc] = true
				queue = append(queue, inc)
			}
		}
	}
	return networks, nil
}

// localIncludes is includePaths without remote (URL) resources.
func (f *File) localIncludes() []string {
	var out []string
	for _, p := range f.includePaths() {
		if !strings.Contains(p, "://") {
			out = append(out, p)
		}
	}
	return out
}

// isExternal reports whether a network definition names a network compose does not manage.
func isExternal(definition any) bool {
	m, ok := definition.(map[string]any)
	if !ok {
		return false
	}
	external, set := m["external"]
	return set && external != nil && external != false && external != "false"
}

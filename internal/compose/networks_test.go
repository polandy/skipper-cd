package compose

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

// files serves compose files from a map, like one revision of the repo.
func files(m map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		content, ok := m[path]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte(content), nil
	}
}

func TestOwnedNetworks_CollectsOwnNetworksAcrossIncludes(t *testing.T) {
	got, _, err := OwnedNetworks("/s/docker-compose.yml", files(map[string]string{
		"/s/docker-compose.yml": `
include: [sub/a.yml, {path: [b.yml, "${X}.yml"]}, "https://example.com/c.git"]
networks:
  back: {internal: true}
  plain:
  owned: {external: false}
  proxy: {external: true}
  legacy: {external: {name: old}}
`,
		"/s/sub/a.yml":      "include: [../docker-compose.yml, nested.yml]\nnetworks: {back: {mtu: 1}}\n",
		"/s/b.yml":          "services: {}\n",
		"/s/sub/nested.yml": "networks: {deep: {}}\n",
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]any{
		"back":  {map[string]any{"internal": true}, map[string]any{"mtu": 1}},
		"plain": {nil},
		"owned": {map[string]any{"external": false}},
		"deep":  {map[string]any{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OwnedNetworks = %v, want %v", got, want)
	}
}

func TestOwnedNetworks_NamesTheFileItCannotUse(t *testing.T) {
	_, _, err := OwnedNetworks("/s/docker-compose.yml", files(map[string]string{"/s/docker-compose.yml": "include: [gone.yml]\n"}), false)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "/s/gone.yml") {
		t.Errorf("err = %v, want fs.ErrNotExist naming /s/gone.yml", err)
	}
	_, _, err = OwnedNetworks("/s/docker-compose.yml", files(map[string]string{"/s/docker-compose.yml": "networks: [a]\n"}), false)
	if err == nil || !strings.Contains(err.Error(), "/s/docker-compose.yml: parse compose file") {
		t.Errorf("err = %v, want a parse error naming the file", err)
	}
}

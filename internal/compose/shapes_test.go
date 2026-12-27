package compose

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// shapedBase has a field at every level a later document can reach.
const shapedBase = `services:
  signal:
    image: a:1
    build: {context: ., dockerfile: Dockerfile}
    container_name: signal
    ports: ["1:1"]
    healthcheck: {test: [CMD, "true"], interval: 9s}
    environment: {A: "1"}
    labels: {l: v}
  other:
    image: o:1
networks:
  back: {driver: bridge}
`

var shapedPaths = [][]string{
	{"services"},
	{"services", "signal"},
	{"services", "signal", "image"},
	{"services", "signal", "build"},
	{"services", "signal", "build", "dockerfile"},
	{"services", "signal", "container_name"},
	{"services", "signal", "ports"},
	{"services", "signal", "healthcheck"},
	{"services", "signal", "healthcheck", "test"},
	{"services", "signal", "environment"},
	{"services", "signal", "labels", "l"},
	{"networks", "back"},
}

// shape writes one later document around path; a plain one may remove what is below path.
type shape struct {
	later func(path []string) string
	plain bool
}

// nested writes `{a: {b: leaf}}` for the path a, b.
func nested(path []string, leaf string) string {
	for _, key := range slices.Backward(path) {
		leaf = "{" + key + ": " + leaf + "}"
	}
	return leaf
}

// keyed rewrites the last key of path, keeping the levels above.
func keyed(path []string, entry func(key string) string) string {
	return nested(path[:len(path)-1], "{"+entry(path[len(path)-1])+"}")
}

func valued(leaf string) func([]string) string {
	return func(path []string) string { return nested(path, leaf) }
}

func shapes() map[string]shape {
	out := map[string]shape{
		"plain reset":              {valued("!reset null"), true},
		"plain override":           {valued("!override {}"), true},
		"tagged document":          {func(p []string) string { return "!foo " + nested(p, "{}") }, false},
		"reset document":           {func(p []string) string { return "!reset " + nested(p, "{}") }, false},
		"override with a reset":    {valued("!override {image: a:2, build: !reset ., healthcheck: !reset {test: [CMD, 'true']}}"), true},
		"reset in a list":          {valued("[!reset x]"), false},
		"reset in a listed map":    {valued("[{a: !reset x}]"), false},
		"tagged merge key":         {valued("{!!merge x-foo: {healthcheck: !reset null, build: !reset null, ports: !reset null}}"), false},
		"merge of a tagged map":    {valued("{<<: !reset {a: b}}"), false},
		"merge of a tagged key":    {valued("{<<: {!foo restart: always}}"), false},
		"merge of a tagged value":  {valued("{<<: {restart: !foo always}}"), false},
		"merge list with tag keys": {valued("{<<: [{!foo restart: always}]}"), false},
	}
	for name, tag := range map[string]string{"custom": "!foo", "reset": "!reset", "override": "!override", "binary": "!!binary", "int": "!!int"} {
		out[name+" tag on a key"] = shape{func(p []string) string {
			return keyed(p, func(k string) string { return tag + " " + k + ": {}" })
		}, false}
		out[name+" tag on a new key"] = shape{func(p []string) string {
			return keyed(p, func(k string) string { return tag + " x-new: a, " + k + ": {}" })
		}, false}
	}
	for name, leaf := range map[string]string{
		"a custom tagged map": "!foo {target: x}", "a custom tagged scalar": "!foo x", "a binary value": "!!binary aGk=",
		"a map": "{target: x}", "a list": "[x]", "a scalar": "x", "a number": "5", "null": "null",
		"a number as key": "{1: a}", "a map with a new key": "{x-new: a}",
	} {
		out["value: "+name] = shape{valued(leaf), false}
	}
	return out
}

// leaves lists the paths of every field and list item below value; compose replaces healthcheck.test whole, so only the field counts.
func leaves(value any, path string, into map[string]bool) {
	if strings.HasSuffix(path, ".healthcheck.test") {
		into[path] = true
		return
	}
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			leaves(child, path+"."+key, into)
		}
	case []any:
		for _, item := range v {
			leaves(item, path+fmt.Sprintf("[%v]", item), into)
		}
	default:
		into[path] = true
	}
}

// loses names the first field of base that result lacks, ignoring what is below removable.
func loses(t *testing.T, content, removable string) (string, error) {
	t.Helper()
	var base, result any
	if err := yaml.Unmarshal([]byte(shapedBase), &base); err != nil {
		t.Fatal(err)
	}
	if err := Decode([]byte(content), &result); err != nil {
		return "", err
	}
	want, got := map[string]bool{}, map[string]bool{}
	leaves(base, "", want)
	leaves(result, "", got)
	for path := range want {
		below := removable != "" && (path == removable || strings.HasPrefix(path, removable+".") || strings.HasPrefix(path, removable+"["))
		if !below && !got[path] {
			return path, nil
		}
	}
	return "", nil
}

// Whatever the merge does not handle for certain is refused, never silently dropped.
func TestDecode_KeepsEveryFirstDocumentFieldOrRefuses(t *testing.T) {
	for name, s := range shapes() {
		for _, path := range shapedPaths {
			later := s.later(path)
			removable := ""
			if s.plain {
				removable = "." + strings.Join(path, ".")
			}
			t.Run(name+" at "+strings.Join(path, "."), func(t *testing.T) {
				lost, err := loses(t, shapedBase+"---\n"+later+"\n", removable)

				if err == nil && lost != "" {
					t.Errorf("%s silently drops %s", later, lost)
				}
			})
		}
	}
}

func TestParse_RefusesWhatItCannotMergeNamingTheLine(t *testing.T) {
	const two = "services:\n  signal:\n    image: a:1\n    ports: [\"1:1\"]\n"
	override := "!override {image: a:2, build: !reset ., healthcheck: !reset {test: [CMD, 'true']}}"
	for name, tc := range map[string]struct{ content, want string }{
		"tagged key":                    {two + "---\nservices:\n  signal: {!foo restart: always}\n", "line 7: "},
		"tagged key in the first":       {"services:\n  signal:\n    !foo image: a:1\n---\nservices: {}\n", "line 3: "},
		"after a document end":          {two + "...\nservices:\n  signal: {!foo restart: always}\n", "line 7: "},
		"tagged merge key":              {two + "---\nservices:\n  signal: {!!merge x-foo: {ports: !reset null}}\n", "line 7: "},
		"reset in an override":          {two + "---\nservices:\n  signal: " + override + "\n", "line 7: "},
		"reset in overridden services":  {two + "---\nservices: !override\n  signal: {build: !reset .}\n", "line 7: "},
		"reset behind an alias":         {two + "---\nx-a: &a {build: !reset .}\nservices:\n  signal: !override {labels: *a}\n", "line 6: "},
		"reset merged into an override": {two + "---\nx-a: &a {build: !reset .}\nservices:\n  signal: !override {<<: *a}\n", "line 6: "},
		"override in the first":         {"services:\n  signal: " + override + "\n---\nservices: {}\n", "line 2: "},
		"custom tag on a value":         {two + "---\nservices:\n  signal: {restart: !foo always}\n", "line 7: the tag !foo "},
		"reset on a whole document":     {two + "--- !reset\nservices: {}\n", "line 5: !reset on a whole document "},
		"reset on a list item":          {two + "---\nservices:\n  signal:\n    ports: [!reset \"2:2\"]\n", "line 8: !reset on a list item "},
		"reset inside a list":           {two + "---\nservices:\n  signal:\n    volumes: [{source: !reset null, target: /x}]\n", "line 8: !reset inside a list "},
		"override on a merge key":       {two + "---\nservices:\n  signal: {<<: !override {restart: always}}\n", "line 7: !override on a merge key "},
		"reset in a list of merges":     {two + "---\nservices:\n  signal: {<<: [!reset {restart: always}]}\n", "line 7: !reset in a list of merges "},
		"a list becomes a scalar":       {two + "---\nservices:\n  signal:\n    ports: 5\n", "line 8: "},
		"a mapping becomes a list":      {"services:\n  signal:\n    build: {context: .}\n    deploy: {replicas: 1}\n---\nservices:\n  signal:\n    deploy: [a]\n", "line 8: "},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseBytes([]byte(tc.content))

			if !errors.Is(err, ErrLaterDocument) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want ErrLaterDocument at %q", err, tc.want)
			}
		})
	}
}

// compose appends a single string to a list in these fields.
func TestParse_AppendsStringAndListForms(t *testing.T) {
	var out map[string]map[string]map[string][]string
	content := "services:\n  a: {dns: [x], tmpfs: y, env_file: z}\n---\nservices:\n  a: {dns: w, tmpfs: [v], env_file: [u]}\n"

	if err := Decode([]byte(content), &out); err != nil {
		t.Fatal(err)
	}

	want := map[string][]string{"dns": {"x", "w"}, "tmpfs": {"y", "v"}, "env_file": {"z", "u"}}
	for key, values := range want {
		if got := out["services"]["a"][key]; !slices.Equal(got, values) {
			t.Errorf("%s = %v, want %v", key, got, values)
		}
	}
}

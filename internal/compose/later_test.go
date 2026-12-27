package compose

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const firstWithPort = "services:\n  db:\n    image: a\n    ports: [\"1:1\"]\n---\n"

// The expectations are what docker compose 5.7.1 prints for the same files.
func TestParse_HonoursTagsBehindAliasesAndMergeKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		later string
		ports []any
	}{
		"reset behind an alias":                    {"x-p: &p !reset null\nservices:\n  db: {ports: *p}\n", nil},
		"reset behind a merge key":                 {"x-m: &m\n  ports: !reset null\nservices:\n  db:\n    <<: *m\n", nil},
		"override in an aliased mapping":           {"x-s: &s\n  db:\n    ports: !override [\"2:2\"]\nservices: *s\n", []any{"2:2"}},
		"own key beside a merged reset":            {"x-m: &m\n  ports: !reset null\nservices:\n  db:\n    <<: *m\n    ports: [\"3:3\"]\n", []any{"3:3"}},
		"reset in a list of merges is not one":     {"x-m: &m\n  ports: !reset null\nx-n: &n\n  ports: [\"4:4\"]\nservices:\n  db:\n    <<: [*m, *n]\n", []any{"1:1", "4:4"}},
		"own key before the merge beats its reset": {"x-m: &m\n  ports: !reset null\nservices:\n  db:\n    ports: [\"3:3\"]\n    <<: *m\n", []any{"3:3"}},
		"reset behind a merge key inside an alias": {"x-m: &m\n  ports: !reset null\nx-s: &s\n  db:\n    <<: *m\nservices: *s\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := ParseBytes([]byte(firstWithPort + tc.later))
			if err != nil {
				t.Fatal(err)
			}

			if got := f.Services["db"].Ports; !reflect.DeepEqual(got, tc.ports) {
				t.Errorf("ports = %#v, want %#v", got, tc.ports)
			}
		})
	}
}

func TestParse_DocumentEndStartsTheNextDocument(t *testing.T) {
	for name, content := range map[string]string{
		"bare":                    "services:\n  db:\n    image: a\n...\nservices:\n  db:\n    image: b\n",
		"comments, CRLF":          "services:\r\n  db:\r\n    image: a\r\n... # end\r\n\r\n# next\r\nservices:\r\n  db:\r\n    image: b\r\n",
		"followed by a separator": "services:\n  db:\n    image: a\n...\n---\nservices:\n  db:\n    image: b\n",
		"at the end of the file":  "services:\n  db:\n    image: b\n...\n",
		"indented dots are text":  "services:\n  db:\n    image: b\n    command: |\n      ...\n      x: y\n",
	} {
		t.Run(name, func(t *testing.T) {
			f, err := ParseBytes([]byte(content))
			if err != nil {
				t.Fatal(err)
			}

			if got := f.Services["db"].Image; got != "b" {
				t.Errorf("image = %q, want b", got)
			}
		})
	}
}

func TestParse_RefusesDocumentsThatExpandBeyondTheBound(t *testing.T) {
	big := "x-a: &a " + strings.Repeat("x", 10_000) + "\nx-b: [" + strings.Repeat("*a,", 1000) + "*a]\n"
	var deep strings.Builder // many short entries far below the top, so indentation is what costs
	deep.WriteString("x-a: &a [" + strings.Repeat("1,", 1000) + "1]\nx-b: &b [" + strings.Repeat("*a,", 99) + "*a]\nx-c: ")
	deep.WriteString(strings.Repeat("{k: ", 50) + "*b" + strings.Repeat("}", 50) + "\n")
	for name, later := range map[string]string{"one long value": big, "deep nesting": deep.String()} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseBytes([]byte("services: {}\n---\n" + later))

			if !errors.Is(err, ErrLaterDocument) || !strings.Contains(err.Error(), "expand to more than") {
				t.Errorf("err = %v, want ErrLaterDocument naming the expanded size", err)
			}
		})
	}
}

func TestParse_MarksOnlyAnErrorBeyondTheFirstDocument(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		later   bool
	}{
		"later syntax":        {"services: {}\n---\nservices: [\n", true},
		"later not a mapping": {"services: {}\n---\nnginx\n", true},
		"merged shape":        {"services: {}\n---\nservices: [a]\n", true},
		"first syntax":        {"services: [\n---\nservices: {}\n", false},
		"single document":     {"nginx\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseBytes([]byte(tc.content))

			if err == nil || errors.Is(err, ErrLaterDocument) != tc.later {
				t.Errorf("err = %v, want an error with ErrLaterDocument = %v", err, tc.later)
			}
		})
	}
}

func TestReferencedFiles_ReportsAnIncludedFileWithAnUnreadableLaterDocument(t *testing.T) {
	path := write(t, "include:\n  - path: inc.yml\n    env_file: inc.env\n")
	dir := filepath.Dir(path)
	writeFile := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	env := writeFile("inc.env", "A=1\n---\nB=2\n") // no compose file, so no document to read
	inc := writeFile("inc.yml", "include: [{path: deep.yml, env_file: deep.env}]\n---\nservices: {}\n")
	deep := writeFile("deep.yml", "services: {}\n")
	deepEnv := writeFile("deep.env", "C=3\n")

	if _, err := ReferencedFiles(path); err != nil {
		t.Fatalf("readable files: %v", err)
	}

	writeFile("inc.yml", "include: [{path: deep.yml, env_file: deep.env}]\n---\nservices: [\n")
	files, err := ReferencedFiles(path)

	if !errors.Is(err, ErrLaterDocument) || !strings.HasPrefix(err.Error(), inc+": ") {
		t.Errorf("err = %v, want ErrLaterDocument for %s", err, inc)
	}
	if !slices.Contains(files, inc) || !slices.Contains(files, env) {
		t.Errorf("files = %v, want at least %s and %s", files, inc, env)
	}
	// The env files of the first document are still masked and tracked.
	if got := IncludedEnvFiles(path); !slices.Contains(got, env) || !slices.Contains(got, deepEnv) {
		t.Errorf("included env files = %v, want %s and %s (%s)", got, env, deepEnv, deep)
	}
}

func TestOwnedNetworks_ReadsAFileWithATagBehindAnAlias(t *testing.T) {
	path := write(t, "services: {}\nnetworks:\n  back: {driver: bridge}\n---\nx-p: &p !reset null\nservices:\n  db: {ports: *p}\n")

	got, _, err := OwnedNetworks(path, os.ReadFile, false)

	if err != nil || len(got["back"]) != 1 {
		t.Errorf("networks = %v, err = %v, want back", got, err)
	}
}

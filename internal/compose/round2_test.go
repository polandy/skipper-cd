package compose

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// docker compose 5.7.1 ignores a tag behind a merge key at the root of a document.
func TestParse_IgnoresTagsBelowARootMergeKey(t *testing.T) {
	const first = "services:\n  db:\n    ports: [\"1:1\"]\n    healthcheck: {test: \"true\"}\n---\n"
	for name, tc := range map[string]struct {
		later string
		ports []any
	}{
		"reset behind an alias":   {"x-a: &a\n  services:\n    db:\n      healthcheck: !reset null\n      ports: !reset null\n<<: *a\n", []any{"1:1"}},
		"reset written inline":    {"<<: {services: {db: {healthcheck: !reset null, ports: !reset null}}}\n", []any{"1:1"}},
		"override written inline": {"<<: {services: {db: {ports: !override [\"9:9\"]}}}\n", []any{"1:1", "9:9"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := ParseBytes([]byte(first + tc.later))
			if err != nil {
				t.Fatal(err)
			}

			db := f.Services["db"]
			if !reflect.DeepEqual(db.Ports, tc.ports) || db.Healthcheck == nil {
				t.Errorf("ports = %v healthcheck = %v, want %v and a healthcheck", db.Ports, db.Healthcheck, tc.ports)
			}
		})
	}
}

// Each document is checked as a single one would be, so a later one cannot hide an earlier mistake.
func TestParse_RefusesADocumentThatIsRefusedOnItsOwn(t *testing.T) {
	bomb := "services: {}\nnetworks:\n  a: &a [x, x, x, x, x, x, x, x, x, x]\n"
	for i, name := 'b', 'a'; i <= 'e'; i, name = i+1, i {
		bomb += fmt.Sprintf("  %c: &%c [%s*%c]\n", i, i, strings.Repeat(fmt.Sprintf("*%c, ", name), 9), name)
	}
	for name, first := range map[string]string{
		"ports as a string":  "services:\n  db:\n    ports: \"80:80\"\n",
		"image as a mapping": "services:\n  db:\n    image: {a: b}\n",
		"services as a list": "services: [db]\n",
		"ports twice":        "services:\n  db:\n    ports: [\"1:1\"]\n    ports: [\"2:2\"]\n",
		"excessive aliasing": bomb,
		// Content skipper does not read must not dilute the alias ratio.
		"aliasing after ignored content": "x-pad: [" + strings.Repeat("1, ", 20_000) + "1]\n" + bomb,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseBytes([]byte(first)); err == nil {
				t.Fatal("the document alone parses, so the case tests nothing")
			}
			later := "---\nservices:\n  db:\n    image: b\n    ports: [\"3:3\"]\nnetworks: {a: {}, b: {}, c: {}, d: {}, e: {}}\n"

			_, err := ParseBytes([]byte(first + later))

			if err == nil || errors.Is(err, ErrLaterDocument) {
				t.Errorf("err = %v, want the first document's error", err)
			}
		})
	}
	t.Run("a later document", func(t *testing.T) {
		_, err := ParseBytes([]byte("services: {}\n---\nservices:\n  db:\n    ports: \"80:80\"\n---\nservices:\n  db:\n    ports: [\"1:1\"]\n"))

		if !errors.Is(err, ErrLaterDocument) || !strings.Contains(err.Error(), "document 2: ") {
			t.Errorf("err = %v, want ErrLaterDocument naming document 2", err)
		}
	})
}

// yaml.v3 writes such strings in a list so that it cannot read them back.
func TestParse_KeepsStringsThatStartWithANewlineOrSpace(t *testing.T) {
	const content = "services:\n  db:\n    image: a\n    volumes: [\"\\n  x\\ny\", \" x\\ny\"]\n    ports: [1, 2.5, true, null]\n---\nservices: {}\n"

	f, err := ParseBytes([]byte(content))
	if err != nil {
		t.Fatal(err)
	}

	db := f.Services["db"]
	if want := []any{"\n  x\ny", " x\ny"}; !reflect.DeepEqual(db.Volumes, want) {
		t.Errorf("volumes = %q, want %q", db.Volumes, want)
	}
	if want := []any{1, 2.5, true, nil}; !reflect.DeepEqual(db.Ports, want) {
		t.Errorf("ports = %#v, want %#v", db.Ports, want)
	}
}

// writeTree writes files beside a compose file and returns their paths by name.
func writeTree(t *testing.T, root string, files map[string]string) (composePath string, paths func(string) string) {
	t.Helper()
	composePath = write(t, root)
	paths = func(name string) string { return filepath.Join(filepath.Dir(composePath), name) }
	for name, content := range files {
		if err := os.WriteFile(paths(name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return composePath, paths
}

// manyIncludes writes count empty files and returns the include: line naming them.
func manyIncludes(files map[string]string, count int) string {
	var names []string
	for i := range count {
		name := fmt.Sprintf("f%d.yml", i)
		files[name] = "services: {}\n"
		names = append(names, name)
	}
	return "include: [" + strings.Join(names, ", ") + "]\n"
}

func TestReferencedFiles_LaterDocumentsNeverPushOutTheFirstOnes(t *testing.T) {
	for name, tc := range map[string]struct {
		later   int
		tooMany bool
	}{
		"within their own bound": {63, false},
		"beyond it":              {70, true},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"a.yml": "include: [nested.yml]\n", "nested.yml": "networks: {back: {}}\n"}
			root := "include: [a.yml]\n---\n" + manyIncludes(files, tc.later)
			path, in := writeTree(t, root, files)

			got, err := ReferencedFiles(path)

			if errors.Is(err, ErrTooManyReferences) != tc.tooMany || (!tc.tooMany && err != nil) {
				t.Errorf("err = %v, want ErrTooManyReferences = %v", err, tc.tooMany)
			}
			if !slices.Contains(got, in("a.yml")) || !slices.Contains(got, in("nested.yml")) {
				t.Errorf("files = %v, want a.yml and nested.yml", got)
			}
			if !tc.tooMany && len(got) != tc.later+2 {
				t.Errorf("%d files, want %d", len(got), tc.later+2)
			}
			networks, _, err := OwnedNetworks(path, os.ReadFile, false)
			if !tc.tooMany && (err != nil || len(networks["back"]) != 1) {
				t.Errorf("networks = %v, err = %v, want back", networks, err)
			}
		})
	}
}

// A single document is walked as before: cut at the bound, without an error.
func TestReferencedFiles_SingleDocumentsAreCutAsBefore(t *testing.T) {
	files := map[string]string{}
	root := manyIncludes(files, 200)
	path, _ := writeTree(t, root, files)

	got, err := ReferencedFiles(path)

	if err != nil || len(got) != 200 {
		t.Errorf("%d files, err = %v, want the 200 named ones", len(got), err)
	}
}

func TestReferencedFiles_AFileIncludedAlsoAsEnvFileIsStillAComposeFile(t *testing.T) {
	for name, root := range map[string]string{
		"same entry":               "include: [{path: inc.yml, env_file: inc.yml}]\n",
		"env first":                "include:\n  - {path: other.yml, env_file: inc.yml}\n  - inc.yml\n",
		"env only by a later file": "include: [inc.yml, other.yml]\n",
	} {
		t.Run(name, func(t *testing.T) {
			path, in := writeTree(t, root, map[string]string{
				"other.yml": "include: [{path: none.yml, env_file: inc.yml}]\n",
				"inc.yml":   "include: [deep.yml]\n---\nservices: [\n",
				"deep.yml":  "services: {}\n",
			})

			got, err := ReferencedFiles(path)

			if !errors.Is(err, ErrLaterDocument) || !strings.HasPrefix(err.Error(), in("inc.yml")+": ") {
				t.Errorf("err = %v, want ErrLaterDocument for inc.yml", err)
			}
			if !slices.Contains(got, in("deep.yml")) {
				t.Errorf("files = %v, want deep.yml", got)
			}
		})
	}
}

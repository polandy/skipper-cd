package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestParse_MergesEveryDocumentAsComposeDoes(t *testing.T) {
	path := write(t, `services:
  web:
    image: nginx:1.25
    ports: ["80:80"]
    environment: [A=1]
    healthcheck: {test: "true", interval: 5s}
    volumes: ["data:/data"]
---
services:
  web:
    image: nginx:1.26
    build: ./web
    ports: ["81:81"]
    environment: {B: "2"}
    healthcheck: {retries: 9}
    volumes: ["logs:/logs"]
  db:
    image: postgres:17
---
---
networks:
  back: {}
`)

	f, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}

	web := f.Services["web"]
	if web.Image != "nginx:1.26" || web.Build == nil || len(web.Ports) != 2 {
		t.Errorf("web = %+v, want the later image and build and both ports", web)
	}
	if got := web.EnvNames(); !slices.Equal(got, []string{"A", "B"}) {
		t.Errorf("env names = %v, want [A B]", got)
	}
	if got := web.VolumeTargets(); !slices.Equal(got, []string{"/data", "/logs"}) {
		t.Errorf("volume targets = %v, want [/data /logs]", got)
	}
	if h := web.Healthcheck; h == nil || h.Interval != "5s" || h.Retries != "9" {
		t.Errorf("healthcheck = %+v, want interval 5s and retries 9", h)
	}
	if f.Services["db"].Image != "postgres:17" {
		t.Errorf("db image = %q, want postgres:17", f.Services["db"].Image)
	}
	if _, ok := f.Networks["back"]; !ok {
		t.Errorf("networks = %v, want back", f.Networks)
	}
}

func TestParse_LaterDocumentHonoursResetAndOverride(t *testing.T) {
	path := write(t, `services:
  web:
    image: nginx:1.25
    container_name: web
    ports: ["80:80"]
  gone:
    image: redis:7
---
services:
  web:
    image: !reset null
    container_name: !reset other
    ports: !override ["82:82"]
  gone: !reset {}
`)

	f, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}

	web := f.Services["web"]
	if web.Image != "" || web.ContainerName != "" || !slices.Equal(web.Ports, []any{"82:82"}) {
		t.Errorf("web = %+v, want no image, no container_name and only port 82", web)
	}
	if _, ok := f.Services["gone"]; ok {
		t.Errorf("services = %v, want gone removed", f.Services)
	}
}

func TestParse_MergesShortFormsOfALaterDocument(t *testing.T) {
	path := write(t, `services:
  web:
    build: {dockerfile: Dockerfile.web}
    environment: {A: "1"}
---
services:
  web:
    build: ./web
    environment: [B=2, C]
`)

	f, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}

	web := f.Services["web"]
	build, _ := web.Build.(map[string]any)
	if build["context"] != "./web" || build["dockerfile"] != "Dockerfile.web" {
		t.Errorf("build = %v, want context ./web and dockerfile Dockerfile.web", web.Build)
	}
	if got := web.EnvNames(); !slices.Equal(got, []string{"A", "B", "C"}) {
		t.Errorf("env names = %v, want [A B C]", got)
	}
}

func TestParse_ErrorOnInvalidLaterDocument(t *testing.T) {
	for name, later := range map[string]string{"syntax": "services: [\n", "no mapping": "nginx\n"} {
		t.Run(name, func(t *testing.T) {
			path := write(t, "services:\n  web:\n    image: nginx\n---\n"+later)

			if _, err := Parse(path); err == nil || !strings.HasPrefix(err.Error(), "parse compose file: ") {
				t.Errorf("err = %v, want a parse compose file error", err)
			}
		})
	}
}

func TestReferencedFiles_FollowsLaterDocuments(t *testing.T) {
	path := write(t, "include: [a.yml]\n---\ninclude: [b.yml]\nservices:\n  web:\n    extends: {file: c.yml, service: web}\n")
	dir := filepath.Dir(path)
	for _, name := range []string{"a.yml", "b.yml", "c.yml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("services: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, _ := ReferencedFiles(path)

	slices.Sort(got)
	want := []string{filepath.Join(dir, "a.yml"), filepath.Join(dir, "b.yml"), filepath.Join(dir, "c.yml")}
	if !slices.Equal(got, want) {
		t.Errorf("referenced = %v, want %v", got, want)
	}
}

// compose resolves include: and extends: in each document, so a later one cannot drop a file.
func TestReferencedFiles_KeepsWhatALaterDocumentReplacesOrResets(t *testing.T) {
	const extendsA = "services:\n  web:\n    extends: {file: a.yml, service: web}\n"
	for name, tc := range map[string]struct {
		content string
		want    []string
	}{
		"extends replaced":     {extendsA + "---\nservices:\n  web:\n    extends: {file: b.yml, service: web}\n", []string{"a.yml", "b.yml"}},
		"extends reset":        {extendsA + "---\nservices:\n  web:\n    extends: !reset null\n", []string{"a.yml"}},
		"service reset":        {extendsA + "---\nservices:\n  web: !reset {}\n", []string{"a.yml"}},
		"include reset":        {"include: [a.yml]\n---\ninclude: !reset []\n", []string{"a.yml"}},
		"include overridden":   {"include: [a.yml]\n---\ninclude: !override [b.yml]\n", []string{"a.yml", "b.yml"}},
		"include env replaced": {"include: [{path: a.yml, env_file: b.yml}]\n---\ninclude: !override []\n", []string{"a.yml", "b.yml"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := write(t, tc.content)
			dir := filepath.Dir(path)
			for _, file := range []string{"a.yml", "b.yml"} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte("services: {}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var want []string
			for _, file := range tc.want {
				want = append(want, filepath.Join(dir, file))
			}

			got, _ := ReferencedFiles(path)

			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("referenced = %v, want %v", got, want)
			}
		})
	}
}

func TestFlatten_ReplacesAndMergesAsComposeDoes(t *testing.T) {
	for name, tc := range map[string]struct{ first, later, want string }{
		"command":          {"command: [a]", "command: [b]", "command: [b]"},
		"entrypoint":       {"entrypoint: [a]", "entrypoint: [b]", "entrypoint: [b]"},
		"healthcheck test": {"healthcheck: {test: [CMD, a], retries: 2}", "healthcheck: {test: [CMD, b]}", "healthcheck: {test: [CMD, b], retries: 2}"},
		"depends_on": {
			"depends_on: {x: {condition: service_healthy}}", "depends_on: [y]",
			"depends_on: {x: {condition: service_healthy}, y: {condition: service_started, required: true}}",
		},
		"labels":   {"labels: {a: \"1\"}", "labels: [b=2]", "labels: {a: \"1\", b: \"2\"}"},
		"networks": {"networks: [a]", "networks: {b: {}}", "networks: {a: null, b: {}}"},
		"env_file": {"env_file: a.env", "env_file: [b.env]", "env_file: [a.env, b.env]"},
	} {
		t.Run(name, func(t *testing.T) {
			document := func(field string) string { return "services:\n  web:\n    " + field + "\n" }

			flat, err := Flatten([]byte(document(tc.first) + "---\n" + document(tc.later)))
			if err != nil {
				t.Fatal(err)
			}

			var got, want any
			if err := yaml.Unmarshal(flat, &got); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal([]byte(document(tc.want)), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("merged = %v, want %v", got, want)
			}
		})
	}
}

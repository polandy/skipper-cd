package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

	got := ReferencedFiles(path)

	slices.Sort(got)
	want := []string{filepath.Join(dir, "a.yml"), filepath.Join(dir, "b.yml"), filepath.Join(dir, "c.yml")}
	if !slices.Equal(got, want) {
		t.Errorf("referenced = %v, want %v", got, want)
	}
}

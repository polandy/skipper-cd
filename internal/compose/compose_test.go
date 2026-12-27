package compose

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/regularfile"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "docker-compose.yml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write compose: %v", err)
	}
	return path
}

func TestParse_ReadsServiceFields(t *testing.T) {
	path := write(t, `services:
  web:
    image: nginx:1.25
    ports:
      - "8080:80"
    healthcheck:
      test: ["CMD", "true"]
  builder:
    build: .
    container_name: fixed
`)

	f, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(f.Services) != 2 {
		t.Fatalf("got %d services, want 2", len(f.Services))
	}

	web := f.Services["web"]
	if web.Image != "nginx:1.25" {
		t.Errorf("web.Image = %q", web.Image)
	}
	if !web.PublishesPorts() {
		t.Error("web should publish ports")
	}
	if !web.HasHealthcheck() {
		t.Error("web should have a healthcheck")
	}
	if web.HasContainerName() {
		t.Error("web should not pin a container_name")
	}

	builder := f.Services["builder"]
	if builder.Build == nil {
		t.Error("builder should have a build field")
	}
	if !builder.HasContainerName() {
		t.Error("builder should pin a container_name")
	}
	if builder.PublishesPorts() || builder.HasHealthcheck() {
		t.Error("builder publishes no ports and has no healthcheck")
	}
}

func TestParse_IgnoresUnknownFields(t *testing.T) {
	path := write(t, `version: "3"
networks:
  default: {}
services:
  app:
    image: busybox
    labels:
      - "traefik.enable=true"
`)

	f, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := f.Services["app"]; !ok || len(f.Services) != 1 {
		t.Errorf("services = %+v, want just app", f.Services)
	}
}

func TestParse_ErrorOnMissingFile(t *testing.T) {
	if _, err := Parse(filepath.Join(t.TempDir(), "missing.yml")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestParse_ErrorOnInvalidYAML(t *testing.T) {
	if _, err := Parse(write(t, "services: [broken")); err == nil || !strings.Contains(err.Error(), "parse compose file: yaml:") {
		t.Fatalf("err = %v, want it to contain %q", err, "parse compose file: yaml:")
	}
}

func TestParse_RejectsDevice(t *testing.T) {
	link := filepath.Join(t.TempDir(), FileName)
	if err := os.Symlink("/dev/zero", link); err != nil {
		t.Fatal(err)
	}

	if _, err := Parse(link); !errors.Is(err, regularfile.ErrNotRegular) {
		t.Fatalf("err = %v, want ErrNotRegular", err)
	}
}

func TestParse_RejectsFileOverLimit(t *testing.T) {
	path := write(t, "")
	if err := os.Truncate(path, MaxFileBytes+1); err != nil {
		t.Fatal(err)
	}

	if _, err := Parse(path); !errors.Is(err, regularfile.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestReadinessBudget_DerivesFromHealthcheckTiming(t *testing.T) {
	tests := []struct {
		name string
		hc   *Healthcheck
		want time.Duration
	}{
		{"nil healthcheck", nil, 0},
		{"docker defaults", &Healthcheck{}, 30*time.Second + 4*30*time.Second},
		{"nextcloud timing", &Healthcheck{StartPeriod: "60s", Interval: "2m", Timeout: "30s", Retries: "10"}, 60*time.Second + 11*2*time.Minute + 30*time.Second},
		{"unparsable falls back to the default", &Healthcheck{Interval: "soon", Timeout: "5s"}, 4*30*time.Second + 5*time.Second},
		{"interpolated retries falls back to the default", &Healthcheck{Retries: "${RETRIES:-5}"}, 30*time.Second + 4*30*time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.hc.ReadinessBudget(); got != tt.want {
				t.Errorf("ReadinessBudget() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestFile_ReadinessBudget_TakesTheLongestService(t *testing.T) {
	path := write(t, `services:
  db:
    image: postgres:17
    healthcheck:
      interval: 5s
      timeout: 5s
      retries: 2
  app:
    image: nextcloud:35
    healthcheck:
      start_period: 1m
      interval: 10s
  sidecar:
    image: busybox
`)
	f, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got, want := f.ReadinessBudget(), time.Minute+4*10*time.Second+30*time.Second; got != want {
		t.Errorf("ReadinessBudget() = %s, want %s", got, want)
	}
}

// Compose interpolates before reading a healthcheck, so an unreadable value must not fail the parse.
func TestParse_InterpolatedHealthcheckTimingStillParses(t *testing.T) {
	path := write(t, `services:
  app:
    image: nginx
    healthcheck:
      interval: ${INTERVAL:-10s}
      retries: ${RETRIES:-5}
`)
	f, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !f.Services["app"].HasHealthcheck() {
		t.Error("expected the healthcheck read")
	}
}

func TestReferencedFiles_FollowsIncludeAndExtendsTransitively(t *testing.T) {
	dir := t.TempDir()
	put := func(name, content string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	main := put("docker-compose.yml", `include:
  - shared.yml
  - path:
      - sub/db.yml
    env_file: db.env
  - ${OPTIONAL}/x.yml
  - missing.yml
services:
  web:
    image: nginx
    extends:
      file: base.yml
      service: app
  local:
    image: nginx
    extends: web
`)
	put("shared.yml", "include:\n  - deep.yml\nservices: {}\n")
	put("sub/db.yml", "services: {}\n")
	put("db.env", "A=1\n")
	put("base.yml", "services: {}\n")
	put("deep.yml", "include:\n  - docker-compose.yml\nservices: {}\n") // a cycle back to the root

	got, _ := ReferencedFiles(main)

	want := []string{"shared.yml", "sub/db.yml", "db.env", "base.yml", "deep.yml"}
	if len(got) != len(want) {
		t.Fatalf("ReferencedFiles = %v, want %v under %s", got, want, dir)
	}
	for _, w := range want {
		if !slices.Contains(got, filepath.Join(dir, w)) {
			t.Errorf("ReferencedFiles missing %s: %v", w, got)
		}
	}
}

func TestIncludedEnvFiles_ResolvesEachAgainstTheFileNamingIt(t *testing.T) {
	dir := t.TempDir()
	put := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("docker-compose.yml", "include:\n  - plain.yml\n  - path: sub/db.yml\n    env_file: [a.env, \"${X}.env\"]\n")
	put("plain.yml", "services: {}\n")
	put("sub/db.yml", "include:\n  - path: deep.yml\n    env_file: b.env\n")

	got := IncludedEnvFiles(filepath.Join(dir, "docker-compose.yml"))
	if want := []string{filepath.Join(dir, "a.env"), filepath.Join(dir, "sub/b.env")}; !slices.Equal(got, want) {
		t.Errorf("IncludedEnvFiles = %v, want %v", got, want)
	}
	if got := IncludedEnvFiles(filepath.Join(dir, "missing.yml")); len(got) != 0 {
		t.Errorf("IncludedEnvFiles of a missing file = %v, want none", got)
	}
}

func TestReferencedFiles_PlainComposeFileReferencesNothing(t *testing.T) {
	if got, _ := ReferencedFiles(write(t, "services:\n  web:\n    image: nginx\n")); len(got) != 0 {
		t.Errorf("ReferencedFiles = %v, want none", got)
	}
}

func TestReferencedFiles_UnreadableRootReferencesNothing(t *testing.T) {
	if got, _ := ReferencedFiles(filepath.Join(t.TempDir(), "nope.yml")); len(got) != 0 {
		t.Errorf("ReferencedFiles = %v, want none", got)
	}
}

func TestEnvNames_ReadsMapAndListWithoutValues(t *testing.T) {
	f, err := Parse(write(t, `services:
  map:
    environment:
      ZED: s3cr3t
      ABC:
      5: number
  list:
    environment:
      - ZED=a=b
      - ABC
      - ZED=again
      - =orphan
  none:
    image: nginx
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	for service, want := range map[string][]string{"map": {"5", "ABC", "ZED"}, "list": {"ABC", "ZED"}, "none": nil} {
		if got := f.Services[service].EnvNames(); !slices.Equal(got, want) {
			t.Errorf("EnvNames(%s) = %q, want %q", service, got, want)
		}
	}
}

func TestVolumeTargets_ReadsShortAndLongForm(t *testing.T) {
	f, err := Parse(write(t, `services:
  web:
    volumes:
      - ./data:/var/lib/data
      - cache:/var/cache:ro
      - /anonymous
      - ${MEDIA:-./media}:/media
      - ./other:${TARGET:-/in/container}:ro
      - type: bind
        source: ./conf
        target: /etc/app
      - type: tmpfs
      - cache:/var/cache
      - ""
  none:
    image: nginx
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []string{"${TARGET:-/in/container}", "/anonymous", "/etc/app", "/media", "/var/cache", "/var/lib/data"}
	if got := f.Services["web"].VolumeTargets(); !slices.Equal(got, want) {
		t.Errorf("VolumeTargets = %q, want %q", got, want)
	}
	if got := f.Services["none"].VolumeTargets(); got != nil {
		t.Errorf("VolumeTargets without volumes = %q, want none", got)
	}
}

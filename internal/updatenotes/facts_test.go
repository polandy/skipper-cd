package updatenotes

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/compose"
)

func composeFile(t *testing.T, content string) *compose.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), compose.FileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write compose: %v", err)
	}
	f, err := compose.Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

func TestFactsOf_NamesOnlyNeverValues(t *testing.T) {
	f := composeFile(t, `services:
  web:
    image: ghcr.io/x/app:1
    environment:
      - APP_TOKEN=s3cr3t-value-1
      - DATABASE_URL=postgres://user:pw@db/x
      - s3cr3t-value-1
    volumes:
      - ./s3cr3t-value-1:/data
`)

	got := FactsOf(f, "web", []string{"FILE_KEY", "OTHER=s3cr3t-value-1"})

	if want := []string{"APP_TOKEN", "DATABASE_URL", "FILE_KEY"}; !slices.Equal(got.EnvNames, want) {
		t.Errorf("EnvNames = %q, want %q", got.EnvNames, want)
	}
	all := fmt.Sprintf("%q %q", got, got.Names())
	for _, value := range []string{"s3cr3t-value-1", "postgres://user:pw@db/x"} {
		if strings.Contains(all, value) {
			t.Errorf("facts hold the value %q: %s", value, all)
		}
	}
}

func TestFactsOf_KeepsOnlyNamesThatFitTheRule(t *testing.T) {
	longEnv, longPath := strings.Repeat("A", 64), "/"+strings.Repeat("p", 127)
	f := composeFile(t, fmt.Sprintf(`services:
  web:
    environment: ["_OK", "1BAD", "BAD-NAME", "%s", "%sA"]
    volumes: ["%s", "%sp", "named:relative", "/with space", "v:/kept"]
`, longEnv, longEnv, longPath, longPath))

	got := FactsOf(f, "web", []string{"ALSO_OK", "_OK", "not ok", ""})

	if want := []string{longEnv, "ALSO_OK", "_OK"}; !slices.Equal(got.EnvNames, want) {
		t.Errorf("EnvNames = %q, want %q", got.EnvNames, want)
	}
	if want := []string{"/kept", longPath}; !slices.Equal(got.Volumes, want) {
		t.Errorf("Volumes = %q, want %q", got.Volumes, want)
	}
}

func TestFactsOf_VolumePathsLoseTheTrailingSlash(t *testing.T) {
	f := composeFile(t, `services:
  web:
    volumes: ["./a:/data/", "./b:/data", "./c:/config//", "./d:/"]
`)

	got := FactsOf(f, "web", nil)

	if want := []string{"/config", "/data"}; !slices.Equal(got.Volumes, want) {
		t.Errorf("Volumes = %q, want %q", got.Volumes, want)
	}
	if _, names := Scan("Check the /data folder.", got); !slices.Equal(names, []string{"/data"}) {
		t.Errorf("names = %q, want [/data]", names)
	}
}

func TestFactsOf_ImagesAreTheOtherServicesRepositories(t *testing.T) {
	f := composeFile(t, `services:
  web:
    image: ghcr.io/x/web:1
  db:
    image: docker.io/library/postgres:${PG_VERSION:-16}
  cache:
    image: ${REGISTRY}/tools/redis@sha256:abc
  cache2:
    image: ${REGISTRY}/tools/redis:7
  dynamic:
    image: ${IMAGE}
  builder:
    build: .
`)

	got := FactsOf(f, "web", nil)

	if want := []string{"docker.io/library/postgres", "tools/redis"}; !slices.Equal(got.Images, want) {
		t.Errorf("Images = %q, want %q", got.Images, want)
	}
	if want := []string{"postgres", "redis"}; !slices.Equal(got.Names(), want) {
		t.Errorf("Names = %q, want %q", got.Names(), want)
	}
	if got := FactsOf(nil, "web", []string{"KEY"}).Names(); !slices.Equal(got, []string{"KEY"}) {
		t.Errorf("Names without a compose file = %q, want [KEY]", got)
	}
}

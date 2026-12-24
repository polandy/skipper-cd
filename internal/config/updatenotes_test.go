package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
)

const modelNotes = `
update_notes:
  url: http://model-host:11434/
  model: gemma4:26b-mlx
`

func TestLoad_UpdateNotesDefaults(t *testing.T) {
	cfg := loadFromString(t, minimalConfig)
	if !cfg.UpdateNotesSources() {
		t.Error("UpdateNotesSources() = false, want true by default")
	}
	if url, model, ok := cfg.UpdateNotesModel(); ok || url != "" || model != "" {
		t.Errorf("UpdateNotesModel() = %q, %q, %v, want no model", url, model, ok)
	}
	if !cfg.UpdateNotesReadAhead() {
		t.Error(`UpdateNotesReadAhead() = false, want true ("major" by default)`)
	}
	if got := cfg.UpdateNotesTimeout(); got != 120*time.Second {
		t.Errorf("UpdateNotesTimeout() = %v, want 2m0s", got)
	}
}

func TestLoad_UpdateNotesExplicitValues(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+modelNotes+`
  sources: false
  read_ahead: "off"
  timeout_seconds: 600
`)
	if cfg.UpdateNotesSources() {
		t.Error("UpdateNotesSources() = true, want false")
	}
	if cfg.UpdateNotesReadAhead() {
		t.Error("UpdateNotesReadAhead() = true, want false")
	}
	if got := cfg.UpdateNotesTimeout(); got != 10*time.Minute {
		t.Errorf("UpdateNotesTimeout() = %v, want 10m0s", got)
	}
}

func TestUpdateNotes_ModelTrimsTrailingSlash(t *testing.T) {
	url, model, ok := loadFromString(t, minimalConfig+modelNotes).UpdateNotesModel()
	if !ok || url != "http://model-host:11434" || model != "gemma4:26b-mlx" {
		t.Errorf("UpdateNotesModel() = %q, %q, %v", url, model, ok)
	}
}

func TestUpdateNotes_SourcesFollowUpdateCheckOff(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+"update_check:\n  interval_seconds: 0\n")
	if cfg.UpdateNotesSources() {
		t.Error("UpdateNotesSources() = true, want false with the update check off")
	}
}

// assertLoadError compares the whole error text of a refused config.
func assertLoadError(t *testing.T, content, want string) {
	t.Helper()
	_, err := loadStringToConfig(t, minimalConfig+content)
	if err == nil {
		t.Fatalf("config loaded, want error %q", want)
	}
	if got := err.Error(); got != want {
		t.Errorf("error = %q\nwant    %q", got, want)
	}
}

func TestUpdateNotes_RefusedURL(t *testing.T) {
	for _, bad := range []string{"/", "model-host:11434", "ftp://model-host", "http://", "http://:11434", "/api", "http://model-host:11434?x=1", "http://model-host:11434#x"} {
		t.Run(bad, func(t *testing.T) {
			assertLoadError(t, "update_notes:\n  model: m\n  url: \""+bad+"\"\n",
				`update_notes.url: "`+bad+`" is not an absolute http(s) URL; set it to the address of an Ollama-compatible server, for example http://model-host:11434`)
		})
	}
}

func TestUpdateNotes_RefusesCredentialsInURL(t *testing.T) {
	// The password must never be echoed back, also when the value is no URL at all.
	for _, bad := range []string{"http://u:p@model-host:11434", "ftp://u:p@model-host", "u:p@model-host:11434", "http://u:p@model-host:bad",
		"http://admin:1234#secret@model-host", "http://admin:?secret@model-host", "http://admin:1234?secret@model-host"} {
		assertLoadError(t, "update_notes:\n  model: m\n  url: \""+bad+"\"\n", "update_notes.url: must not contain credentials")
	}
}

func TestUpdateNotes_URLAndModelNeedEachOther(t *testing.T) {
	assertLoadError(t, "update_notes:\n  url: http://model-host:11434\n",
		"update_notes.model: is empty; name the model the server at update_notes.url should use, for example gemma4:26b-mlx")
	assertLoadError(t, "update_notes:\n  model: m\n",
		"update_notes.url: is empty but update_notes.model is set; set the address or remove the model")
}

func TestUpdateNotes_RefusedReadAheadAndTimeout(t *testing.T) {
	assertLoadError(t, "update_notes:\n  read_ahead: all\n",
		`update_notes.read_ahead: "all" is not known; use "major" or "off"`)
	assertLoadError(t, "update_notes:\n  timeout_seconds: 9\n",
		"update_notes.timeout_seconds: must be between 10 and 600, got 9")
	assertLoadError(t, "update_notes:\n  timeout_seconds: 601\n",
		"update_notes.timeout_seconds: must be between 10 and 600, got 601")
}

func TestUpdateNotes_UnknownKeyRefused(t *testing.T) {
	_, err := loadStringToConfig(t, minimalConfig+"update_notes:\n  keep_alive: 1\n")
	if err == nil || !strings.Contains(err.Error(), "field keep_alive not found in type config.UpdateNotes") {
		t.Fatalf("error = %v, want the unknown key keep_alive refused", err)
	}
}

func TestReleaseNotesFor(t *testing.T) {
	cfg := loadFromString(t, minimalConfig)
	stacks := []config.Stack{
		{Name: "other", ReleaseNotes: map[string]string{"app": "https://github.com/o/other"}},
		{Name: "web", ReleaseNotes: map[string]string{"app": "https://github.com/o/web"}},
	}
	for _, tc := range []struct{ stack, service, want string }{
		{"web", "app", "https://github.com/o/web"},
		{"web", "db", ""},
		{"gone", "app", ""},
	} {
		if got := cfg.ReleaseNotesFor(stacks, tc.stack, tc.service); got != tc.want {
			t.Errorf("ReleaseNotesFor(%q, %q) = %q, want %q", tc.stack, tc.service, got, tc.want)
		}
	}
}

func releaseNotesStack(value string) string {
	return "stacks:\n  - name: web\n    release_notes:\n      app: \"" + value + "\"\n"
}

func TestReleaseNotes_AcceptedForms(t *testing.T) {
	for _, value := range []string{
		"https://github.com/owner/repo",
		"https://gitlab.com/o_w.n-er/re.po",
		"https://codeberg.org/owner/repo",
		"gitea+https://git.example.com:3000/owner/repo",
		"https://example.com/releases/{version}",
		"https://example.com/changelog?v={version}#notes",
		"https://github.com/owner/repo/releases/tag/{version}",
	} {
		t.Run(value, func(t *testing.T) {
			cfg := loadFromString(t, minimalConfig+releaseNotesStack(value))
			if got := cfg.ReleaseNotesFor(cfg.Stacks, "web", "app"); got != value {
				t.Errorf("ReleaseNotesFor = %q, want %q", got, value)
			}
		})
	}
}

func releaseNotesRefusal(value string) string {
	return `release_notes.app: "` + value + `" is not a source skipper can read; use https://github.com/owner/repo, https://gitlab.com/owner/repo, https://codeberg.org/owner/repo, gitea+https://host/owner/repo or an https page address that contains {version}`
}

func TestReleaseNotes_RefusedForms(t *testing.T) {
	for _, value := range []string{
		"",
		"http://github.com/owner/repo",
		"http://example.com/{version}",
		"https://example.com/owner/repo",
		"https://github.com/owner/repo/releases",
		"https://github.com/owner",
		"https://github.com/owner/repo/",
		"https://github.com/owner/repo?tab=releases",
		"https://github.com/owner/repo#readme",
		"https:///{version}",
		"gitea+http://git.example.com/owner/repo",
		"gitea+https:///owner/repo",
		"gitea+https://:3000/owner/repo",
		"gitea+https://git example.com/owner/repo",
		"gitea+https://git.example.com:abc/owner/repo",
		"gitea+https://git.example.com:/owner/repo",
		"gitea+https://git.example.com/owner",
		"gitea+https://git.example.com/owner/repo?x=1",
	} {
		t.Run(value, func(t *testing.T) {
			assertLoadError(t, releaseNotesStack(value), `stack "web": `+releaseNotesRefusal(value))
		})
	}
}

// A refused value with "@" may hold a password, so the error names the key and leaves the value out.
func TestReleaseNotes_RefusalNeverRepeatsUserInfo(t *testing.T) {
	const want = `stack "web": release_notes.app: a value with "@" that skipper cannot read is not repeated here, it may hold a password; use https://github.com/owner/repo, https://gitlab.com/owner/repo, https://codeberg.org/owner/repo, gitea+https://host/owner/repo or an https page address that contains {version}`
	for _, value := range []string{
		"https://user:token@github.com/owner/repo",
		"gitea+https://user:token@git.example.com/owner/repo",
		"https://user@example.com/{version}",
		"user:token@github.com/owner/repo",
	} {
		t.Run(value, func(t *testing.T) {
			assertLoadError(t, releaseNotesStack(value), want)
		})
	}
}

func TestReleaseNotes_AtSignInPagePathAccepted(t *testing.T) {
	const value = "https://example.com/@scope/pkg/{version}"
	cfg := loadFromString(t, minimalConfig+releaseNotesStack(value))
	if got := cfg.ReleaseNotesFor(cfg.Stacks, "web", "app"); got != value {
		t.Errorf("ReleaseNotesFor = %q, want %q", got, value)
	}
}

// Under discovery an address reaches the stack and stays out of its hash.
func TestReleaseNotes_DiscoveredStackKeepsItUnhashed(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "web", "docker-compose.yml"), []byte("services:\n  app:\n    image: nginx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	load := func(overrides []config.Stack) config.Stack {
		repo, stackErrs, err := config.LoadRepoStacks(base, overrides, "")
		if err != nil || len(stackErrs) != 0 || len(repo.Stacks) != 1 {
			t.Fatalf("LoadRepoStacks = %v, %v, %v", repo.Stacks, stackErrs, err)
		}
		return repo.Stacks[0]
	}
	plain := load(nil)
	noted := load([]config.Stack{{Name: "web", ReleaseNotes: map[string]string{"app": "https://github.com/o/r"}}})
	if noted.ReleaseNotes["app"] != "https://github.com/o/r" {
		t.Errorf("ReleaseNotes = %v", noted.ReleaseNotes)
	}
	if noted.ConfigHash != plain.ConfigHash {
		t.Error("release_notes changed ConfigHash")
	}
}

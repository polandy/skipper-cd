package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
)

func TestLoad_UpdateCheckDefaultsOn(t *testing.T) {
	cfg := loadFromString(t, minimalConfig)
	if got, want := cfg.UpdateCheckInterval(), 6*time.Hour; got != want {
		t.Errorf("UpdateCheckInterval() = %v, want %v (default on)", got, want)
	}
	if cfg.UpdateCheckNotify() {
		t.Error("UpdateCheckNotify() = true, want false by default (UI-only)")
	}
}

func TestLoad_UpdateCheckExplicitValues(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+`
update_check:
  interval_seconds: 3600
  notify: true
`)
	if got, want := cfg.UpdateCheckInterval(), time.Hour; got != want {
		t.Errorf("UpdateCheckInterval() = %v, want %v", got, want)
	}
	if !cfg.UpdateCheckNotify() {
		t.Error("UpdateCheckNotify() = false, want true")
	}
}

func TestLoad_UpdateCheckNotifyExplicitlyOff(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+`
update_check:
  notify: false
`)
	if cfg.UpdateCheckNotify() {
		t.Error("UpdateCheckNotify() = true, want false")
	}
}

func TestLoad_UpdateCheckZeroIntervalDisables(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+`
update_check:
  interval_seconds: 0
`)
	if got := cfg.UpdateCheckInterval(); got != 0 {
		t.Errorf("UpdateCheckInterval() = %v, want 0 (disabled)", got)
	}
}

func TestLoad_UpdateCheckRejectsNegativeInterval(t *testing.T) {
	_, err := loadStringToConfig(t, minimalConfig+`
update_check:
  interval_seconds: -1
`)
	if err == nil || !strings.Contains(err.Error(), "interval_seconds") {
		t.Fatalf("expected an interval_seconds error, got %v", err)
	}
}

func TestEffectiveUpdateCheck_PerStackOptOut(t *testing.T) {
	off := false
	cfg := loadFromString(t, minimalConfig)
	stacks := []config.Stack{
		{Name: "web"},
		{Name: "lagging", UpdateCheck: &config.StackUpdateCheck{Enabled: &off}},
	}
	if !cfg.EffectiveUpdateCheck(stacks, "web") {
		t.Error("a stack without an override must be checked")
	}
	if cfg.EffectiveUpdateCheck(stacks, "lagging") {
		t.Error("update_check: false must opt the stack out")
	}
	if !cfg.EffectiveUpdateCheck(stacks, "unknown") {
		t.Error("an unknown stack falls back to the default (checked)")
	}
}

func TestLoadRepoStacks_CarriesUpdateCheckOverride(t *testing.T) {
	// A dropped field here would silently re-enable the check for an opted-out stack.
	repoDir := t.TempDir()
	stacksDir := filepath.Join(repoDir, "stacks")
	if err := os.MkdirAll(filepath.Join(stacksDir, "lagging"), 0o755); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  app:\n    image: nginx:1.25\n"
	if err := os.WriteFile(filepath.Join(stacksDir, "lagging", "docker-compose.yml"), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}

	off := false
	repo, stackErrs, err := config.LoadRepoStacks(stacksDir, []config.Stack{{Name: "lagging", UpdateCheck: &config.StackUpdateCheck{Enabled: &off}}}, "")
	if err != nil || len(stackErrs) != 0 {
		t.Fatalf("LoadRepoStacks: err=%v stackErrs=%v", err, stackErrs)
	}
	cfg := loadFromString(t, minimalConfig)
	if cfg.EffectiveUpdateCheck(repo.Stacks, "lagging") {
		t.Error("update_check: false was lost in the discovery merge")
	}
}

func TestLoad_StackUpdateCheckIgnore(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+`
stacks:
  - name: web
    update_check:
      ignore:
        app: ["1.0.0"]
  - name: off
    update_check: false
`)
	if !cfg.EffectiveUpdateCheck(cfg.Stacks, "web") {
		t.Error("the mapping form must leave the check on")
	}
	if cfg.EffectiveUpdateCheck(cfg.Stacks, "off") {
		t.Error("update_check: false must still opt the stack out")
	}
	tags := []string{"0.11.2", "1.0.0"}
	for _, tt := range []struct {
		stack, service string
		want           []string
	}{
		{"web", "app", []string{"0.11.2"}},
		{"web", "db", tags},
		{"off", "app", tags},
		{"unknown", "app", tags},
	} {
		if got := cfg.UpdateCandidates(cfg.Stacks, tt.stack, tt.service, tags); !slices.Equal(got, tt.want) {
			t.Errorf("UpdateCandidates(%s/%s) = %v, want %v", tt.stack, tt.service, got, tt.want)
		}
	}
}

func TestLoad_StackUpdateCheckRejectsOtherForms(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"unknown key", "{ignored: {app: [\"1.0.0\"]}}", `update_check: unknown key "ignored"; use ignore`},
		{"not a boolean", "sometimes", `update_check must be true, false or a mapping with ignore, got "sometimes"`},
		{"a list", "[app]", `update_check must be true, false or a mapping with ignore, got a list`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := loadStringErr(t, minimalConfig+"\nstacks:\n  - name: web\n    update_check: "+tt.value+"\n")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestLoad_StackUpdateCheckKeepsYAML11Booleans(t *testing.T) {
	for value, want := range map[string]bool{"yes": true, "on": true, "no": false, "off": false} {
		cfg := loadFromString(t, minimalConfig+"\nstacks:\n  - name: web\n    update_check: "+value+"\n")
		if got := cfg.EffectiveUpdateCheck(cfg.Stacks, "web"); got != want {
			t.Errorf("update_check: %s = %v, want %v", value, got, want)
		}
	}
}

func TestUpdateHiddenBy(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+`
stacks:
  - name: web
    update_check:
      ignore:
        app: ["1.0.0"]
`)
	for _, tt := range []struct{ stack, service, tag, rule string }{
		{"web", "app", "1.0.0", "ignore"},
		{"web", "app", "0.11.2", ""},
		{"web", "db", "1.0.0", ""},
		{"unknown", "app", "1.0.0", ""},
	} {
		if rule, limit := cfg.UpdateHiddenBy(cfg.Stacks, tt.stack, tt.service, tt.tag); rule != tt.rule || limit != "" {
			t.Errorf("UpdateHiddenBy(%s/%s, %s) = %q, %q, want %q and no limit", tt.stack, tt.service, tt.tag, rule, limit, tt.rule)
		}
	}
}

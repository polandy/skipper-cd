package config_test

import (
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
)

func TestLoad_DeviationCheckDefaultsToOnAndNotifying(t *testing.T) {
	for name, section := range map[string]string{"absent": "", "empty": "\ndeviation_check: {}\n"} {
		t.Run(name, func(t *testing.T) {
			cfg := loadFromString(t, minimalConfig+section)
			dc := cfg.DeviationCheck
			if dc.Enabled == nil || !*dc.Enabled || dc.Notify == nil || !*dc.Notify {
				t.Errorf("deviation_check = %+v, want enabled and notify true", dc)
			}
			if !cfg.DeviationCheckEnabled() || !cfg.DeviationNotify() {
				t.Error("want the check and its notification on by default")
			}
		})
	}
}

func TestLoad_DeviationCheckCanBeSwitchedOff(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+"\ndeviation_check:\n  enabled: false\n  notify: false\n")

	if cfg.DeviationCheckEnabled() || cfg.DeviationNotify() {
		t.Errorf("deviation_check = %+v, want both off", cfg.DeviationCheck)
	}
	if cfg.DeviationCheckFor(config.Stack{Name: "web"}) {
		t.Error("a stack must not be checked while the check is off")
	}
}

func TestLoad_DeviationCheckPerStackKey(t *testing.T) {
	cfg := loadFromString(t, minimalConfig+`
stack_discovery: false
stacks:
  - name: web
    project_directory: /srv/web
    deviation_check: false
  - name: db
    project_directory: /srv/db
`)
	web, _ := cfg.StackByName("web")
	db, _ := cfg.StackByName("db")

	if cfg.DeviationCheckFor(web) {
		t.Error("web switched the check off under a global true")
	}
	if !cfg.DeviationCheckFor(db) {
		t.Error("db inherits the global true")
	}
}

func TestLoad_DeviationCheckRejectsAnUnknownKey(t *testing.T) {
	_, err := loadStringToConfig(t, minimalConfig+"\ndeviation_check:\n  interval: 5\n")

	if err == nil || !strings.Contains(err.Error(), "field interval not found in type config.DeviationCheck") {
		t.Fatalf("err = %v, want the decoder naming the unknown key", err)
	}
}

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/git"
)

// Exit codes of `skipper -validate`.
const (
	validateOK      = 0
	validateInvalid = 1
)

// report buffers the validation output so it is written in one go, never half.
type report struct {
	lines []string
}

func (r *report) linef(format string, args ...any) {
	r.lines = append(r.lines, fmt.Sprintf(format, args...))
}

func (r *report) String() string {
	if len(r.lines) == 0 {
		return ""
	}
	return strings.Join(r.lines, "\n") + "\n"
}

// validateConfigFile checks the config, and the stack set when the clone exists, and returns the exit code.
func validateConfigFile(path string, out io.Writer) int {
	var r report
	code := checkConfigFile(path, &r)
	if _, err := io.WriteString(out, r.String()); err != nil {
		return validateInvalid
	}
	return code
}

// checkConfigFile performs the validation, appending its findings to r.
func checkConfigFile(path string, r *report) int {
	cfg, err := config.Load(path)
	if err != nil {
		r.linef("config invalid: %v", err)
		return validateInvalid
	}

	for _, w := range cfg.Warnings {
		r.linef("warning: %s", w)
	}

	r.linef("config OK: %s", path)
	r.linef("  repo:            %s (branch %s)", git.RedactURL(cfg.RepoURL), cfg.Branch)
	// Usually derived, so this is the only place to catch a wrong guess.
	if web := cfg.EffectiveRepoWebURL(); web != "" {
		r.linef("  commit links:    %s/commit/<sha>", web)
	} else {
		r.linef("  commit links:    none — no forge URL derivable from repo_url; set repo_web_url to link commit SHAs")
	}
	r.linef("  stacks_base_dir: %s", cfg.StacksBaseDir)
	r.linef("  stack_discovery: %t", cfg.StackDiscovery)

	if !cfg.StackDiscovery {
		r.linef("  stacks:          %d listed in the host config", len(cfg.Stacks))
		return validateOK
	}

	r.linef("  overrides:       %d stack entries in the host config", len(cfg.Stacks))
	if _, err := os.Stat(cfg.StacksBaseDir); err != nil {
		r.linef("  stacks:          not checked — no repo clone at %s yet; discovery runs on the first sync", cfg.StacksBaseDir)
		return validateOK
	}

	repoStacks, stackErrs, err := config.LoadRepoStacks(cfg.StacksBaseDir, cfg.Stacks, cfg.ProjectDirectoryBase)
	if err != nil {
		r.linef("stack discovery failed: %v", err)
		return validateInvalid
	}
	discovered := fmt.Sprintf("  stacks:          %d discovered", len(repoStacks.Stacks))
	if len(repoStacks.Disabled) > 0 {
		discovered += fmt.Sprintf(", %d disabled", len(repoStacks.Disabled))
	}
	r.linef("%s", discovered)
	for _, s := range repoStacks.Stacks {
		r.linef("    - %s", s.Name)
	}

	// Discovery keeps a running stack whose files are refused; what is validated here is about to be deployed.
	for _, s := range repoStacks.Stacks {
		if err := deploy.ComposeRefusal(s, filepath.Join(cfg.StacksBaseDir, s.Name)); err != nil {
			stackErrs = append(stackErrs, config.StackError{Stack: s.Name, Err: err})
		}
	}

	if len(stackErrs) > 0 {
		for _, se := range stackErrs {
			r.linef("stack invalid: %v", se)
		}
		return validateInvalid
	}
	return validateOK
}

package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// validateHostPaths checks vars_file and project_directory_base/_sync.
func (c *Config) validateHostPaths() error {
	// A host path, so a typo fails here rather than every deploy from the first sync.
	if c.VarsFile != "" {
		f, err := os.Open(c.VarsFile)
		if err != nil {
			return fmt.Errorf("vars_file: %w — check the path and that skipper-cd can read it, or remove vars_file if it's no longer needed", err)
		}
		f.Close()
	}
	// A relative base would resolve against skipper's cwd: a silently wrong --project-directory.
	if c.ProjectDirectoryBase != "" && !filepath.IsAbs(c.ProjectDirectoryBase) {
		return fmt.Errorf("project_directory_base %q must be an absolute path (start it with \"/\")", c.ProjectDirectoryBase)
	}
	// Ignoring the key would let the operator believe stale mounts are kept current (ADR-0060).
	if c.ProjectDirectorySync && c.ProjectDirectoryBase == "" {
		return fmt.Errorf("project_directory_sync: true needs project_directory_base — set it to the checkout holding the stacks' project directories, or drop project_directory_sync")
	}
	return nil
}

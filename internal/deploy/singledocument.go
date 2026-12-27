package deploy

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

// ErrSeveralDocuments marks a compose file that must not be deployed as a new version.
var ErrSeveralDocuments = errors.New("holds more than one YAML document")

// ComposeRefusal says why the stack in dir must not be deployed as a new version, nil when it may.
func ComposeRefusal(stack config.Stack, dir string) error {
	override, err := loadedOverride(stack, dir)
	if err != nil {
		return err
	}
	composePath := filepath.Join(dir, compose.FileName)
	envFiles := compose.IncludedEnvFiles(composePath)
	if override != "" {
		envFiles = append(envFiles, compose.IncludedEnvFiles(override)...)
	}
	for _, path := range append([]string{composePath}, referencedComposeFiles(composePath, override)...) {
		if slices.Contains(envFiles, path) {
			continue
		}
		data, err := regularfile.ReadFile(path, maxHashedFileBytes, regularfile.FollowLinks)
		if err != nil {
			continue // hashing and compose report an unreadable file
		}
		if compose.HoldsSeveralDocuments(data) {
			return fmt.Errorf("%s: %w; skipper reads only the first, put everything into one document", path, ErrSeveralDocuments)
		}
	}
	return nil
}

package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/regularfile"
	"gopkg.in/yaml.v3"
)

const unreadableOverride = "a compose override could not be read"

// overrideHiddenImage says why an override a deploy auto-loads, now or at base, can move an image; "" when neither can (ADR-0074).
func (d *Deployer) overrideHiddenImage(ctx context.Context, run stackRun, base string) string {
	if run.projectDir != "" {
		return "" // a deploy passes -f, so compose loads no override
	}
	current, err := currentOverride(filepath.Dir(run.composePath))
	if err != nil {
		slog.Debug("could not look for a compose override", "stack", run.stack.Name, "err", err)
		return unreadableOverride
	}
	if reason := hiddenImageInOverride(current); reason != "" || d.commitReader == nil || base == "" {
		return reason
	}
	previous, cleanup, err := d.overrideAtCommit(ctx, run, base)
	if err != nil {
		slog.Debug("could not read the previous compose override", "stack", run.stack.Name, "commit", base, "err", err)
		return unreadableOverride
	}
	defer cleanup()
	return hiddenImageInOverride(previous)
}

// currentOverride returns the override in dir that compose loads, "" for none.
func currentOverride(dir string) (string, error) {
	for _, path := range overridePaths(dir) {
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return "", nil
}

// hiddenImageInOverride says why the override at path can move an image, or ""; "" for no path.
func hiddenImageInOverride(path string) string {
	if path == "" {
		return ""
	}
	var file struct {
		Include  []any     `yaml:"include"`
		Services yaml.Node `yaml:"services"`
	}
	var services map[string]yaml.Node
	data, err := regularfile.ReadFile(path, compose.MaxFileBytes, regularfile.FollowLinks)
	if err == nil {
		err = yaml.Unmarshal(data, &file)
	}
	if err == nil && replacesContent(file.Services) {
		return fmt.Sprintf("a compose override uses %s on services", file.Services.Tag)
	}
	if err == nil && !file.Services.IsZero() {
		err = file.Services.Decode(&services)
	}
	if err != nil {
		slog.Debug("could not read a compose override", "file", path, "err", err)
		return unreadableOverride
	}
	if len(file.Include) > 0 {
		return "a compose override uses include:"
	}
	for _, name := range slices.Sorted(maps.Keys(services)) {
		if reason := hiddenImageInService(name, services[name]); reason != "" {
			return reason
		}
	}
	return ""
}

func hiddenImageInService(name string, node yaml.Node) string {
	if replacesContent(node) {
		return fmt.Sprintf("a compose override uses %s on %s", node.Tag, name)
	}
	var keys map[string]any
	if err := node.Decode(&keys); err != nil {
		return unreadableOverride
	}
	for _, rule := range []struct{ key, reason string }{
		{"build", "a compose override builds %s"},
		{"extends", "a compose override uses extends: for %s"},
		{"image", "a compose override sets %s's image"},
	} {
		if _, set := keys[rule.key]; set {
			return fmt.Sprintf(rule.reason, name)
		}
	}
	return ""
}

// replacesContent reports compose's tags that drop what the compose file declared, its image included.
func replacesContent(node yaml.Node) bool { return node.Tag == "!reset" || node.Tag == "!override" }

// Unpinned images cannot be rolled back meaningfully and hide a moved tag; advisory only, warned once per finding.

package deploy

import (
	"log/slog"
	"path/filepath"
	"sort"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
)

const digestMarker = "@sha256:"

const unpinnedWarningMessage = "image reference not pinned to a digest: a rollback cannot restore the previous image and a moved tag goes undetected — pin it as image: name:tag@sha256:…"

// unpinnedImages returns registry-pulled services without a digest; built images and references with a variable are excluded.
func (cf *composeFile) unpinnedImages() serviceImageByName {
	unpinned := make(serviceImageByName)
	for _, name := range cf.pullableServices() {
		image := cf.Services[name].Image
		if !strings.Contains(image, digestMarker) && !strings.Contains(image, "$") {
			unpinned[name] = image
		}
	}
	return unpinned
}

// describe renders sorted "service=image" pairs, so an unchanged finding reads identically.
func (images serviceImageByName) describe() string {
	pairs := make([]string, 0, len(images))
	for name, image := range images {
		pairs = append(pairs, name+"="+image)
	}
	sort.Strings(pairs)
	return strings.Join(pairs, ", ")
}

// warnUnpinnedImages logs unpinned references once per distinct set, and once when fully pinned.
func (d *Deployer) warnUnpinnedImages(stacks []config.Stack, stacksBaseDir string) {
	current := make(map[string]bool, len(stacks))
	for _, stack := range stacks {
		cf, err := parseComposeFile(filepath.Join(stacksBaseDir, stack.Name, compose.FileName))
		if err != nil {
			continue
		}
		unpinned := cf.unpinnedImages()
		if len(unpinned) == 0 {
			if d.unpinnedImages.clear(stack.Name) {
				slog.Info("image references now pinned to a digest", "stack", stack.Name)
			}
			continue
		}
		current[stack.Name] = true
		if d.unpinnedImages.record(stack.Name, unpinned.describe()) {
			slog.Warn(unpinnedWarningMessage, "stack", stack.Name, "images", unpinned.describe())
		}
	}
	d.unpinnedImages.forgetOthers(current)
}

package health

import (
	"path/filepath"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
)

// StackRefs maps each stack to the compose identity the deploy path uses.
func StackRefs(cfg *config.Config, stacks []config.Stack) []StackRef {
	refs := make([]StackRef, 0, len(stacks))
	for _, s := range stacks {
		refs = append(refs, StackRef{
			Name:        s.Name,
			ComposePath: filepath.Join(cfg.StacksBaseDir, s.Name, compose.FileName),
			ProjectDir:  s.ProjectDirectory,
			OnDemand:    s.OnDemandContainers,
		})
	}
	return refs
}

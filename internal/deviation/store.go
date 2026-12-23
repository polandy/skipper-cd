package deviation

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/fsatomic"
)

type storeFile struct {
	Stacks map[string]Deviation `yaml:"stacks"`
}

// Load reads the published deviations; a missing or broken file is a fresh start, a missing one silently.
func Load(path string) map[string]Deviation {
	var f storeFile
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Deviation{}
	}
	if err == nil {
		err = yaml.Unmarshal(data, &f)
	}
	if err != nil {
		slog.Warn("could not load deviation state, starting empty", "path", path, "err", err)
		return map[string]Deviation{}
	}
	if f.Stacks == nil {
		return map[string]Deviation{}
	}
	return f.Stacks
}

// Save writes the published deviations atomically.
func Save(path string, m map[string]Deviation) error {
	data, err := yaml.Marshal(storeFile{Stacks: m})
	if err != nil {
		return err
	}
	return fsatomic.WriteFile(path, data, fsatomic.PrivateFileMode)
}

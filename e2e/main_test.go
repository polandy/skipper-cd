//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// skipperBin and mcpBin are the binaries TestMain builds once for the package.
var skipperBin, mcpBin string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

// run is TestMain's body so the deferred temp-dir removal runs on every exit path.
func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "skipper-e2e-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: create temp bin dir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(dir)

	skipperBin = filepath.Join(dir, "skipper")
	mcpBin = filepath.Join(dir, "skipper-mcp")
	for bin, pkg := range map[string]string{skipperBin: "./cmd/skipper", mcpBin: "./cmd/skipper-mcp"} {
		build := exec.Command("go", "build", "-o", bin, pkg)
		build.Dir = repoRoot()
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: build %s failed: %v\n%s", pkg, err, out)
			return 1
		}
	}
	return m.Run()
}

// repoRoot derives the root from this file's location, independent of the working directory.
func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("e2e: cannot determine caller for repoRoot")
	}
	return filepath.Dir(filepath.Dir(file))
}

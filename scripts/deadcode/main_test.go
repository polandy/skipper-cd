package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// check runs the real command path over a throwaway module; it needs only the go tool.
func check(t *testing.T, allow string, files map[string]string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module ex\n\ngo 1.26\n"
	files["allow"] = allow
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	err := run(dir, filepath.Join(dir, "allow"), &out)
	return strings.ReplaceAll(out.String(), dir+string(filepath.Separator), ""), err
}

func TestRun_FailsOnWhatOnlyTestsUse(t *testing.T) {
	out, err := check(t, "", map[string]string{
		"main.go": "package main\n\nimport \"ex/lib\"\n\nfunc main() { lib.Used() }\n",
		"lib/lib.go": "package lib\n\n" +
			"func Used() {}\n\n" +
			"func Orphan() { helper() }\n\n" +
			"func helper() {}\n",
		"lib/lib_test.go": "package lib\n\nimport \"testing\"\n\nfunc TestOrphan(t *testing.T) { Orphan() }\n",
	})
	if !errors.Is(err, errDeadCode) {
		t.Fatalf("err = %v, want errDeadCode", err)
	}
	want := "lib/lib.go:5: ex/lib.Orphan is not reachable from any main or init\n" +
		"lib/lib.go:7: ex/lib.helper is not reachable from any main or init\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestRun_KeepsWhatProductionReaches(t *testing.T) {
	out, err := check(t, "", map[string]string{"main.go": `package main

import "fmt"

type kind int

const (
	first kind = iota
	second
)

type box[T any] struct{ v T }

func (b box[T]) get() T { return b.v }

type shown struct{}

func (shown) String() string { return fromString }

const fromString = "s"

var table = map[kind]func(){first: viaTable}

var _ fmt.Stringer = shown{}

func viaTable() {}

func fromInit() {}

func init() { fromInit() }

func main() {
	table[second]()
	fmt.Println(shown{}, box[int]{}.get())
}
`})
	if err != nil || out != "" {
		t.Fatalf("out = %q, err = %v, want a clean run", out, err)
	}
}

func TestRun_FailsOnAnUnusedMethodAndType(t *testing.T) {
	out, _ := check(t, "", map[string]string{"main.go": `package main

type used struct{}

func (*used) lost() {}

type lost struct{}

func (lost) String() string { return "" }

func main() { _ = used{} }
`})
	want := "main.go:5: ex.used.lost is not reachable from any main or init\n" +
		"main.go:7: ex.lost is not reachable from any main or init\n" +
		"main.go:9: ex.lost.String is not reachable from any main or init\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestRun_ABlankAssertionKeepsNothingAlive(t *testing.T) {
	out, _ := check(t, "", map[string]string{"main.go": `package main

import "fmt"

type lost struct{}

func (*lost) String() string { return "" }

var _ fmt.Stringer = (*lost)(nil)

func register() int { return 0 }

var _ = register()

func main() {}
`})
	want := "main.go:5: ex.lost is not reachable from any main or init\n" +
		"main.go:7: ex.lost.String is not reachable from any main or init\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestRun_AllowFile(t *testing.T) {
	source := func() map[string]string {
		return map[string]string{
			"main.go":    "package main\n\nfunc main() {}\n\nfunc later() {}\n",
			"lib/lib.go": "package lib\n\nfunc A() {}\n\nfunc B() {}\n",
		}
	}
	t.Run("a symbol and a whole package are kept", func(t *testing.T) {
		out, err := check(t, "# note\n\nex.later soon\nex/lib soon\n", source())
		if err != nil || out != "" {
			t.Fatalf("out = %q, err = %v, want a clean run", out, err)
		}
	})
	t.Run("a line that keeps nothing fails", func(t *testing.T) {
		out, err := check(t, "ex.later soon\nex/lib soon\nex.main old\n", source())
		if !errors.Is(err, errDeadCode) || !strings.HasSuffix(out, `allow: "ex.main" is not dead; remove its line`+"\n") {
			t.Fatalf("out = %q, err = %v", out, err)
		}
	})
	t.Run("a line without a reason fails", func(t *testing.T) {
		_, err := check(t, "ex.later\n", source())
		if err == nil || !strings.HasSuffix(err.Error(), "\"ex.later\" has no reason; write `ex.later <why it stays>`") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestRun_FailsWithoutGoPackages(t *testing.T) {
	_, err := check(t, "", map[string]string{})
	if err == nil || !strings.HasPrefix(err.Error(), "no Go package of a module under ") {
		t.Fatalf("err = %v, want the no-package error", err)
	}
}

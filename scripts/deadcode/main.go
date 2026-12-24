// Command deadcode fails on a declaration that only tests, or nothing, still use.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

var errDeadCode = errors.New("dead code: delete it, or list it with a reason in the allow file")

func main() {
	allow := flag.String("allow", "scripts/deadcode.allow", "file of `package[.symbol] reason` lines that are kept on purpose")
	flag.Parse()
	if err := run(".", *allow, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "deadcode:", err)
		os.Exit(1)
	}
}

// run reports the dead declarations of the module in dir to out.
func run(dir, allowFile string, out io.Writer) error {
	allowed, err := readAllow(allowFile)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	units, err := load(dir, fset)
	if err != nil {
		return err
	}
	findings := 0
	hit := map[string]bool{}
	for _, obj := range unreachable(units) {
		name := symbol(obj)
		if _, ok := allowed[name]; ok {
			hit[name] = true
			continue
		}
		if _, ok := allowed[obj.Pkg().Path()]; ok {
			hit[obj.Pkg().Path()] = true
			continue
		}
		pos := fset.Position(obj.Pos())
		rel, err := filepath.Rel(absolute(dir), pos.Filename)
		if err != nil {
			rel = pos.Filename
		}
		_, _ = fmt.Fprintf(out, "%s:%d: %s is not reachable from any main or init\n", rel, pos.Line, name)
		findings++
	}
	for _, name := range slices.Sorted(maps.Keys(allowed)) {
		if hit[name] {
			continue
		}
		_, _ = fmt.Fprintf(out, "%s: %q is not dead; remove its line\n", allowFile, name)
		findings++
	}
	if findings > 0 {
		return errDeadCode
	}
	return nil
}

func absolute(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	return abs
}

// symbol is the allow-file spelling: path.Name or path.Type.Method.
func symbol(obj types.Object) string {
	name := obj.Name()
	if recv := receiver(obj); recv != nil {
		name = recv.Name() + "." + name
	}
	return obj.Pkg().Path() + "." + name
}

func readAllow(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	allowed := map[string]string{}
	s := bufio.NewScanner(bytes.NewReader(data))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, reason, _ := strings.Cut(line, " ")
		if strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("%s: %q has no reason; write `%s <why it stays>`", path, name, name)
		}
		allowed[name] = reason
	}
	return allowed, s.Err()
}

type listed struct {
	ImportPath string
	Dir        string
	Export     string
	GoFiles    []string
	ImportMap  map[string]string
	Module     *struct{ Main bool }
}

// load type-checks the module's packages from source and everything else from export data.
func load(dir string, fset *token.FileSet) ([]unit, error) {
	cmd := exec.Command("go", "list", "-deps", "-export", "-json=ImportPath,Dir,Export,GoFiles,ImportMap,Module", "./...")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, stderr.String())
	}

	exports := map[string]string{}
	var own []listed
	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var p listed
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("go list output: %w", err)
		}
		exports[p.ImportPath] = p.Export
		// npm trees ship stray .go files (see GO_PKGS in the Makefile).
		if p.Module != nil && p.Module.Main && !strings.Contains(p.ImportPath, "/node_modules/") {
			own = append(own, p)
		}
	}
	if len(own) == 0 {
		return nil, fmt.Errorf("no Go package of a module under %q", dir)
	}

	gc := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })
	checked := map[string]*types.Package{}
	var units []unit
	for _, p := range own { // go list -deps orders dependencies first
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, 0)
			if err != nil {
				return nil, err
			}
			files = append(files, f)
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
		conf := types.Config{Importer: importFunc(func(path string) (*types.Package, error) {
			if mapped, ok := p.ImportMap[path]; ok {
				path = mapped
			}
			if pkg, ok := checked[path]; ok {
				return pkg, nil
			}
			return gc.Import(path)
		})}
		pkg, err := conf.Check(p.ImportPath, fset, files, info)
		if err != nil {
			return nil, fmt.Errorf("type check %s: %w", p.ImportPath, err)
		}
		checked[p.ImportPath] = pkg
		units = append(units, unit{pkg: pkg, info: info, files: files})
	}
	return units, nil
}

type importFunc func(string) (*types.Package, error)

func (f importFunc) Import(path string) (*types.Package, error) { return f(path) }

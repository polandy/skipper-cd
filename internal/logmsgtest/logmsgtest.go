// Package logmsgtest lists the messages the Go code logs, for tests of tables keyed on message text.
package logmsgtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// msgArg maps a logging method name to the position of its message argument.
var msgArg = map[string]int{
	"Debug": 0, "Info": 0, "Warn": 0, "Error": 0, "Log": 2,
	"DebugContext": 1, "InfoContext": 1, "WarnContext": 1, "ErrorContext": 1,
}

// Logged returns every literal or constant message passed to a log call in the non-test Go files under dirs.
func Logged(t testing.TB, dirs ...string) map[string]bool {
	t.Helper()
	var files []*ast.File
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			files = append(files, f)
			return err
		})
		if err != nil {
			t.Fatalf("parse %s: %v", dir, err)
		}
	}

	consts := map[string]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok && len(spec.Names) == len(spec.Values) {
				for i, name := range spec.Names {
					if s, ok := literal(spec.Values[i]); ok {
						consts[name.Name] = s
					}
				}
			}
			return true
		})
	}

	logged := map[string]bool{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			i, ok := msgArg[sel.Sel.Name]
			if !ok || len(call.Args) <= i {
				return true
			}
			switch arg := call.Args[i].(type) {
			case *ast.Ident:
				logged[consts[arg.Name]] = true
			case *ast.SelectorExpr:
				logged[consts[arg.Sel.Name]] = true
			default:
				if s, ok := literal(arg); ok {
					logged[s] = true
				}
			}
			return true
		})
	}
	delete(logged, "")
	return logged
}

func literal(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

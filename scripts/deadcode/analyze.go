package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// unit is one type-checked package without its test files.
type unit struct {
	pkg   *types.Package
	info  *types.Info
	files []*ast.File
}

// graph links every package-level declaration to the objects its source names.
type graph struct {
	edges map[types.Object][]types.Object
	roots []types.Object
}

// unreachable returns the declarations no main or init leads to, in source order.
func unreachable(units []unit) []types.Object {
	g := &graph{edges: map[types.Object][]types.Object{}}
	for _, u := range units {
		for _, f := range u.files {
			for _, d := range f.Decls {
				g.add(u, d)
			}
		}
	}
	live := g.walk(interfaceMethods(units))

	var dead []types.Object
	for obj := range g.edges {
		if !live[obj] && obj.Name() != "_" {
			dead = append(dead, obj)
		}
	}
	slices.SortFunc(dead, func(a, b types.Object) int { return int(a.Pos() - b.Pos()) })
	return dead
}

func (g *graph) add(u unit, decl ast.Decl) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		obj := u.info.Defs[d.Name]
		if d.Recv == nil && (d.Name.Name == "init" || d.Name.Name == "main" && u.pkg.Name() == "main") {
			g.roots = append(g.roots, used(u, d)...)
			return
		}
		g.edges[obj] = used(u, d)
	case *ast.GenDecl:
		var constType []types.Object // an iota group repeats the last written type
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				g.edges[u.info.Defs[s.Name]] = used(u, s)
			case *ast.ValueSpec:
				refs := used(u, s)
				if d.Tok == token.CONST {
					if s.Type != nil || len(s.Values) > 0 {
						constType = refs
					}
					refs = append(refs, constType...)
				}
				for _, name := range s.Names {
					if name.Name == "_" {
						if calls(u, s) { // a bare compile-time assertion keeps nothing alive
							g.roots = append(g.roots, refs...)
						}
						continue
					}
					g.edges[u.info.Defs[name]] = refs
				}
			}
		}
	}
}

// calls reports whether initialising the spec runs code; a conversion does not.
func calls(u unit, spec *ast.ValueSpec) bool {
	found := false
	for _, v := range spec.Values {
		ast.Inspect(v, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok && !u.info.Types[c.Fun].IsType() {
				found = true
			}
			return !found
		})
	}
	return found
}

func used(u unit, node ast.Node) []types.Object {
	var out []types.Object
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if obj := u.info.Uses[id]; obj != nil {
				out = append(out, origin(obj))
			}
		}
		return true
	})
	return out
}

// origin maps a use of an instantiated generic back to its declaration.
func origin(obj types.Object) types.Object {
	switch o := obj.(type) {
	case *types.Func:
		return o.Origin()
	case *types.Var:
		return o.Origin()
	}
	return obj
}

// walk marks what the roots reach; a method some interface names lives with its type.
func (g *graph) walk(dynamic map[string]bool) map[types.Object]bool {
	implicit := map[types.Object][]types.Object{}
	for obj := range g.edges {
		if recv := receiver(obj); recv != nil && dynamic[obj.Name()] {
			implicit[recv] = append(implicit[recv], obj)
		}
	}
	live := map[types.Object]bool{}
	queue := slices.Clone(g.roots)
	for len(queue) > 0 {
		obj := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if live[obj] {
			continue
		}
		live[obj] = true
		queue = append(queue, g.edges[obj]...)
		queue = append(queue, implicit[obj]...)
	}
	return live
}

// receiver returns the type a method is declared on, nil for anything else.
func receiver(obj types.Object) types.Object {
	f, ok := obj.(*types.Func)
	if !ok || f.Signature().Recv() == nil {
		return nil
	}
	t := f.Signature().Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj()
	}
	return nil
}

// interfaceMethods names every method of any interface the program can see.
func interfaceMethods(units []unit) map[string]bool {
	names := map[string]bool{"Error": true, "Unwrap": true, "Is": true, "As": true} // errors asserts these anonymously
	add := func(t types.Type) {
		if i, ok := t.Underlying().(*types.Interface); ok {
			for m := range i.Methods() {
				names[m.Name()] = true
			}
		}
	}
	seen := map[*types.Package]bool{}
	var visit func(*types.Package)
	visit = func(p *types.Package) {
		if seen[p] {
			return
		}
		seen[p] = true
		for _, name := range p.Scope().Names() {
			if tn, ok := p.Scope().Lookup(name).(*types.TypeName); ok {
				add(tn.Type())
			}
		}
		for _, imp := range p.Imports() {
			visit(imp)
		}
	}
	for _, u := range units {
		visit(u.pkg)
		for _, tv := range u.info.Types { // interfaces written inline
			add(tv.Type)
		}
	}
	return names
}

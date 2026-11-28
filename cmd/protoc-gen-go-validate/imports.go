package main

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
)

// Templates can emit nested collection rules that are not visible to the
// top-level import tracker. Resolve imports from the rendered selectors.
func normalizeImports(body []byte, pkg string) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "generated.go", "package "+pkg+"\n"+string(body), parser.ParseComments)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	imports := map[string]string{}
	var decls []ast.Decl
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			decls = append(decls, d)
			continue
		}
		for _, spec := range g.Specs {
			s := spec.(*ast.ImportSpec)
			p, _ := strconv.Unquote(s.Path.Value)
			name := path.Base(p)
			alias := ""
			if s.Name != nil {
				name, alias = s.Name.Name, s.Name.Name
			}
			if used[name] || name == "_" || name == "." {
				imports[p] = alias
				delete(used, name)
			}
		}
	}
	for _, p := range []string{"bytes", "errors", "fmt", "net", "net/mail", "net/url", "regexp", "sort", "strings", "time", "unicode/utf8"} {
		if used[path.Base(p)] {
			imports[p] = ""
		}
	}
	paths := make([]string, 0, len(imports))
	for p := range imports {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	g := &ast.GenDecl{Tok: token.IMPORT, Lparen: 1}
	for _, p := range paths {
		s := &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(p)}}
		if imports[p] != "" {
			s.Name = ast.NewIdent(imports[p])
		}
		g.Specs = append(g.Specs, s)
	}
	f.Decls = decls
	if len(g.Specs) > 0 {
		f.Decls = append([]ast.Decl{g}, decls...)
	}
	var out bytes.Buffer
	if err := format.Node(&out, fset, f); err != nil {
		return nil, err
	}
	data := out.Bytes()
	return data[bytes.IndexByte(data, '\n')+1:], nil
}

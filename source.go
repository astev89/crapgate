package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
)

// unit is one scored function: a declared function or method, or a function
// literal. Each closure is scored on its own, named as the compiler names it
// (Outer.func1, Outer.func1.1), and its decisions do not count toward the
// function that contains it. A blank func _ is never compiled, so it is skipped.
type unit struct {
	File       string `json:"file"`
	Package    string `json:"package"`
	Name       string `json:"name"`
	Key        string `json:"key,omitempty"`
	Line       int    `json:"line"`
	EndLine    int    `json:"endLine"`
	Complexity int    `json:"complexity"`
	start, end token.Position
	hasBody    bool
	conditions int
}

// sourceFile is a file in scope: its import-path name in a cover profile and its units.
type sourceFile struct {
	path        string
	profileName string
	lines       int
	units       []*unit
	ignored     []sourceRange
}

// sourceRange is a span that is not scored but where gobco can record
// conditions: a package-level initializer, or a func _ body.
type sourceRange struct{ start, end token.Position }

// scope is what crapgate measures, plus the files the build left out, so a
// profile made with other build tags can be recognised.
type scope struct {
	files    []*sourceFile
	excluded map[string]bool
	loaded   map[string]bool
	matches  func(pkgPath string) bool
}

func loadScope(patterns, buildFlags []string) (*scope, error) {
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedFiles | packages.NeedModule, BuildFlags: buildFlags}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("list packages: %w", err)
	}
	s := &scope{excluded: map[string]bool{}, loaded: map[string]bool{}, matches: patternMatcher(patterns, pkgs)}
	var problems []string
	for _, pkg := range pkgs {
		s.loaded[pkg.PkgPath] = true
		for _, e := range pkg.Errors {
			problems = append(problems, e.Error())
		}
		for _, path := range pkg.IgnoredFiles {
			s.excluded[pkg.PkgPath+"/"+filepath.Base(path)] = true
		}
		for _, path := range pkg.GoFiles {
			f, err := parseSource(pkg.PkgPath, path)
			if err != nil {
				problems = append(problems, err.Error())
				continue
			}
			if f != nil {
				s.files = append(s.files, f)
			}
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("cannot measure every package:\n  %s", strings.Join(problems, "\n  "))
	}
	return s, nil
}

// parseSource returns nil for generated files, which are not scored. A //line
// directive renames positions in the cover profile, so such a file is refused.
func parseSource(pkgPath, path string) (*sourceFile, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	if ast.IsGenerated(f) {
		return nil, nil
	}
	if hasLineDirective(f) {
		return nil, fmt.Errorf("%s: has a //line directive, which moves its coverage to another file name", path)
	}
	sf := &sourceFile{path: path, profileName: pkgPath + "/" + filepath.Base(path), lines: fset.File(f.Pos()).LineCount()}
	b := builder{fset: fset, file: sf, pkg: pkgPath}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name.Name == "_" {
				sf.ignored = append(sf.ignored, sourceRange{fset.Position(d.Pos()), fset.Position(d.End())})
				continue
			}
			b.add(funcName(d), d, d.Body, "func")
		case *ast.GenDecl:
			b.variables(d)
		}
	}
	markKeys(sf.units)
	return sf, nil
}

func hasLineDirective(f *ast.File) bool {
	for _, group := range f.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//line ") || strings.HasPrefix(c.Text, "/*line ") {
				return true
			}
		}
	}
	return false
}

type builder struct {
	fset *token.FileSet
	file *sourceFile
	pkg  string
}

// add records node as a unit and then each function literal directly inside
// it. Literals in a declared function are owner.func1, owner.func2; deeper
// ones are owner.func1.1, as the compiler names them.
func (b builder) add(name string, node ast.Node, body *ast.BlockStmt, nested string) {
	start, end := b.fset.Position(node.Pos()), b.fset.Position(node.End())
	u := &unit{
		File: b.file.path, Package: b.pkg, Name: name,
		Line: start.Line, EndLine: end.Line,
		Complexity: complexity(body),
		start:      start, end: end,
		hasBody:    body != nil && len(body.List) > 0,
		conditions: conditions(body),
	}
	b.file.units = append(b.file.units, u)
	if body != nil {
		b.literals(name, nested, body)
	}
}

// literals adds the function literals directly inside n, numbered in source order.
func (b builder) literals(owner, prefix string, n ast.Node) {
	count := 0
	ast.Inspect(n, func(node ast.Node) bool {
		lit, ok := node.(*ast.FuncLit)
		if !ok {
			return true
		}
		count++
		b.add(fmt.Sprintf("%s.%s%d", owner, prefix, count), lit, lit.Body, "")
		return false
	})
}

// variables adds the function literals in package-level variable initializers.
func (b builder) variables(d *ast.GenDecl) {
	for _, spec := range d.Specs {
		if ts, ok := spec.(*ast.TypeSpec); ok {
			b.literals(ts.Name.Name, "func", ts.Type)
			continue
		}
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		owner := func(i int) string {
			if i < len(vs.Names) {
				return vs.Names[i].Name
			}
			return "glob"
		}
		if vs.Type != nil {
			b.literals(owner(0), "func", vs.Type)
		}
		for i, value := range vs.Values {
			b.file.ignored = append(b.file.ignored, sourceRange{b.fset.Position(value.Pos()), b.fset.Position(value.End())})
			b.literals(owner(i), "func", value)
		}
	}
}

func funcName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	return receiverName(d.Recv.List[0].Type) + "." + d.Name.Name
}

func receiverName(t ast.Expr) string {
	switch t := t.(type) {
	case *ast.StarExpr:
		return receiverName(t.X)
	case *ast.ParenExpr:
		return receiverName(t.X)
	case *ast.IndexExpr:
		return receiverName(t.X)
	case *ast.IndexListExpr:
		return receiverName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return "?"
}

// complexity applies gocyclo's rules (1 + if, for, range, non-default case and
// comm clauses, && and ||) to one body, stopping at nested function literals.
func complexity(body *ast.BlockStmt) int {
	n := 1
	walkBody(body, func(node ast.Node) {
		switch x := node.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			n++
		case *ast.CaseClause:
			if x.List != nil {
				n++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				n++
			}
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				n++
			}
		}
	})
	return n
}

// conditions counts the if, for and case conditions gobco instruments in one body.
func conditions(body *ast.BlockStmt) int {
	n := 0
	walkBody(body, func(node ast.Node) {
		switch x := node.(type) {
		case *ast.IfStmt:
			n++
		case *ast.ForStmt:
			if x.Cond != nil {
				n++
			}
		case *ast.CaseClause:
			n += len(x.List)
		}
	})
	return n
}

func walkBody(body *ast.BlockStmt, visit func(ast.Node)) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		if node != nil {
			visit(node)
		}
		return true
	})
}

// markKeys gives every unit a baseline key unless its name can repeat in the
// package (init and _, and their closures), so an exemption cannot pass to an
// unrelated function.
func markKeys(units []*unit) {
	for _, u := range units {
		root := strings.SplitN(u.Name, ".", 2)[0]
		if root != "init" && root != "_" {
			u.Key = u.Package + "." + u.Name
		}
	}
}

// patternMatcher reports whether an import path falls under the requested
// patterns, so a profiled package that this build omits entirely (all of its
// files need other build tags) can be told apart from one outside the scope.
func patternMatcher(patterns []string, pkgs []*packages.Package) func(string) bool {
	modPath, modDir := "", ""
	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Main {
			modPath, modDir = pkg.Module.Path, pkg.Module.Dir
			break
		}
	}
	wd, _ := os.Getwd()
	var bases []string
	var trees []bool
	for _, p := range patterns {
		tree := strings.HasSuffix(p, "/...") || p == "..."
		p = strings.TrimSuffix(strings.TrimSuffix(p, "/..."), "...")
		if p == "" || strings.HasPrefix(p, ".") {
			if modDir == "" {
				continue
			}
			rel, err := filepath.Rel(modDir, filepath.Join(wd, p))
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			p = path.Join(modPath, filepath.ToSlash(rel))
		}
		bases, trees = append(bases, p), append(trees, tree)
	}
	return func(pkgPath string) bool {
		for i, base := range bases {
			if pkgPath == base || (trees[i] && strings.HasPrefix(pkgPath, base+"/")) {
				return true
			}
		}
		return false
	}
}

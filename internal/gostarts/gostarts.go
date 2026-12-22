// Package gostarts finds the places where Go code starts a program other than through the Factory's starter
// (`command`), which keeps the new program from opening a console window (owner, 2026-12-11).
//
// The rule is type-aware: it loads a module's non-test packages with their types once for each of Windows, Linux and
// Mac (cgo off, so the Mac files that need cgo are not loaded), so every system's files are checked, and resolves
// each identifier by its object: an alias, a dot import and a function value are the object they name. It refuses any
// reference, not only a call, to a program start, a construction of exec.Cmd, a plain assignment to the process
// attributes, and a DETACHED_PROCESS flag however the constant is written. Flags built at run time, third-party
// modules and scripts are outside it.
package gostarts

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// Systems are the GOOS values each root is loaded for.
var Systems = []string{"windows", "linux", "darwin"}

// ErrNoPackages is returned when the root holds no package at all (not even one with only test files).
var ErrNoPackages = errors.New("no Go package under the root")

// Finding is one refused form at a place. File is relative to the root, with forward slashes; Code names the form
// (what an Allow entry names); Message says what was found.
type Finding struct {
	File    string
	Line    int
	Code    string
	Message string
}

// Allow exempts one form in one file: File is relative to the root with forward slashes, Form is a Finding's Code.
type Allow struct{ File, Form string }

// ParseAllow reads "FILE:FORM" (the form is after the last colon).
func ParseAllow(s string) (Allow, error) {
	i := strings.LastIndex(s, ":")
	if i <= 0 || i == len(s)-1 {
		return Allow{}, fmt.Errorf("allow %q: want FILE:FORM", s)
	}
	return Allow{File: strings.TrimSpace(s[:i]), Form: strings.TrimSpace(s[i+1:])}, nil
}

// The forms. A Code is the package's last element and the name, as it reads in source.
const (
	CodeCmd           = "exec.Cmd"
	CodeSysProcAttr   = "exec.Cmd.SysProcAttr="
	CodeCreationFlags = "syscall.SysProcAttr.CreationFlags="
	CodeDetached      = "DETACHED_PROCESS"
)

// starts are the refused functions, by package path.
var starts = map[string][]string{
	"os/exec":                  {"Command", "CommandContext"},
	"os":                       {"StartProcess"},
	"syscall":                  {"StartProcess", "ForkExec", "Exec", "CreateProcess"},
	"golang.org/x/sys/unix":    {"Exec", "ForkExec"},
	"golang.org/x/sys/windows": {"CreateProcess", "ShellExecute"},
}

const detachedBit = 0x8

// Check loads the packages under root for each system and returns what it refuses, sorted, minus the allowed forms.
// Packages of the starter's import path are not checked: they are where the starts are. A package that does not load
// or type-check, for any system, is an error, never a clean result.
func Check(root, starter string, allow []Allow) ([]Finding, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	type result struct {
		findings []Finding
		err      error
	}
	results := make([]result, len(Systems))
	var wg sync.WaitGroup
	for i, goos := range Systems {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i].findings, results[i].err = checkSystem(root, goos, starter)
		}()
	}
	wg.Wait()
	type key struct {
		file, code string
		line       int
	}
	seen := map[key]bool{}
	var out []Finding
	for i, r := range results {
		if r.err != nil {
			return nil, fmt.Errorf("GOOS=%s: %w", Systems[i], r.err)
		}
		for _, f := range r.findings {
			if k := (key{f.File, f.Code, f.Line}); !seen[k] && !allowed(allow, f) {
				seen[k] = true
				out = append(out, f)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Code < b.Code
	})
	return out, nil
}

func allowed(allow []Allow, f Finding) bool {
	for _, a := range allow {
		if a.File == f.File && a.Form == f.Code {
			return true
		}
	}
	return false
}

func checkSystem(root, goos, starter string) ([]Finding, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo,
		Dir:   root,
		Env:   append(os.Environ(), envFor(goos)...),
		Tests: false,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, err
	}
	if len(pkgs) == 0 {
		return nil, ErrNoPackages
	}
	var problems []string
	for _, p := range pkgs {
		for _, e := range p.Errors {
			problems = append(problems, e.Error())
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("packages do not load: %s", strings.Join(problems, "; "))
	}
	var out []Finding
	for _, p := range pkgs {
		if p.PkgPath == starter {
			continue
		}
		c := &checker{pkg: p, root: root}
		for _, file := range p.Syntax {
			c.file(file)
		}
		c.uses()
		out = append(out, c.found...)
	}
	return out, nil
}

// envFor is the process environment for the load: the real one, then the system and cgo off.
func envFor(goos string) []string {
	return []string{"GOOS=" + goos, "CGO_ENABLED=0"}
}

type checker struct {
	pkg   *packages.Package
	root  string
	found []Finding
}

func (c *checker) add(pos token.Pos, code, format string, args ...any) {
	p := c.pkg.Fset.Position(pos)
	rel, err := filepath.Rel(c.root, p.Filename)
	if err != nil {
		rel = p.Filename
	}
	c.found = append(c.found, Finding{File: filepath.ToSlash(rel), Line: p.Line, Code: code, Message: fmt.Sprintf(format, args...)})
}

// uses refuses every reference to a start function, by the object each identifier resolves to.
func (c *checker) uses() {
	for id, obj := range c.pkg.TypesInfo.Uses {
		fn, ok := obj.(*types.Func)
		if !ok || fn.Pkg() == nil || fn.Type().(*types.Signature).Recv() != nil {
			continue
		}
		for _, name := range starts[fn.Pkg().Path()] {
			if fn.Name() == name {
				code := path(fn.Pkg()) + "." + name
				c.add(id.Pos(), code, "reference to %s.%s", fn.Pkg().Path(), name)
			}
		}
	}
	for id, obj := range c.pkg.TypesInfo.Defs {
		if v, ok := obj.(*types.Var); ok && isCmd(v.Type()) {
			c.add(id.Pos(), CodeCmd, "exec.Cmd value %s declared without a pointer", v.Name())
		}
	}
}

func path(p *types.Package) string {
	n := p.Path()
	return n[strings.LastIndex(n, "/")+1:]
}

func (c *checker) file(f *ast.File) {
	info := c.pkg.TypesInfo
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if isCmd(info.TypeOf(n)) {
				c.add(n.Pos(), CodeCmd, "exec.Cmd constructed as a literal")
			}
			c.flagsInLiteral(n)
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && len(n.Args) == 1 {
				if _, builtin := info.Uses[id].(*types.Builtin); builtin && id.Name == "new" && isCmd(info.TypeOf(n.Args[0])) {
					c.add(n.Pos(), CodeCmd, "exec.Cmd constructed with new")
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				c.assignment(n, lhs, i)
			}
		}
		return true
	})
}

// assignment refuses `=` to SysProcAttr or CreationFlags, and a DETACHED_PROCESS value on the right of any
// assignment to CreationFlags.
func (c *checker) assignment(n *ast.AssignStmt, lhs ast.Expr, i int) {
	sel, ok := lhs.(*ast.SelectorExpr)
	if !ok {
		return
	}
	field, ok := c.pkg.TypesInfo.Uses[sel.Sel].(*types.Var)
	if !ok || !field.IsField() || field.Pkg() == nil {
		return
	}
	switch {
	case field.Pkg().Path() == "os/exec" && field.Name() == "SysProcAttr":
		if n.Tok == token.ASSIGN {
			c.add(sel.Sel.Pos(), CodeSysProcAttr, "SysProcAttr assigned with =")
		}
	case field.Pkg().Path() == "syscall" && field.Name() == "CreationFlags":
		if n.Tok == token.ASSIGN {
			c.add(sel.Sel.Pos(), CodeCreationFlags, "CreationFlags assigned with =")
		}
		if len(n.Rhs) == len(n.Lhs) {
			c.detached(n.Rhs[i])
		} else if len(n.Rhs) == 1 {
			c.detached(n.Rhs[0])
		}
	}
}

// flagsInLiteral looks for DETACHED_PROCESS in a CreationFlags key of a literal.
func (c *checker) flagsInLiteral(lit *ast.CompositeLit) {
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if f, ok := c.pkg.TypesInfo.Uses[key].(*types.Var); ok && f.IsField() && f.Pkg() != nil && f.Pkg().Path() == "syscall" && f.Name() == "CreationFlags" {
			c.detached(kv.Value)
		}
	}
}

// detached refuses each constant part of e whose value has the DETACHED_PROCESS bit.
func (c *checker) detached(e ast.Expr) {
	if tv, ok := c.pkg.TypesInfo.Types[e]; ok && tv.Value != nil {
		if v, exact := constant.Uint64Val(constant.ToInt(tv.Value)); exact && v&detachedBit != 0 {
			c.add(e.Pos(), CodeDetached, "constant %#x has the DETACHED_PROCESS bit", v)
		}
		return
	}
	ast.Inspect(e, func(n ast.Node) bool {
		if sub, ok := n.(ast.Expr); ok && sub != e {
			if tv, ok := c.pkg.TypesInfo.Types[sub]; ok && tv.Value != nil {
				c.detached(sub)
				return false
			}
		}
		return true
	})
}

// isCmd is true for the type os/exec.Cmd itself, not a pointer to it.
func isCmd(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	o := named.Obj()
	return o.Pkg() != nil && o.Pkg().Path() == "os/exec" && o.Name() == "Cmd"
}

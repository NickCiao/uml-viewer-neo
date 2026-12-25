// Package golang scans Go modules. Packages and imports come from `go list`,
// so build constraints and the module path are whatever the toolchain says.
// Functions, their line ranges and cyclomatic complexity come from go/parser,
// and so do the types of each package and how they stand to each other.
package golang

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
)

type listed struct {
	ImportPath     string
	Dir            string
	Name           string
	GoFiles        []string
	CgoFiles       []string
	InvalidGoFiles []string
	Imports        []string
	Module         *struct{ Path, Dir string }
	Error          *struct{ Err string }
}

// refused is the files of the package that `go list` would not take, so
// they are in neither list of its files: one whose //go:build line it
// cannot read, or that it cannot read as far as the imports. A test file is
// none of the package's code, and a file it took all the same is read as
// the others are.
func (p listed) refused() []string {
	var out []string
	for _, name := range p.InvalidGoFiles {
		if !strings.HasSuffix(name, "_test.go") && !slices.Contains(p.GoFiles, name) && !slices.Contains(p.CgoFiles, name) {
			out = append(out, name)
		}
	}
	return out
}

// files is the files the package's code is in, in name order: those `go
// list` took and those it refused.
func (p listed) files() []string {
	out := slices.Concat(p.GoFiles, p.CgoFiles, p.refused())
	sort.Strings(out)
	return out
}

// complaint is what `go list` says is wrong with the file named name, when
// the file is the one its complaint about the package is about.
func (p listed) complaint(name string) string {
	if p.Error == nil {
		return ""
	}
	said, about := strings.CutPrefix(p.Error.Err, name+": ")
	if !about {
		return ""
	}
	return said
}

// Scan reports the packages, imports and functions of the Go module at root.
func Scan(root string) (facts.Scan, error) {
	if _, err := exec.LookPath("go"); err != nil {
		return facts.Scan{}, &facts.MissingToolError{Tool: "go"}
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return facts.Scan{}, err
	}
	pkgs, err := goList(root)
	if err != nil {
		return facts.Scan{}, err
	}
	// what mutmut copies of a repo with Python in it may have Go beside it, and is none of the repo's
	pkgs = slices.DeleteFunc(pkgs, func(p listed) bool {
		rel, err := filepath.Rel(root, p.Dir)
		return err == nil && lang.UnderMutmutWork(root, rel)
	})
	prefix := modulePath(pkgs)
	requires := readRequires(filepath.Join(root, "go.mod"))

	fset := token.NewFileSet()
	parsed := parseAll(root, fset, pkgs)
	types := parsed.typeFacts(fset)
	scan := facts.Scan{Lang: "go", Prefix: scannedPath(pkgs, root), Modules: []facts.Module{}}
	for _, p := range pkgs {
		if len(p.files()) == 0 {
			continue
		}
		rel, _ := filepath.Rel(root, p.Dir)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			rel = ""
		}
		t := types[p.ImportPath]
		scan.Modules = append(scan.Modules, facts.Module{
			ID:        p.ImportPath,
			Path:      rel,
			Name:      packageName(p),
			Dir:       rel,
			Imports:   imports(p.Imports, prefix, requires, t.kinds),
			Functions: functions(fset, p.Name, parsed[p.ImportPath]),
			Types:     t.types,
			FuncUses:  t.funcUses,
			Unread:    parsed[p.ImportPath].unread,
		})
	}
	return scan, nil
}

// packageName is the name the package's files give it. When none of them
// can be read as far as its package clause, it goes by its folder's name.
func packageName(p listed) string {
	if p.Name == "" {
		return path.Base(p.ImportPath)
	}
	return p.Name
}

// parseAll reads the syntax of every package's files, once.
func parseAll(root string, fset *token.FileSet, pkgs []listed) project {
	names := map[string]string{}
	for _, p := range pkgs {
		names[p.ImportPath] = p.Name
	}
	out := project{}
	for _, p := range pkgs {
		if len(p.files()) > 0 {
			out[p.ImportPath] = parse(root, fset, p, names)
		}
	}
	return out
}

// parse reads a package's files in name order. A file that does not parse
// is left out and noted as unread: what the parser made of it up to the
// mistake is not to be trusted with what comes after. So is a file `go
// list` refused, whatever the parser makes of it: the package is built
// without it.
func parse(root string, fset *token.FileSet, p listed, names map[string]string) *pkg {
	out := &pkg{path: p.ImportPath}
	refused := p.refused()
	for _, name := range p.files() {
		full := filepath.Join(p.Dir, name)
		rel, _ := filepath.Rel(root, full)
		syntax, err := read(fset, full)
		if err == nil && slices.Contains(refused, name) {
			err = errors.New(cmp.Or(p.complaint(name), "the go tool does not take it for a file of the package"))
		}
		if err != nil {
			out.unread = append(out.unread, unread(filepath.ToSlash(rel), err))
			continue
		}
		f := &file{syntax: syntax, rel: filepath.ToSlash(rel), imports: map[string]string{}}
		for _, spec := range syntax.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if name := importName(spec, path, names); name != "" {
				f.imports[name] = path
			}
		}
		out.files = append(out.files, f)
	}
	out.gather()
	return out
}

// read parses the file at full. A mistake in it is told as a mistake, with
// the line of the file it is on: a //line comment, as generated code has,
// would have the parser count its lines from somewhere else.
func read(fset *token.FileSet, full string) (*ast.File, error) {
	src, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	syntax, err := parser.ParseFile(fset, full, src, parser.SkipObjectResolution)
	var wrong scanner.ErrorList
	if errors.As(err, &wrong) && len(wrong) > 0 {
		upTo := min(wrong[0].Pos.Offset, len(src))
		return nil, mistake{line: 1 + bytes.Count(src[:upTo], []byte("\n")), why: wrong[0].Msg}
	}
	return syntax, err
}

// mistake is the first thing the parser says is wrong with a file.
type mistake struct {
	line int
	why  string
}

func (m mistake) Error() string { return m.why }

// unread is a file that is not read as code, with what is wrong with it
// and the line that is on, where there is one. A file that could not be
// opened says why without its path, which the file's name already gives.
func unread(file string, err error) facts.Unread {
	var wrong mistake
	var opening *fs.PathError
	switch {
	case errors.As(err, &wrong):
		return facts.Unread{File: file, Line: wrong.line, Why: wrong.why}
	case errors.As(err, &opening):
		return facts.Unread{File: file, Why: opening.Err.Error()}
	}
	return facts.Unread{File: file, Why: err.Error()}
}

func goList(root string) ([]listed, error) {
	cmd := exec.Command("go", "list", "-e", "-json", "./...")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	var pkgs []listed
	for dec.More() {
		var p listed
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

func modulePath(pkgs []listed) string {
	for _, p := range pkgs {
		if p.Module != nil && p.Module.Path != "" {
			return p.Module.Path
		}
	}
	return ""
}

// scannedPath is the import path of the folder at root, which a coverage
// profile's file names are made relative to. It is the module's path, with
// the way down from go.mod added when root is a folder inside the module.
func scannedPath(pkgs []listed, root string) string {
	for _, p := range pkgs {
		if p.Module == nil || p.Module.Path == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		rel, err := filepath.Rel(p.Module.Dir, root)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return p.Module.Path
		}
		return p.Module.Path + "/" + filepath.ToSlash(rel)
	}
	return ""
}

// readRequires lists the module paths in go.mod's require directives,
// longest first, so an import resolves to its most specific module.
func readRequires(gomod string) []string {
	f, err := os.Open(gomod)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	inBlock := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := withoutComment(sc.Text())
		switch line {
		case "require (":
			inBlock = true
		case ")":
			inBlock = false
		default:
			if mod := requiredModule(line, inBlock); mod != "" {
				out = append(out, mod)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func withoutComment(line string) string {
	if i := strings.Index(line, "//"); i >= 0 {
		line = line[:i]
	}
	return strings.TrimSpace(line)
}

// requiredModule is the module a go.mod line requires: any line inside a
// require block, or the one after "require " on a single-line directive.
func requiredModule(line string, inBlock bool) string {
	fields := strings.Fields(line)
	if inBlock {
		if len(fields) == 0 {
			return ""
		}
		return fields[0]
	}
	if strings.HasPrefix(line, "require ") && len(fields) >= 2 && fields[1] != "(" {
		return fields[1]
	}
	return ""
}

func under(path, prefix string) bool {
	return prefix != "" && (path == prefix || strings.HasPrefix(path, prefix+"/"))
}

func isStd(path string) bool {
	first := path
	if i := strings.Index(path, "/"); i >= 0 {
		first = path[:i]
	}
	return !strings.Contains(first, ".")
}

// imports sorts a package's imports into the project's, the standard
// library's and other modules'. kinds says which project imports are more
// than an import: a type here implements or embeds an interface from there.
func imports(paths []string, prefix string, requires []string, kinds map[string]string) []facts.Import {
	out := []facts.Import{}
	for _, path := range paths {
		switch {
		case path == "C" || path == "unsafe":
			continue
		case under(path, prefix):
			out = append(out, facts.Import{To: path, Project: true, Kind: kinds[path]})
		case isStd(path):
			out = append(out, facts.Import{To: path, Std: true, Module: path})
		default:
			mod := path
			for _, r := range requires {
				if under(path, r) {
					mod = r
					break
				}
			}
			out = append(out, facts.Import{To: path, Module: mod})
		}
	}
	return out
}

// functions lists a package's functions with a body, file by file.
func functions(fset *token.FileSet, name string, p *pkg) []facts.Function {
	out := []facts.Function{}
	for _, f := range p.files {
		for _, d := range f.syntax.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			out = append(out, facts.Function{
				Name:     funcName(fd),
				File:     f.rel,
				Start:    fset.Position(fd.Pos()).Line,
				End:      fset.Position(fd.End()).Line,
				CC:       complexity(fd),
				Exported: exported(name, fd),
			})
		}
	}
	return out
}

func funcName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	return recvType(fd.Recv.List[0].Type) + "." + fd.Name.Name
}

// exported is whether code outside the package can call fd by name: its
// name is exported and, for a method, so is its receiver's type. Nothing in
// a main package is, since a main package cannot be imported.
func exported(pkg string, fd *ast.FuncDecl) bool {
	switch {
	case pkg == "main" || !fd.Name.IsExported():
		return false
	case fd.Recv == nil || len(fd.Recv.List) == 0:
		return true
	}
	return ast.IsExported(recvType(fd.Recv.List[0].Type))
}

func recvType(e ast.Expr) string {
	if id, ok := bare(e).(*ast.Ident); ok {
		return id.Name
	}
	return "?"
}

// complexity counts decision points the way gocyclo does: 1 for the function,
// plus each if, loop, non-default case, and short-circuit operator.
func complexity(fd *ast.FuncDecl) int {
	n := 1
	ast.Inspect(fd, func(node ast.Node) bool {
		switch t := node.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			n++
		case *ast.CaseClause:
			if t.List != nil {
				n++
			}
		case *ast.CommClause:
			if t.Comm != nil {
				n++
			}
		case *ast.BinaryExpr:
			if t.Op == token.LAND || t.Op == token.LOR {
				n++
			}
		}
		return true
	})
	return n
}

package golang

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"

	"uml-viewer-neo/internal/facts"
)

// A package's types are read from its syntax alone. Nothing is type-checked,
// so a scan needs no build and survives code that does not compile; the
// price is that a type is known by how it is spelled, with package names
// resolved through each file's imports, and not by what an alias or a dot
// import would make of it.

// file is one parsed source file: where it is from the scanned root, and
// the path of each import by the name the file knows it by.
type file struct {
	syntax  *ast.File
	rel     string
	imports map[string]string
}

// decl is a function or method, with the file it is declared in.
type decl struct {
	fn *ast.FuncDecl
	in *file
}

// goType is a type declared at the top level of a package. asked is what
// it asks for as an interface, once that has been worked out.
type goType struct {
	name    string
	spec    *ast.TypeSpec
	in      *file
	pkg     *pkg
	methods []decl
	asked   *asked
}

// asked is the methods an interface asks for, and whether they can be
// known at all.
type asked struct {
	methods map[string]string
	ok      bool
}

// pkg is a package's syntax: its types by name, and its functions that are
// no type's methods.
type pkg struct {
	path   string
	files  []*file
	unread []facts.Unread
	types  map[string]*goType
	funcs  []decl
}

// project is every package of a scan, by import path.
type project map[string]*pkg

// typeKey names a type of the project: its package's path, and its name.
type typeKey struct{ path, name string }

// uses is what a type or a package's functions point at, each with the kind
// of the pointing: "" for naming it.
type uses map[typeKey]string

// importName is the name a file knows an import by: the one it gives it,
// the package's own when the project declares it, or else a guess from the
// path. "_" and "." give no name to look anything up by.
func importName(spec *ast.ImportSpec, path string, names map[string]string) string {
	if spec.Name != nil {
		if spec.Name.Name == "_" || spec.Name.Name == "." {
			return ""
		}
		return spec.Name.Name
	}
	if name, ok := names[path]; ok {
		return name
	}
	return guessName(path)
}

// guessName is the usual name of the package at an import path: its last
// part, or the one before a version ("example.com/kit/v2" is kit), without
// a version of the gopkg.in kind ("yaml.v3" is yaml). A path ends in a
// version only from v2 on: "k8s.io/api/core/v1" is the package v1.
func guessName(path string) string {
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	if len(parts) > 1 && isVersion(last) && last != "v0" && last != "v1" {
		last = parts[len(parts)-2]
	}
	if i := strings.LastIndex(last, "."); i > 0 && isVersion(last[i+1:]) {
		last = last[:i]
	}
	return last
}

func isVersion(s string) bool {
	if len(s) < 2 || s[0] != 'v' {
		return false
	}
	_, err := strconv.Atoi(s[1:])
	return err == nil
}

// gather sorts a package's declarations into its types, their methods and
// the functions left over.
func (p *pkg) gather() {
	p.types = map[string]*goType{}
	for _, f := range p.files {
		for _, d := range f.syntax.Decls {
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
				p.declare(gd, f)
			}
		}
	}
	for _, f := range p.files {
		for _, d := range f.syntax.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if t := p.receiver(fd); t != nil {
				t.methods = append(t.methods, decl{fd, f})
			} else {
				p.funcs = append(p.funcs, decl{fd, f})
			}
		}
	}
}

// declare takes in the types of one type declaration.
func (p *pkg) declare(gd *ast.GenDecl, f *file) {
	for _, s := range gd.Specs {
		if spec := s.(*ast.TypeSpec); spec.Name.Name != "_" {
			p.types[spec.Name.Name] = &goType{name: spec.Name.Name, spec: spec, in: f, pkg: p}
		}
	}
}

// receiver is the type a method is declared on, or nil for a function.
func (p *pkg) receiver(fd *ast.FuncDecl) *goType {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return nil
	}
	return p.types[recvType(fd.Recv.List[0].Type)]
}

// sorted is the package's types in name order.
func (p *pkg) sorted() []*goType {
	out := make([]*goType, 0, len(p.types))
	for _, t := range p.types {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func (t *goType) isInterface() bool {
	_, ok := t.spec.Type.(*ast.InterfaceType)
	return ok
}

// reader collects the project types named in a stretch of one file's
// syntax. self, when set, is the type doing the naming, which is left out.
type reader struct {
	pr   project
	pkg  *pkg
	in   *file
	self *goType
	out  uses
}

func (r *reader) add(path, name string) {
	if p := r.pr[path]; p != nil && p.types[name] != nil && p.types[name] != r.self {
		if _, known := r.out[typeKey{path, name}]; !known {
			r.out[typeKey{path, name}] = ""
		}
	}
}

// ident takes a bare name for a type of the package, unless the code around
// it has given the name another meaning.
func (r *reader) ident(id *ast.Ident, local map[string]bool) {
	if !local[id.Name] {
		r.add(r.pkg.path, id.Name)
	}
}

// read walks n for the types it names. A name after a dot, a key in a
// literal, a field's or parameter's own name and a label are not looked at:
// they can be spelled like a type without meaning one.
func (r *reader) read(n ast.Node, local map[string]bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch t := n.(type) {
		case *ast.SelectorExpr:
			r.selector(t, local)
			return false
		case *ast.KeyValueExpr:
			if _, name := t.Key.(*ast.Ident); !name {
				r.read(t.Key, local)
			}
			r.read(t.Value, local)
			return false
		case *ast.Field:
			if t.Type != nil {
				r.read(t.Type, local)
			}
			return false
		case *ast.LabeledStmt:
			r.read(t.Stmt, local)
			return false
		case *ast.BranchStmt:
			return false
		case *ast.Ident:
			r.ident(t, local)
		}
		return true
	})
}

// selector reads x.Name: a type of an imported project package when x is
// the import, and otherwise whatever x itself names.
func (r *reader) selector(s *ast.SelectorExpr, local map[string]bool) {
	x, ok := s.X.(*ast.Ident)
	if !ok {
		r.read(s.X, local)
		return
	}
	if path, imported := r.in.imports[x.Name]; imported && !local[x.Name] {
		r.add(path, s.Sel.Name)
		return
	}
	r.ident(x, local)
}

// function reads a function or method: its signature, where only its type
// parameters stand in the way of a type's name, and its body, where
// everything it declares does.
func (r *reader) function(d decl) {
	r.in = d.in
	r.read(d.fn.Type, typeParams(d.fn))
	if d.fn.Body != nil {
		r.read(d.fn.Body, locals(d.fn))
	}
}

// typeParams are the names a function's signature uses for types still to
// be chosen: its own, and for a method its receiver's.
func typeParams(fd *ast.FuncDecl) map[string]bool {
	out := map[string]bool{}
	addNames(out, fd.Type.TypeParams)
	if fd.Recv != nil && len(fd.Recv.List) > 0 {
		for _, arg := range typeArgs(fd.Recv.List[0].Type) {
			if id, ok := arg.(*ast.Ident); ok {
				out[id.Name] = true
			}
		}
	}
	return out
}

// typeArgs are the bracketed arguments of a type like Set[E] or *Map[K, V].
func typeArgs(e ast.Expr) []ast.Expr {
	switch t := e.(type) {
	case *ast.StarExpr:
		return typeArgs(t.X)
	case *ast.ParenExpr:
		return typeArgs(t.X)
	case *ast.IndexExpr:
		return []ast.Expr{t.Index}
	case *ast.IndexListExpr:
		return t.Indices
	}
	return nil
}

// bare is a type's name without what is wrapped round it: a pointer,
// brackets, or type arguments.
func bare(e ast.Expr) ast.Expr {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.ParenExpr:
			e = t.X
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		default:
			return e
		}
	}
}

func addNames(to map[string]bool, list *ast.FieldList) {
	for _, f := range fieldsOf(list) {
		addIdents(to, f.Names)
	}
}

func addIdents(to map[string]bool, names []*ast.Ident) {
	for _, n := range names {
		to[n.Name] = true
	}
}

// addExprs adds the plain names among what an assignment declares.
func addExprs(to map[string]bool, exprs ...ast.Expr) {
	for _, e := range exprs {
		if id, ok := e.(*ast.Ident); ok {
			to[id.Name] = true
		}
	}
}

// locals are the names a function declares for itself, anywhere in it:
// parameters, results, variables, constants and types of its own. A use of
// such a name is not a use of a package's type or of an import, wherever in
// the function it stands; that a later declaration also hides an earlier
// use is the price of not following every block.
func locals(fd *ast.FuncDecl) map[string]bool {
	out := typeParams(fd)
	addNames(out, fd.Recv)
	addNames(out, fd.Type.Params)
	addNames(out, fd.Type.Results)
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		declares(out, n)
		return true
	})
	return out
}

// declares adds the names one statement or expression declares.
func declares(out map[string]bool, n ast.Node) {
	switch t := n.(type) {
	case *ast.AssignStmt:
		if t.Tok == token.DEFINE {
			addExprs(out, t.Lhs...)
		}
	case *ast.RangeStmt:
		if t.Tok == token.DEFINE {
			addExprs(out, t.Key, t.Value)
		}
	case *ast.ValueSpec:
		addIdents(out, t.Names)
	case *ast.TypeSpec:
		out[t.Name.Name] = true
		addNames(out, t.TypeParams)
	case *ast.FuncLit:
		addNames(out, t.Type.Params)
		addNames(out, t.Type.Results)
	}
}

// named is the project types a type names: in its declaration and in its
// methods.
func (pr project) named(t *goType) uses {
	r := &reader{pr: pr, pkg: t.pkg, in: t.in, self: t, out: uses{}}
	own := map[string]bool{}
	addNames(own, t.spec.TypeParams)
	if t.spec.TypeParams != nil {
		r.read(t.spec.TypeParams, own)
	}
	r.read(t.spec.Type, own)
	for _, m := range t.methods {
		r.function(m)
	}
	return r.out
}

// funcUses is the project types a package's functions on no type name.
func (pr project) funcUses(p *pkg) uses {
	r := &reader{pr: pr, pkg: p, out: uses{}}
	for _, f := range p.funcs {
		r.function(f)
	}
	return r.out
}

// speller writes types by what they mean, so that two files that know one
// package by different names agree: a type of the package itself and a type
// of an import both go by the package's path. tparams are names that stand
// for a type still to be chosen, and are left as they are.
type speller struct {
	in      *file
	pkg     *pkg
	tparams map[string]bool
}

func (s speller) spell(e ast.Expr) string {
	if name, ok := s.name(e); ok {
		return name
	}
	if prefix, inner := wrapped(e); inner != nil {
		return prefix + s.spell(inner)
	}
	return s.built(e)
}

// name spells a type that is a name: the package's own, an import's, or
// one that is built in or still to be chosen.
func (s speller) name(e ast.Expr) (string, bool) {
	switch t := e.(type) {
	case *ast.Ident:
		if s.pkg.types[t.Name] != nil && !s.tparams[t.Name] {
			return s.pkg.path + "." + t.Name, true
		}
		return t.Name, true
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok && s.in.imports[x.Name] != "" {
			return s.in.imports[x.Name] + "." + t.Sel.Name, true
		}
	}
	return "", false
}

// wrapped takes apart a type that is one other type with something in
// front: a pointer, a slice or array, a channel, the dots of a last
// parameter, or brackets that change nothing.
func wrapped(e ast.Expr) (string, ast.Expr) {
	switch t := e.(type) {
	case *ast.StarExpr:
		return "*", t.X
	case *ast.ParenExpr:
		return "", t.X
	case *ast.Ellipsis:
		return "...", t.Elt
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]", t.Elt
		}
		return "[" + types.ExprString(t.Len) + "]", t.Elt
	case *ast.ChanType:
		return [...]string{ast.SEND: "chan<- ", ast.RECV: "<-chan ", ast.SEND | ast.RECV: "chan "}[t.Dir], t.Value
	}
	return "", nil
}

// built spells the types made of several others, and leaves anything else
// as it is written.
func (s speller) built(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.MapType:
		return "map[" + s.spell(t.Key) + "]" + s.spell(t.Value)
	case *ast.FuncType:
		return "func" + s.signature(t)
	case *ast.InterfaceType:
		if len(fieldsOf(t.Methods)) == 0 {
			return "any"
		}
	case *ast.IndexExpr, *ast.IndexListExpr:
		args := typeArgs(e)
		spelled := make([]string, len(args))
		for i, arg := range args {
			spelled[i] = s.spell(arg)
		}
		return s.spell(bare(e)) + "[" + strings.Join(spelled, ",") + "]"
	}
	return types.ExprString(e)
}

// signature spells a function type's parameters and results, one type for
// each, whatever they are called and however they are grouped. A method
// with type parameters of its own is spelled like no interface's: it is
// not the method an interface asks for.
func (s speller) signature(ft *ast.FuncType) string {
	generic := ""
	if ft.TypeParams != nil {
		generic = "[...]"
	}
	list := func(fields *ast.FieldList) string {
		var out []string
		for _, fld := range fieldsOf(fields) {
			for n := max(len(fld.Names), 1); n > 0; n-- {
				out = append(out, s.spell(fld.Type))
			}
		}
		return strings.Join(out, ",")
	}
	return generic + "(" + list(ft.Params) + ")(" + list(ft.Results) + ")"
}

func fieldsOf(list *ast.FieldList) []*ast.Field {
	if list == nil {
		return nil
	}
	return list.List
}

// resolve is the project type an embedded field or interface names, seen
// through a pointer and through type arguments, or nil.
func (pr project) resolve(e ast.Expr, from *goType) *goType {
	switch t := bare(e).(type) {
	case *ast.Ident:
		return from.pkg.types[t.Name]
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			if p := pr[from.in.imports[x.Name]]; p != nil {
				return p.types[t.Sel.Name]
			}
		}
	}
	return nil
}

// embedded is the project types a struct or an interface embeds.
func (pr project) embedded(t *goType) []*goType {
	var fields *ast.FieldList
	switch spec := t.spec.Type.(type) {
	case *ast.StructType:
		fields = spec.Fields
	case *ast.InterfaceType:
		fields = spec.Methods
	}
	var out []*goType
	for _, fld := range fieldsOf(fields) {
		if len(fld.Names) == 0 {
			if e := pr.resolve(fld.Type, t); e != nil {
				out = append(out, e)
			}
		}
	}
	return out
}

// memberName is a method's or a field's name as packages tell it apart: one
// that is not exported is its own package's, and no other package's method
// of the same spelling is it.
func memberName(name string, p *pkg) string {
	if ast.IsExported(name) {
		return name
	}
	return p.path + "." + name
}

// methodSet is every method a type has, by name, each with its signature
// spelled out: its own, and those the project types it embeds hand up to
// it, picked as Go picks them. The shallowest of a name wins, and a name
// met twice at one depth, or one a field has taken, is no method at all: a
// field's signature is spelled "", which is no method's.
func (pr project) methodSet(t *goType) map[string]string {
	out, settled, seen := map[string]string{}, map[string]bool{}, map[*goType]bool{}
	for level := map[*goType]int{t: 1}; len(level) > 0; level = pr.below(level, seen) {
		found := map[string][]string{}
		for at, ways := range level {
			seen[at] = true
			pr.members(at, ways, found)
		}
		for name, sigs := range found {
			if !settled[name] && len(sigs) == 1 {
				out[name] = sigs[0]
			}
			settled[name] = true
		}
	}
	return out
}

// below is the project types embedded one level under those of level, each
// with how many ways lead to it, two standing for any more. A type already
// met higher up is not met again.
func (pr project) below(level map[*goType]int, seen map[*goType]bool) map[*goType]int {
	next := map[*goType]int{}
	for at, ways := range level {
		for _, e := range pr.embedded(at) {
			if !seen[e] {
				next[e] = min(next[e]+ways, 2)
			}
		}
	}
	return next
}

// members adds what a type answers to at its own depth, once for each way
// that leads to it: every method with its signature spelled out, and every
// field with none.
func (pr project) members(t *goType, ways int, found map[string][]string) {
	add := func(name, sig string) {
		for n := ways; n > 0; n-- {
			found[name] = append(found[name], sig)
		}
	}
	asked, _ := pr.required(t, map[*goType]bool{})
	for name, sig := range asked {
		add(name, sig)
	}
	for _, m := range t.methods {
		add(memberName(m.fn.Name.Name, t.pkg), speller{m.in, t.pkg, typeParams(m.fn)}.signature(m.fn.Type))
	}
	for _, name := range fieldNames(t) {
		add(memberName(name, t.pkg), "")
	}
}

// fieldNames is the names of a struct's fields. An embedded one goes by its
// type's name.
func fieldNames(t *goType) []string {
	st, _ := t.spec.Type.(*ast.StructType)
	if st == nil {
		return nil
	}
	var out []string
	for _, fld := range fieldsOf(st.Fields) {
		for _, n := range fld.Names {
			out = append(out, n.Name)
		}
		if len(fld.Names) == 0 {
			out = append(out, embeddedName(fld.Type))
		}
	}
	return out
}

func embeddedName(e ast.Expr) string {
	if sel, ok := bare(e).(*ast.SelectorExpr); ok {
		return sel.Sel.Name
	}
	return recvType(e)
}

// required is the methods an interface asks for, by name, each with its
// signature spelled out. It is not ok when that cannot be read from the
// project's own code: the interface takes type arguments, lists type
// constraints, or embeds an interface from outside the project. The
// built-in error is the one outsider it knows. Each interface is worked
// out once, however many embed it.
func (pr project) required(t *goType, onPath map[*goType]bool) (map[string]string, bool) {
	if onPath[t] {
		return nil, false
	}
	if t.asked == nil {
		methods, ok := pr.ask(t, onPath)
		t.asked = &asked{methods, ok}
	}
	return t.asked.methods, t.asked.ok
}

func (pr project) ask(t *goType, onPath map[*goType]bool) (map[string]string, bool) {
	spec, isInterface := t.spec.Type.(*ast.InterfaceType)
	if !isInterface || t.spec.TypeParams != nil {
		return nil, false
	}
	onPath[t] = true
	defer delete(onPath, t)
	out := map[string]string{}
	for _, fld := range fieldsOf(spec.Methods) {
		if ft, isMethod := fld.Type.(*ast.FuncType); isMethod {
			for _, n := range fld.Names {
				out[memberName(n.Name, t.pkg)] = speller{t.in, t.pkg, nil}.signature(ft)
			}
			continue
		}
		asked, ok := pr.requiredBy(fld.Type, t, onPath)
		if !ok {
			return nil, false
		}
		for name, sig := range asked {
			out[name] = sig
		}
	}
	return out, true
}

// requiredBy is what an interface embedded in t asks for.
func (pr project) requiredBy(e ast.Expr, t *goType, onPath map[*goType]bool) (map[string]string, bool) {
	switch x := e.(type) {
	case *ast.Ident:
		if inner := t.pkg.types[x.Name]; inner != nil {
			return pr.required(inner, onPath)
		}
		switch x.Name {
		case "error":
			return map[string]string{"Error": "()(string)"}, true
		case "any":
			return nil, true
		}
	case *ast.SelectorExpr:
		if inner := pr.resolve(x, t); inner != nil {
			return pr.required(inner, onPath)
		}
	}
	return nil, false
}

// typed is what the types of one package come to: the types themselves,
// what its other functions use, and for each package it imports what more
// than an import that is.
type typed struct {
	types    []facts.Type
	funcUses []facts.TypeRef
	kinds    map[string]string
}

// typeFacts reads every package's types and how they stand to each other.
// A type implements an interface of the project when it has every method
// the interface asks for, spelled the same; an interface inherits from each
// project interface it embeds.
func (pr project) typeFacts(fset *token.FileSet) map[string]typed {
	all := map[*goType]uses{}
	var interfaces, others []*goType
	for _, p := range pr {
		for _, t := range p.sorted() {
			all[t] = pr.named(t)
			if t.isInterface() {
				interfaces = append(interfaces, t)
			} else {
				others = append(others, t)
			}
		}
	}
	pr.heirs(interfaces, all)
	pr.implementers(interfaces, others, all)
	out := map[string]typed{}
	for path, p := range pr {
		out[path] = pr.typedOf(p, all, fset)
	}
	return out
}

// heirs marks each interface that embeds another of the project's.
func (pr project) heirs(interfaces []*goType, all map[*goType]uses) {
	for _, i := range interfaces {
		for _, e := range pr.embedded(i) {
			if e.isInterface() && e != i {
				all[i][typeKey{e.pkg.path, e.name}] = facts.Inherits
			}
		}
	}
}

// implementers marks each type that has every method an interface asks for.
// Each interface is filed under one method it asks for, whichever, so that
// a type is held only against the interfaces that ask for a method it has.
func (pr project) implementers(interfaces, others []*goType, all map[*goType]uses) {
	asking := map[string][]*goType{}
	for _, i := range interfaces {
		need, _ := pr.required(i, map[*goType]bool{})
		for name := range need {
			asking[name] = append(asking[name], i)
			break
		}
	}
	for _, t := range others {
		have := pr.methodSet(t)
		for name := range have {
			for _, i := range asking[name] {
				if covers(have, i.asked.methods) {
					all[t][typeKey{i.pkg.path, i.name}] = facts.Implements
				}
			}
		}
	}
}

func covers(have, need map[string]string) bool {
	for name, sig := range need {
		if got, ok := have[name]; !ok || got != sig {
			return false
		}
	}
	return true
}

func (pr project) typedOf(p *pkg, all map[*goType]uses, fset *token.FileSet) typed {
	out := typed{kinds: map[string]string{}, funcUses: refs(pr.funcUses(p))}
	for _, t := range p.sorted() {
		out.types = append(out.types, facts.Type{
			Name: t.name, Interface: t.isInterface(), File: t.in.rel,
			Line: fset.Position(t.spec.Name.Pos()).Line, Uses: refs(all[t]),
		})
		for key, kind := range all[t] {
			if kind != "" && out.kinds[key.path] != facts.Inherits {
				out.kinds[key.path] = kind
			}
		}
	}
	return out
}

// refs lists what is used in a steady order: by module, then by name.
func refs(u uses) []facts.TypeRef {
	var out []facts.TypeRef
	for key, kind := range u {
		out = append(out, facts.TypeRef{Module: key.path, Type: key.name, Kind: kind})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return out[i].Type < out[j].Type
	})
	return out
}

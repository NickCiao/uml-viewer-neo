package rust

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"uml-viewer-neo/internal/facts"
)

// pkg is one Cargo package under the scanned folder: dir is its folder and
// src the folder its first crate's root file is in, once rooted says one
// was read. deps are its dependencies, by the name its code uses for each,
// and lib its library.
type pkg struct {
	name, dir, src string
	rooted         bool
	deps           map[string]string
	lib            *crate
}

// crate is one library or program: a tree of modules under a root file.
type crate struct {
	name string
	pkg  *pkg
	root *node
}

// node is one module in a crate's tree: a file, or a `mod name { }` inside
// one. dir is the folder its child modules' files are looked for in. all
// are its child modules and kids the one a name leads to: two can share a
// name, each under a cfg of its own. scope is what each name its `use`s
// bring in leads to.
type node struct {
	name   string
	lv     *level
	file   *reading
	parent *node
	kids   map[string]*node
	all    []*node
	crate  *crate
	dir    string
	scope  map[string]place
}

// project is everything one scan reads. found is what each file imports,
// by the import's target.
type project struct {
	root  string
	all   []*crate
	libs  map[string]*crate
	files map[string]*reading
	pkgOf map[string]*pkg
	found map[string]map[string]facts.Import
	notes []string
}

// grow gives a module its children: the modules written out inside it, and
// those it declares that have files of their own. above are the files on
// the way down to it, so a file that names itself as its own module ends.
func (p *project) grow(n *node, above map[*reading]bool) {
	n.kids = map[string]*node{}
	for _, inner := range n.lv.inline {
		p.adopt(n, &node{name: inner.name, lv: inner, file: n.file, dir: filepath.Join(n.dir, inner.name)}, above)
	}
	above[n.file] = true
	for _, decl := range n.lv.mods {
		// what a file that could not be read declares is a guess, and is not held against it
		if why := p.declared(n, decl, above); why != "" && n.file.unread == nil {
			p.notes = append(p.notes, fmt.Sprintf("Left out mod %s of %s: %s.", decl.name, n.file.file, why))
		}
	}
	delete(above, n.file)
}

// adopt makes kid a module of n and gives it its own modules. Paths lead
// to the first module of a name; one after it is still read.
func (p *project) adopt(n, kid *node, above map[*reading]bool) {
	kid.parent, kid.crate = n, n.crate
	if n.kids[kid.name] == nil {
		n.kids[kid.name] = kid
	}
	n.all = append(n.all, kid)
	p.grow(kid, above)
}

// declared gives n the module a `mod name;` declares, from each place its
// file is found in, and says why not when it is found in none.
func (p *project) declared(n *node, decl modDecl, above map[*reading]bool) (why string) {
	why = "no file for it was found"
	for _, place := range decl.places {
		at, dir := p.find(n, decl.name, place)
		file := p.load(at, n.crate.pkg)
		switch {
		case file != nil:
			why = ""
			if !above[file] {
				p.adopt(n, &node{name: decl.name, lv: file.top, file: file, dir: dir}, above)
			}
		case isFile(at) && why != "":
			why = "its file is outside the folder scanned"
		}
	}
	return why
}

// find is the file of a module declared in n, and the folder that file's
// own child modules are looked for in. A module is name.rs, whose children
// are in name/, or name/mod.rs, whose children are beside it; a #[path]
// names the file outright, and its children are beside it too.
func (p *project) find(n *node, mod, written string) (file, dir string) {
	if written != "" {
		base := n.dir
		if n.lv == n.file.top {
			base = filepath.Dir(filepath.Join(p.root, filepath.FromSlash(n.file.file)))
		}
		file = filepath.Join(base, filepath.FromSlash(written))
		return file, filepath.Dir(file)
	}
	name := strings.TrimPrefix(mod, "r#")
	flat, nested := filepath.Join(n.dir, name+".rs"), filepath.Join(n.dir, name, "mod.rs")
	if isFile(flat) {
		return flat, filepath.Join(n.dir, name)
	}
	return nested, filepath.Dir(nested)
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// eachNode calls do for every module of every crate.
func (p *project) eachNode(do func(*node)) {
	var walk func(n *node)
	walk = func(n *node) {
		do(n)
		for _, kid := range n.all {
			walk(kid)
		}
	}
	for _, c := range p.all {
		walk(c.root)
	}
}

// place is what a path leads to: a module of the project (whole when the
// path names the module itself and not something in it), a library, or the
// standard library.
type place struct {
	node  *node
	whole bool
	lib   string
	std   bool
}

// The crates that come with the compiler.
var standard = map[string]bool{"std": true, "core": true, "alloc": true, "proc_macro": true, "test": true}

// resolve follows a path written in module n. decl says the path is itself
// a `use`, where a first name nothing else explains is looked for at the
// crate's root, as the 2015 edition has it.
func (p *project) resolve(n *node, path []string, decl bool) (place, bool) {
	at, rest, ok := p.start(n, path, decl)
	if !ok || at.node == nil || !at.whole {
		return at, ok
	}
	for _, name := range rest {
		next := at.node.step(name)
		if next == nil {
			return place{node: at.node}, true
		}
		at.node = next
	}
	return at, true
}

// step is the module one name on from n: its parent for super, itself for
// self, a child by its name, and nil when the name is no module.
func (n *node) step(name string) *node {
	switch name {
	case "self":
		return n
	case "super":
		return n.parent
	}
	return n.kids[name]
}

// start is where a path's first name leads, and the names still to follow.
func (p *project) start(n *node, path []string, decl bool) (place, []string, bool) {
	if len(path) == 0 {
		return place{}, nil, false
	}
	first, rest := path[0], path[1:]
	if first == "crate" {
		return place{node: n.crate.root, whole: true}, rest, true
	}
	if next := n.step(first); next != nil {
		return place{node: next, whole: true}, rest, true
	}
	if at, known := n.scope[first]; known {
		return at, rest, true
	}
	if at, ok := p.outside(n, first); ok {
		return at, rest, true
	}
	if at := n.crate.root.kids[first]; decl && at != nil {
		return place{node: at, whole: true}, rest, true
	}
	return place{}, nil, false
}

// outside is the crate a first name stands for: another library of the
// project, one from outside it, or the standard library.
func (p *project) outside(n *node, name string) (place, bool) {
	pk := n.crate.pkg
	if pk.lib != nil && pk.lib.name == name {
		return place{node: pk.lib.root, whole: true}, true
	}
	if standard[name] {
		return place{std: true}, true
	}
	library, listed := pk.deps[name]
	if !listed {
		return place{}, false
	}
	if lib := p.libs[library]; lib != nil {
		return place{node: lib.root, whole: true}, true
	}
	return place{lib: library}, true
}

// scope works out the names a module's `use`s bring in, in the order they
// are written: a `use` can build on a name an earlier one brought in. A
// glob brings in no name the scanner can know, and neither does a path
// written in code.
func (p *project) scope(n *node) {
	n.scope = map[string]place{}
	for _, u := range n.lv.uses {
		if u.alias == "" {
			continue
		}
		if at, ok := p.resolve(n, u.path, true); ok {
			n.scope[u.alias] = at
		}
	}
}

// imports records what a module's paths lead to as imports of its file.
func (p *project) imports(n *node) {
	for _, u := range n.lv.uses {
		at, ok := p.resolve(n, u.path, u.decl)
		if !ok {
			continue
		}
		switch {
		case at.std:
			p.add(n.file.file, facts.Import{To: "std", Std: true, Module: "std"})
		case at.lib != "":
			p.add(n.file.file, facts.Import{To: at.lib})
		case at.node.file != n.file:
			p.add(n.file.file, facts.Import{To: at.node.file.file, Project: true, Kind: u.kind})
		}
	}
}

// add records one import of a file. Told twice, the import keeps the kind
// that says more: inherits over implements over none.
func (p *project) add(file string, imp facts.Import) {
	if p.found == nil {
		p.found = map[string]map[string]facts.Import{}
	}
	if p.found[file] == nil {
		p.found[file] = map[string]facts.Import{}
	}
	key := fmt.Sprint(imp.Project, imp.To)
	if old, seen := p.found[file][key]; seen && (old.Kind == facts.Inherits || imp.Kind == "") {
		return
	}
	p.found[file][key] = imp
}

// importsOf is a file's imports in a steady order: by target.
func (p *project) importsOf(file string) []facts.Import {
	out := []facts.Import{}
	for _, imp := range p.found[file] {
		out = append(out, imp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		return out[i].Project && !out[j].Project
	})
	return out
}

// Package rust scans Rust projects. Cargo says which crates there are; the
// source is read by a small lexer of its own, so nothing has to be built or
// installed beyond the toolchain the project already needs.
package rust

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
)

// Lang is Rust: recognised by Cargo.toml.
var Lang = lang.Language{
	Name: "rust", Markers: []string{"Cargo.toml"}, Endings: []string{".rs"}, Scan: Scan,
	Coverage: coverageCommand, Read: readCoverage, FileIDs: true,
	CoverageHint: "Rust coverage needs cargo-llvm-cov (cargo install cargo-llvm-cov).",
	Mutate:       mutateCommand, ReadMutants: readMutants,
	MutateHint: "Rust's mutants are made by cargo-mutants (26 or later), which needs the workspace to build and its tests to pass in a copy of its folder.",
}

// metadata is the part of `cargo metadata` the scanner reads.
type metadata struct {
	Packages []cargoPackage `json:"packages"`
}

type cargoPackage struct {
	Name         string `json:"name"`
	ManifestPath string `json:"manifest_path"`
	Dependencies []struct {
		Name   string  `json:"name"`
		Rename *string `json:"rename"`
		Kind   *string `json:"kind"`
	} `json:"dependencies"`
	Targets []cargoTarget `json:"targets"`
}

type cargoTarget struct {
	Name    string   `json:"name"`
	Kind    []string `json:"kind"`
	SrcPath string   `json:"src_path"`
}

// library is whether the target is a library, and program whether it is
// one that runs. Anything else (a test, a benchmark, an example, a build
// script) is not part of what ships, and is not read.
func (t cargoTarget) library() bool { return len(t.Kind) > 0 && libraries[t.Kind[0]] }

func (t cargoTarget) program() bool { return len(t.Kind) > 0 && t.Kind[0] == "bin" }

var libraries = map[string]bool{"lib": true, "rlib": true, "dylib": true, "cdylib": true, "staticlib": true, "proc-macro": true}

// crateName is a package's or target's name as code writes it.
func crateName(name string) string { return strings.ReplaceAll(name, "-", "_") }

// cargo asks Cargo for the packages of the workspace at root. It does not
// look at their dependencies, so it needs no network and no lock file.
func cargo(root string) (metadata, error) {
	if _, err := exec.LookPath("cargo"); err != nil {
		return metadata{}, &facts.MissingToolError{Tool: "cargo"}
	}
	cmd := metadataCommand(root)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return metadata{}, fmt.Errorf("cargo metadata failed (%v): %s", err, said(errOut.String()))
	}
	var meta metadata
	if err := json.Unmarshal(out.Bytes(), &meta); err != nil {
		return metadata{}, fmt.Errorf("cargo metadata printed unreadable JSON: %w", err)
	}
	return meta, nil
}

// said is what Cargo printed about a failure, without the backtrace rustup
// adds to it when the environment asks for one.
func said(errOut string) string {
	msg, _, _ := strings.Cut(errOut, "\nStack backtrace:")
	return strings.TrimSpace(msg)
}

// metadataCommand is the Cargo run that lists the packages. A project can
// ask for a toolchain that is not installed, and rustup would then fetch
// it: a scan installs nothing, so it is told not to, and Cargo's own word
// on what is missing is the error.
func metadataCommand(root string) *exec.Cmd {
	cmd := exec.Command("cargo", "metadata", "--no-deps", "--format-version", "1")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "RUSTUP_AUTO_INSTALL=0")
	return cmd
}

// real is the path with its symbolic links followed, so that a path Cargo
// reports and one the scanner builds compare equal.
func real(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// Scan reports the modules, imports and functions of the Rust project at
// root: one module for each source file a library or a program is built from.
func Scan(root string) (facts.Scan, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return facts.Scan{}, err
	}
	meta, err := cargo(root)
	if err != nil {
		return facts.Scan{}, err
	}
	p := &project{root: real(root), files: map[string]*reading{}, pkgOf: map[string]*pkg{}, libs: map[string]*crate{}}
	p.crates(meta)
	if len(p.all) == 0 && len(meta.Packages) > 0 {
		above := filepath.Dir(meta.Packages[0].ManifestPath)
		p.notes = append(p.notes, fmt.Sprintf("No package starts in this folder: the nearest is %s, in %s. Scan that folder.", meta.Packages[0].Name, above))
	}
	for _, c := range p.all {
		p.grow(c.root, map[*reading]bool{})
	}
	p.eachNode(p.scope)
	p.eachNode(p.imports)
	return facts.Scan{Lang: "rust", Modules: p.modules(), Notes: p.notes}, nil
}

// crates makes a crate for each library and program of the packages under
// the scanned folder, in the order Cargo lists them, which is a steady one.
func (p *project) crates(meta metadata) {
	libName := libNames(meta)
	for _, mp := range meta.Packages {
		dir, ok := p.rel(filepath.Dir(mp.ManifestPath))
		if !ok {
			continue
		}
		if dir == "." {
			dir = ""
		}
		pk := &pkg{name: mp.Name, dir: dir, deps: dependencies(mp, libName)}
		for _, t := range mp.Targets {
			if t.library() || t.program() {
				p.crate(pk, t)
			}
		}
	}
}

// libNames is the name each package's library goes by in code, which need
// not be the package's own.
func libNames(meta metadata) map[string]string {
	out := map[string]string{}
	for _, mp := range meta.Packages {
		for _, t := range mp.Targets {
			if t.library() {
				out[mp.Name] = crateName(t.Name)
			}
		}
	}
	return out
}

// dependencies is what a package depends on outside its tests and build
// script, by the name its code uses for each: the one it gives the
// dependency, or else the name of the dependency's library.
func dependencies(mp cargoPackage, libName map[string]string) map[string]string {
	deps := map[string]string{}
	for _, d := range mp.Dependencies {
		if d.Kind != nil {
			continue
		}
		name := libName[d.Name]
		if name == "" {
			name = crateName(d.Name)
		}
		if d.Rename != nil {
			name = crateName(*d.Rename)
		}
		deps[name] = d.Name
	}
	return deps
}

// crate reads one target of a package from its root file.
func (p *project) crate(pk *pkg, t cargoTarget) {
	file := p.load(t.SrcPath, pk)
	if file == nil {
		return
	}
	if !pk.rooted {
		pk.src, pk.rooted = path.Dir(file.file), true
	}
	c := &crate{name: crateName(t.Name), pkg: pk}
	c.root = &node{name: c.name, lv: file.top, file: file, crate: c, dir: filepath.Dir(real(t.SrcPath))}
	p.all = append(p.all, c)
	if t.library() {
		pk.lib, p.libs[pk.name] = c, c
	}
}

// rel is the path from the scanned folder, with forward slashes, and
// whether it is inside the folder at all.
func (p *project) rel(abs string) (string, bool) {
	rel, err := filepath.Rel(p.root, real(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// load reads a source file, once however many modules name it. It is nil
// for a file outside the scanned folder or one that cannot be read.
func (p *project) load(abs string, pk *pkg) *reading {
	rel, ok := p.rel(abs)
	if !ok {
		return nil
	}
	if r, seen := p.files[rel]; seen {
		return r
	}
	text, err := os.ReadFile(abs)
	if err != nil {
		return nil
	}
	r := read(rel, string(text))
	p.files[rel], p.pkgOf[rel] = r, pk
	return r
}

// modules is the scan's modules: one for each file read that is not all
// tests, in path order. Two of them can have one place in the tree, as
// src/shop.rs and src/shop/mod.rs do, or a file named like its package
// and the package's own. Which of the two keeps the place is not settled
// here: that is done for every language alike when the scans are merged.
func (p *project) modules() []facts.Module {
	files := make([]string, 0, len(p.files))
	folders := map[string]bool{}
	for f, r := range p.files {
		folders[p.pkgOf[f].dir] = true
		if !r.top.tests {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	out := make([]facts.Module, 0, len(files))
	for _, f := range files {
		pk := p.pkgOf[f]
		at := treePlace(f, pk)
		if inAnother(at, pk, folders) {
			at = wholePlace(f)
		}
		name := path.Base(at)
		if at == "" {
			name = pk.name
		}
		out = append(out, facts.Module{ID: f, Path: at, Name: name, File: f, Imports: p.importsOf(f), Functions: p.files[f].funcs, Unread: p.files[f].unread})
	}
	return out
}

// treePlace is where a file's module sits in the folder tree: its path
// from the folder its package's first crate starts in, which is usually
// src, under the package's own folder. lib.rs there stands for the package,
// and a mod.rs anywhere for its folder.
func treePlace(file string, pk *pkg) string {
	in := strings.TrimSuffix(file, ".rs")
	if under := pk.src + "/"; strings.HasPrefix(in, under) {
		in = in[len(under):]
	} else {
		in = strings.TrimPrefix(in, pk.dir+"/")
	}
	if in == "lib" || path.Base(in) == "mod" {
		in = strings.TrimPrefix(path.Dir(in), ".")
	}
	return path.Join(pk.dir, in)
}

// inAnother is whether a place of pk's is in a folder of pk's own that
// another package is in: the root package's src/util.rs comes to util,
// where a package in util, or deeper in it, has its own.
func inAnother(at string, pk *pkg, folders map[string]bool) bool {
	for dir := range folders {
		if top, ok := topIn(dir, pk.dir); ok && (at == top || strings.HasPrefix(at, top+"/")) {
			return true
		}
	}
	return false
}

// topIn is the folder right in the folder in that dir is, or is in, and
// whether dir is below in at all.
func topIn(dir, in string) (string, bool) {
	below := dir
	if in != "" {
		var ok bool
		if below, ok = strings.CutPrefix(dir, in+"/"); !ok {
			return "", false
		}
	}
	first, _, _ := strings.Cut(below, "/")
	return path.Join(in, first), first != ""
}

// wholePlace is where a file's module sits when the folder its crate
// starts in is not dropped, which keeps it out of another package's
// folder: the file's own path, and for mod.rs its folder's.
func wholePlace(file string) string {
	at := strings.TrimSuffix(file, ".rs")
	if path.Base(at) == "mod" {
		at = path.Dir(at)
	}
	return at
}

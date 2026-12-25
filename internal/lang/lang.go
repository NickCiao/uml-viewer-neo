// Package lang holds what every supported language provides, and the code
// that runs a scanner script written in another language.
package lang

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// Language is everything umlv knows about one language.
type Language struct {
	Name    string
	Markers []string
	// Endings are those of the names of the files its scanner reads.
	Endings []string
	Scan    func(root string) (facts.Scan, error)
	// Coverage is the command that runs the repo's tests and writes a report.
	Coverage func(root string) metrics.Command
	// Read turns that report into coverage units.
	Read func(report []byte, root string, scan facts.Scan) (metrics.Coverage, error)
	// CoverageHint says what to install when no report appears.
	CoverageHint string
	// Mutate is the command that runs the language's mutation tool and
	// writes a report, and ReadMutants turns that report into mutants.
	// MutateHint says what to install when no report appears. A language
	// without them has no second lamps yet.
	Mutate      func(root string) metrics.Command
	ReadMutants func(report []byte, root string, scan facts.Scan) (metrics.Mutations, error)
	MutateHint  string
	// FileIDs says the scanner names modules by their file, relative to the
	// folder it scanned, so a source in a sub-folder has to place them in
	// the repo. Go names packages by import path, which needs no placing.
	FileIDs bool
}

var ErrNoLanguage = errors.New("no language recognised")

// Reads is whether a scan by some of langs reads a file of this name: a
// marker of one of them, or a source. Any other file, a log say, or a
// picture, can change without the page changing.
func Reads(name string, langs []Language) bool {
	for _, l := range langs {
		for _, m := range l.Markers {
			if name == m {
				return true
			}
		}
		for _, e := range l.Endings {
			if strings.HasSuffix(name, e) {
				return true
			}
		}
	}
	return false
}

// Source is one language scanned from one folder: Root is that folder
// relative to the repo, with forward slashes, and "" for the repo itself.
type Source struct {
	Lang Language
	Root string
}

// Label names the source in messages: "go", or "typescript (web)".
func (s Source) Label() string {
	if s.Root == "" {
		return s.Lang.Name
	}
	return s.Lang.Name + " (" + s.Root + ")"
}

// Folders that hold other people's code, build output, tests or examples,
// where a marker file does not make a source. A person can still list one
// in the policy.
var notSources = map[string]bool{
	"node_modules": true, "vendor": true, "third_party": true, "site-packages": true, "venv": true, "env": true,
	"dist": true, "build": true, "out": true, "target": true, "coverage": true, "htmlcov": true, "__pycache__": true,
	"testdata": true, "test": true, "tests": true, "e2e": true, "fixtures": true,
	"__tests__": true, "__fixtures__": true, "__mocks__": true, "examples": true, "example": true,
}

// How far below the repo's root a source's marker file is looked for.
const sourceDepth = 3

// Sources finds what to scan: every language, in the order given, with a
// marker file at root, then those with one in a sub-folder, in path order.
// A sub-folder starts a source only for a language no folder above it has:
// a scanner already covers what is under it, and a Go module nested in a Go
// module is a project of its own.
func Sources(root string, langs []Language) ([]Source, error) {
	var found []Source
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		for _, l := range langs {
			if !covered(found, l, rel) && hasMarker(dir, l) {
				found = append(found, Source{l, rel})
			}
		}
		if depth == sourceDepth {
			return
		}
		for _, name := range subFolders(dir) {
			walk(path.Join(rel, name), depth+1)
		}
	}
	walk("", 0)
	if len(found) == 0 {
		var looked []string
		for _, l := range langs {
			looked = append(looked, l.Markers...)
		}
		return nil, fmt.Errorf("%w in %s (looked for %s)", ErrNoLanguage, root, strings.Join(looked, ", "))
	}
	return found, nil
}

// subFolders names the folders in dir where a source may start, in order.
// A copy mutmut keeps of the repo has the repo's marker files in it, and
// is none of its sources.
func subFolders(dir string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() && !notSources[name] && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_") && !MutmutWork(filepath.Join(dir, name)) {
			out = append(out, name)
		}
	}
	return out
}

// covered is whether a source of language l already takes in the folder rel.
func covered(found []Source, l Language, rel string) bool {
	for _, s := range found {
		if s.Lang.Name == l.Name && (s.Root == "" || s.Root == rel || strings.HasPrefix(rel, s.Root+"/")) {
			return true
		}
	}
	return false
}

func hasMarker(dir string, l Language) bool {
	for _, m := range l.Markers {
		if st, err := os.Stat(filepath.Join(dir, m)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// Scan scans the source and places what it finds in the repo: every module
// says its language, and a source in a sub-folder has that folder put in
// front of its files, its place in the folder tree and, for a language with
// FileIDs, its module IDs and the imports that point at them.
//
// A scanner shortens its folder tree as if it had the repo to itself: it
// drops a "src" level, or the one package everything sits in. That is right
// when alone says it has. Beside other sources it would drop a file into a
// folder it is not in, so then each module with a file sits where the file
// really is.
func (s Source) Scan(repo string, alone bool) (facts.Scan, error) {
	scan, err := s.Lang.Scan(filepath.Join(repo, filepath.FromSlash(s.Root)))
	if err != nil {
		return facts.Scan{}, err
	}
	for i := range scan.Modules {
		m := &scan.Modules[i]
		m.Lang = s.Lang.Name
		nameApart(m.Functions)
		for j := range m.Unread {
			m.Unread[j].Why = plainly(m.Unread[j].Why)
		}
		if !alone && m.File != "" {
			m.Path = filePlace(m.File)
		}
		if s.Root != "" {
			s.place(m)
		}
	}
	for name, dir := range scan.Packages {
		scan.Packages[name] = path.Join(s.Root, dir)
	}
	return scan, nil
}

// plainly is what a scanner says is wrong with a file, as it can be shown:
// its first line, without the marks that steer a terminal, and no longer
// than a line holds. A parser quotes the code it stopped at, and that can
// be anything.
func plainly(why string) string {
	why, _, _ = strings.Cut(strings.TrimSpace(why), "\n")
	why = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, why)
	if runes := []rune(why); len(runes) > longestWhy {
		why = string(runes[:longestWhy-1]) + "…"
	}
	return why
}

// longestWhy is how many characters of what is wrong with a file are kept.
const longestWhy = 160

// filePlace is where a module's file really sits in the folder tree: its
// path without the extension, or its folder for a file that stands for one.
func filePlace(file string) string {
	if standsForFolder(file) {
		return strings.TrimPrefix(path.Dir(file), ".")
	}
	return strings.TrimSuffix(file, path.Ext(file))
}

// standsForFolder is whether a file is its folder's own module: Rust's
// mod.rs, or another language's index or __init__ file.
func standsForFolder(file string) bool {
	base := path.Base(file)
	stem := strings.TrimSuffix(base, path.Ext(base))
	if path.Ext(base) == ".rs" {
		return stem == "mod"
	}
	return stem == "index" || stem == "__init__"
}

// nameApart tells the functions of one module that share a name apart, by
// where each starts: Go's init, or a Rust function written once for each
// system. A function's scores are kept under its name.
func nameApart(fns []facts.Function) {
	shared := map[string]int{}
	for _, f := range fns {
		shared[f.Name]++
	}
	for i, f := range fns {
		if shared[f.Name] > 1 {
			fns[i].Name = fmt.Sprintf("%s (%s:%d)", f.Name, path.Base(f.File), f.Start)
		}
	}
}

// place puts the source's folder in front of everything in m that is a path
// from the folder its scanner was given.
func (s Source) place(m *facts.Module) {
	in := func(p string) string { return path.Join(s.Root, p) }
	m.Path = in(m.Path)
	if m.File != "" {
		m.File = in(m.File)
	} else {
		m.Dir = in(m.Dir)
	}
	for i := range m.Functions {
		m.Functions[i].File = in(m.Functions[i].File)
	}
	for i := range m.Types {
		m.Types[i].File = in(m.Types[i].File)
	}
	for i := range m.Unread {
		m.Unread[i].File = in(m.Unread[i].File)
	}
	if !s.Lang.FileIDs {
		return
	}
	m.ID = in(m.ID)
	for i := range m.Imports {
		if m.Imports[i].Project {
			m.Imports[i].To = in(m.Imports[i].To)
		}
	}
}

// Placed puts a coverage report read in the source's folder into the repo.
func (s Source) Placed(cov metrics.Coverage) metrics.Coverage {
	if s.Root == "" {
		return cov
	}
	out := metrics.Coverage{Files: map[string]bool{}, Units: make([]metrics.Unit, len(cov.Units))}
	for f := range cov.Files {
		out.Files[path.Join(s.Root, f)] = true
	}
	for i, u := range cov.Units {
		u.File = path.Join(s.Root, u.File)
		out.Units[i] = u
	}
	return out
}

// PlacedMutants puts a mutation report read in the source's folder into the
// repo.
func (s Source) PlacedMutants(report metrics.Mutations) metrics.Mutations {
	if s.Root == "" {
		return report
	}
	out := metrics.Mutations{Mutants: make([]metrics.Mutant, len(report.Mutants)), Unjudged: report.Unjudged, Skipped: report.Skipped}
	for i, m := range report.Mutants {
		m.File = path.Join(s.Root, m.File)
		out.Mutants[i] = m
	}
	return out
}

// Merge joins the scans of several sources, given in the same order, into
// one. The scans are changed where a module has to be told apart:
//
//   - A module two sources both scanned, the same file or folder, is kept
//     once.
//   - Two different modules with one ID, as two Go modules both called
//     "app" have, are told apart: the later one has its source's folder
//     added to its ID, in its own scan too, so that each is scored by itself.
//   - Two modules on one place in the folder tree, as a Go package "page"
//     and a file "page.ts" beside it are, both show: the one with a file
//     goes by its file name. One scan can have two there as well, when
//     the repo's root module has the name of a folder or a file beside it:
//     a note says where a root module that made way went. It makes way
//     for a folder with no module of its own too, or it would be drawn as
//     that folder's.
//   - An import one source could only call a library is pointed at the
//     module it means when another source has it: a Go import path that is
//     a module's ID, or a package name another source goes by.
func Merge(sources []Source, scans []*facts.Scan) facts.Scan {
	places := &tree{at: map[string]int{}, folders: topFolders(scans)}
	if len(scans) == 1 {
		s := scans[0]
		for i := range s.Modules {
			s.Notes = append(s.Notes, places.settle(s.Modules, i)...)
		}
		return *s
	}
	out := facts.Scan{Modules: []facts.Module{}}
	var names []string
	ids := map[string]int{}
	packages := map[string]string{}
	for i, s := range scans {
		names = append(names, s.Lang)
		out.Notes = append(out.Notes, s.Notes...)
		if n := tellApart(s, sources[i], ids, out.Modules); n > 0 {
			out.Notes = append(out.Notes, fmt.Sprintf("%d module%s of %s share an ID with another source's and have %q added to theirs.",
				n, plural(n), sources[i].Label(), " ("+sources[i].Root+")"))
		}
		for name, dir := range s.Packages {
			packages[name] = dir
		}
		for _, m := range s.Modules {
			if _, twice := ids[m.ID]; twice {
				continue // the same module, scanned by two sources
			}
			ids[m.ID] = len(out.Modules)
			m.Imports = append([]facts.Import{}, m.Imports...)
			out.Modules = append(out.Modules, m)
			out.Notes = append(out.Notes, places.settle(out.Modules, len(out.Modules)-1)...)
		}
	}
	for i := range out.Modules {
		point(&out.Modules[i], ids, packages)
	}
	out.Lang = strings.Join(names, "+")
	return out
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// tellApart gives the modules of s whose ID an earlier source's different
// module already has a new one, with the source's folder added, and points
// the imports within s at it. It returns how many it renamed.
func tellApart(s *facts.Scan, src Source, ids map[string]int, merged []facts.Module) int {
	renamed := map[string]string{}
	for _, m := range s.Modules {
		if i, taken := ids[m.ID]; taken && merged[i].Source() != m.Source() {
			renamed[m.ID] = m.ID + " (" + src.Root + ")"
		}
	}
	if len(renamed) == 0 {
		return 0
	}
	for i := range s.Modules {
		renameIn(&s.Modules[i], renamed)
	}
	return len(renamed)
}

// renameIn gives m its new ID when it has one, and points what it imports
// and what its types and functions use at the new IDs of the others.
func renameIn(m *facts.Module, renamed map[string]string) {
	if to, ok := renamed[m.ID]; ok {
		m.ID = to
	}
	for j := range m.Imports {
		if to, ok := renamed[m.Imports[j].To]; ok && m.Imports[j].Project {
			m.Imports[j].To = to
		}
	}
	rename(m.FuncUses, renamed)
	for _, t := range m.Types {
		rename(t.Uses, renamed)
	}
}

// rename points the uses of a renamed module's types at its new ID.
func rename(refs []facts.TypeRef, renamed map[string]string) {
	for i := range refs {
		if to, ok := renamed[refs[i].Module]; ok {
			refs[i].Module = to
		}
	}
}

// tree is the folder tree as the modules are settled in it: the module at
// each place, by its index, and the names at the top that are folders,
// having modules below them. The folders are told once, before any module
// is settled: settling changes only the last part of a place.
type tree struct {
	at      map[string]int
	folders map[string]bool
}

// topFolders is the names at the top of the tree that modules sit below.
func topFolders(scans []*facts.Scan) map[string]bool {
	folders := map[string]bool{}
	for _, s := range scans {
		for _, m := range s.Modules {
			if top, _, below := strings.Cut(m.Path, "/"); below {
				folders[top] = true
			}
		}
	}
	return folders
}

// settle finds the module at index i a place of its own in the folder
// tree. When another module has its place, one of the two gives way and
// goes by something else it has. The repo's root module gives way to a
// folder of its name before any module comes for the place: it is not in
// that folder, and would be drawn as the folder's own module.
func (t *tree) settle(modules []facts.Module, i int) (notes []string) {
	m := &modules[i]
	if m.Path == "" && t.folders[m.Name] {
		return t.move(m, i, namesFolder)
	}
	j, taken := t.at[m.Place()]
	if !taken {
		t.at[m.Place()] = i
		return nil
	}
	if other := &modules[j]; givesWay(other, m) {
		t.at[m.Place()] = i
		m, i = other, j
	}
	return t.move(m, i, sharesPlace)
}

// What the repo's root module made way for, and what it goes by.
const (
	sharesPlace = "The repo's top module shares the place %[1]q with another module, and goes by %[2]q, on the page and in the policy, where %[1]q no longer means it."
	namesFolder = "The repo's top module has the name of the folder %[1]q, and goes by %[2]q, on the page and in the policy, where %[1]q no longer means it."
)

// move gives a module that has to make way another place. The repo's root
// module is the one a policy is most likely to name, so when it is the
// one, a note says why it moved and what it goes by.
func (t *tree) move(m *facts.Module, i int, why string) (notes []string) {
	root, was := m.Path == "", m.Place()
	aside(m)
	t.claim(m, i)
	if !root {
		return nil
	}
	return []string{fmt.Sprintf(why, was, m.Place())}
}

// givesWay is whether the module that has a place gives it up to the one
// that comes for it, and not the other way round. The one with the
// lesser standing does. Of two that stand alike the one with a file does,
// and of two with a file, or two with none, the one that came later.
func givesWay(has, comes *facts.Module) bool {
	if h, c := standing(has), standing(comes); h != c {
		return h < c
	}
	return has.File != "" && comes.File == ""
}

// How well a module stands on its place, the best last.
const (
	asFile   = iota // a plain file has its file's name to go by instead
	asRoot          // the repo's root module has only its name, and a policy may have it by that
	asFolder        // a folder's place is its path, with what is in the folder below it
)

// standing is how well a module stands on its place: as a folder, which a
// Go package is, the file that stands for one, and the file that stands
// for a package in one; as the repo's root module; or as a plain file.
func standing(m *facts.Module) int {
	switch {
	case m.Path == "":
		return asRoot
	case m.File == "" || standsForFolder(m.File) || standsForPackage(m):
		return asFolder
	}
	return asFile
}

// standsForPackage is whether a module is the one a Rust scan has on a
// package's folder, where that is not the repo's: a lib.rs in the folder
// its place is. A lib.rs deeper in a crate has a place that ends in "lib".
func standsForPackage(m *facts.Module) bool {
	return path.Base(m.File) == "lib.rs" && strings.HasPrefix(m.File, m.Path+"/")
}

// aside gives a module that has to leave its place one by something else
// it has. One with a file goes by its place and the file's extension, as
// "page.ts" beside a package "page"; the root module, whose place says
// nothing of its file, by the file's own name, as "__init__.py", and with
// no file by its name and "(root)". Any other is left for claim to number.
func aside(m *facts.Module) {
	switch root := m.Path == ""; {
	case root && m.File != "":
		m.Path = path.Base(m.File)
	case root:
		m.Path = m.Name + " (root)"
	case m.File != "":
		m.Path = m.Place() + path.Ext(m.File)
	}
}

// claim takes the module's place for it, numbering the module while the
// place is another's.
func (t *tree) claim(m *facts.Module, i int) {
	base := m.Place()
	for n := 2; ; n++ {
		if _, taken := t.at[m.Place()]; !taken {
			break
		}
		m.Path = fmt.Sprintf("%s (%d)", base, n)
	}
	t.at[m.Place()] = i
}

// Where a package keeps the file other code gets when it imports the
// package by name, and the extensions that file may have.
var (
	entries    = []string{"src/index", "index", "src/main", "lib/index"}
	extensions = []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}
)

// point turns the library imports of m that mean a module of the merged
// repo into project imports of that module.
func point(m *facts.Module, ids map[string]int, packages map[string]string) {
	for i := range m.Imports {
		imp := &m.Imports[i]
		if imp.Project || imp.Std {
			continue
		}
		if _, ok := ids[imp.To]; ok && imp.To != m.ID {
			imp.Project, imp.Module = true, ""
			continue
		}
		dir, ok := packages[imp.To]
		if !ok {
			continue
		}
		for _, id := range candidates(dir) {
			if _, ok := ids[id]; ok && id != m.ID {
				imp.To, imp.Project, imp.Module = id, true, ""
				break
			}
		}
	}
}

func candidates(dir string) []string {
	var out []string
	for _, entry := range entries {
		for _, ext := range extensions {
			out = append(out, path.Join(dir, entry)+ext)
		}
	}
	return out
}

// ByName returns the language called name.
func ByName(name string, langs []Language) (Language, error) {
	var names []string
	for _, l := range langs {
		if l.Name == name {
			return l, nil
		}
		names = append(names, l.Name)
	}
	return Language{}, fmt.Errorf("unknown language %q (choose %s)", name, strings.Join(names, ", "))
}

// RunScript runs `<interpreter> - <root>` with script on standard input and
// decodes the scan facts it prints. Nothing is written to disk. The script
// runs inside root, so it is handed root as an absolute path.
func RunScript(interpreter string, script io.Reader, root string) (facts.Scan, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return facts.Scan{}, err
	}
	if _, err := exec.LookPath(interpreter); err != nil {
		return facts.Scan{}, &facts.MissingToolError{Tool: interpreter}
	}
	cmd := exec.Command(interpreter, "-", root)
	cmd.Dir = root
	cmd.Stdin = script
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return facts.Scan{}, fmt.Errorf("%s scanner failed (%v): %s", interpreter, err, strings.TrimSpace(errOut.String()))
	}
	var scan facts.Scan
	if err := json.Unmarshal(out.Bytes(), &scan); err != nil {
		return facts.Scan{}, fmt.Errorf("%s scanner printed unreadable JSON: %w", interpreter, err)
	}
	return scan, nil
}

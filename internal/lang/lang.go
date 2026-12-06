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

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// Language is everything umlv knows about one language.
type Language struct {
	Name    string
	Markers []string
	Scan    func(root string) (facts.Scan, error)
	// Coverage is the command that runs the repo's tests and writes a report.
	Coverage func(root string) metrics.Command
	// Read turns that report into coverage units.
	Read func(report []byte, root string, scan facts.Scan) (metrics.Coverage, error)
	// CoverageHint says what to install when no report appears.
	CoverageHint string
	// FileIDs says the scanner names modules by their file, relative to the
	// folder it scanned, so a source in a sub-folder has to place them in
	// the repo. Go names packages by import path, which needs no placing.
	FileIDs bool
}

var ErrNoLanguage = errors.New("no language recognised")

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

// Folders that hold other people's code, build output or test data, where a
// marker file does not make a source.
var notSources = map[string]bool{
	"node_modules": true, "vendor": true, "third_party": true, "testdata": true, "dist": true, "build": true,
	"out": true, "target": true, "coverage": true, "__pycache__": true, "venv": true, "env": true, "site-packages": true,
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
func subFolders(dir string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() && !notSources[name] && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_") {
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
func (s Source) Scan(repo string) (facts.Scan, error) {
	scan, err := s.Lang.Scan(filepath.Join(repo, filepath.FromSlash(s.Root)))
	if err != nil {
		return facts.Scan{}, err
	}
	for i := range scan.Modules {
		scan.Modules[i].Lang = s.Lang.Name
		if s.Root != "" {
			s.place(&scan.Modules[i])
		}
	}
	return scan, nil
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

// Merge joins the scans of several sources into one. A module two sources
// both found is kept once. When two modules would sit in the same place in
// the folder tree, as a Go package "page" and a file "page.ts" beside it
// would, the one with a file goes by its file name instead.
func Merge(scans []facts.Scan) facts.Scan {
	if len(scans) == 1 {
		return scans[0]
	}
	out := facts.Scan{Modules: []facts.Module{}}
	var names []string
	ids, places := map[string]bool{}, map[string]int{}
	for _, s := range scans {
		names = append(names, s.Lang)
		out.Notes = append(out.Notes, s.Notes...)
		for _, m := range s.Modules {
			if ids[m.ID] {
				continue
			}
			ids[m.ID] = true
			if i, taken := places[m.Place()]; taken {
				if m.File != "" {
					m.Path = m.File
				} else if other := &out.Modules[i]; other.File != "" {
					delete(places, other.Place())
					other.Path = other.File
					places[other.Place()] = i
				}
			}
			places[m.Place()] = len(out.Modules)
			out.Modules = append(out.Modules, m)
		}
	}
	out.Lang = strings.Join(names, "+")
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

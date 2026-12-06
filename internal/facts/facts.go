// Package facts is the vocabulary every other package shares: what a scanner
// reports, the scores computed from coverage, and the page data embedded in
// index.html and written to data.json.
package facts

import "fmt"

// Import is one import of a module, as a scanner reports it. A project import
// names another module's ID in To; anything else is a library or the standard
// library, named by its import path and, when the scanner knows it, its
// package name in Module. Kind says what more than importing the module
// does with a project module: Inherits when a class or interface here
// extends one from there, Implements when it implements an interface from
// there; Inherits when it does both.
type Import struct {
	To      string `json:"to"`
	Project bool   `json:"project"`
	Std     bool   `json:"std,omitempty"`
	Module  string `json:"module,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

// The kinds of import that are more than an import.
const (
	Inherits   = "inherits"
	Implements = "implements"
)

// Function is one function or method. CoverStart and CoverCol, when set, are
// where its body starts: coverage before that point belongs to the
// declaration, not the body. Exported means code outside its module can
// call it by name.
type Function struct {
	Name       string `json:"name"`
	File       string `json:"file"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	CoverStart int    `json:"cover_start,omitempty"`
	CoverCol   int    `json:"cover_col,omitempty"`
	CC         int    `json:"cc"`
	Exported   bool   `json:"exported,omitempty"`
}

// Module is the unit a language imports. ID is what imports point at; Path
// is its place in the folder tree ("" for the repo's root module). Lang is
// the language it is written in, filled in once its source is known.
type Module struct {
	ID        string     `json:"ns"`
	Lang      string     `json:"lang,omitempty"`
	Path      string     `json:"path"`
	Name      string     `json:"name"`
	File      string     `json:"file,omitempty"`
	Dir       string     `json:"dir,omitempty"`
	Imports   []Import   `json:"imports"`
	Functions []Function `json:"functions"`
}

// Source is the repo-relative path a source link should open: the module's
// file, or for a Go package its directory.
func (m Module) Source() string {
	if m.File != "" {
		return m.File
	}
	return m.Dir
}

// Place is the module's path in the folder tree. The repo's root module has
// an empty Path and goes under its name.
func (m Module) Place() string {
	if m.Path == "" {
		return m.Name
	}
	return m.Path
}

// Scan is everything one scanner reports about a repo. Packages, when a
// scanner knows them, are the names code elsewhere imports its folders by:
// a package name, and the folder it stands for.
type Scan struct {
	Lang     string            `json:"lang"`
	Prefix   string            `json:"prefix"`
	Modules  []Module          `json:"modules"`
	Notes    []string          `json:"notes,omitempty"`
	Packages map[string]string `json:"packages,omitempty"`
}

// Grade is a module's lamp.
type Grade string

const (
	Green Grade = "green"
	Amber Grade = "amber"
	Red   Grade = "red"
	Unlit Grade = "unlit"
)

// Stats summarises a module's measured CRAP scores.
type Stats struct {
	Mu    float64 `json:"mu"`
	Sigma float64 `json:"sigma"`
	Max   float64 `json:"max"`
}

// FunctionScore is one measured function.
type FunctionScore struct {
	Coverage float64
	CRAP     float64
}

// ModuleScore is one module with at least one measured function, or with no
// functions at all (Stats is then nil). Functions is keyed by function name;
// a function missing from it was not measured.
type ModuleScore struct {
	Grade     Grade
	Stats     *Stats
	Functions map[string]FunctionScore
}

// Scores is keyed by module ID. A module missing from it is unlit.
type Scores map[string]ModuleScore

// Page is the document embedded in index.html and written to data.json.
// model.js is its only reader in the page. Levels is how many levels the
// policy's dependency rule has, 0 when it has none.
type Page struct {
	Repo         string            `json:"repo"`
	ScannedAt    string            `json:"scannedAt"`
	CoverageAt   string            `json:"coverageAt,omitempty"`
	EditorPrefix string            `json:"editorPrefix"`
	Bands        map[string]string `json:"bands,omitempty"`
	Levels       int               `json:"levels,omitempty"`
	Modules      []PageModule      `json:"modules"`
	Folders      Folders           `json:"folders"`
	Libraries    []Library         `json:"libraries"`
	Notes        []string          `json:"notes,omitempty"`
}

// PageModule is a module as the page sees it. Tree is its folder path, ending
// with its own name; Uses holds module IDs and library IDs ("lib:<name>").
// Level is its place in the policy's levels, 1 for the outermost and 0 when
// the policy does not rank it; Breaks holds the modules in Uses that sit in
// an outer level, which the dependency rule forbids. Kinds says which of
// Uses it inherits from or implements, by module ID.
type PageModule struct {
	ID        string            `json:"id"`
	Lang      string            `json:"lang,omitempty"`
	Tree      []string          `json:"tree"`
	Name      string            `json:"name"`
	Source    string            `json:"source"`
	Grade     Grade             `json:"grade"`
	Stats     *Stats            `json:"stats,omitempty"`
	Level     int               `json:"level,omitempty"`
	Functions []PageFunction    `json:"functions"`
	Uses      []string          `json:"uses"`
	Breaks    []string          `json:"breaks,omitempty"`
	Kinds     map[string]string `json:"kinds,omitempty"`
}

// PageFunction is a function as the page sees it; Coverage and CRAP are
// absent when it was not measured.
type PageFunction struct {
	Name     string   `json:"name"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Exported bool     `json:"exported"`
	CC       int      `json:"cc"`
	Coverage *float64 `json:"coverage,omitempty"`
	CRAP     *float64 `json:"crap,omitempty"`
}

// FolderScore is a folder's grade, pooled over every measured function under
// it, its own module's included. Functions counts that pool.
type FolderScore struct {
	Grade     Grade  `json:"grade"`
	Stats     *Stats `json:"stats"`
	Functions int    `json:"functions"`
}

// Folders is keyed by folder path ("orders", "orders/cart"). A folder
// missing from it has nothing measured under it and is unlit.
type Folders map[string]FolderScore

// Library is an outside library drawn as an oval.
type Library struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MissingToolError means a program umlv needs to run is not installed.
type MissingToolError struct{ Tool string }

func (e *MissingToolError) Error() string {
	return fmt.Sprintf("%s is not installed or not on PATH", e.Tool)
}

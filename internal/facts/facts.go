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
// call it by name. Blank, where a scanner tells, are its lines that hold no
// code, empty or all comment, in rising order: no coverage is counted there.
type Function struct {
	Name       string `json:"name"`
	File       string `json:"file"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	CoverStart int    `json:"cover_start,omitempty"`
	CoverCol   int    `json:"cover_col,omitempty"`
	CC         int    `json:"cc"`
	Exported   bool   `json:"exported,omitempty"`
	Blank      []int  `json:"blank,omitempty"`
}

// TypeRef is a project type that a type, or a module's functions, name or
// are built on: the module that declares it and its name there. Kind is
// Implements when the type has every method the interface it points at asks
// for, Inherits when it is an interface that embeds that one, and empty when
// it only names the type.
type TypeRef struct {
	Module string `json:"module"`
	Type   string `json:"type"`
	Kind   string `json:"kind,omitempty"`
}

// Type is a type a module declares at its top level, where a scanner reports
// them. Its methods are the module's functions named "<Name>.<method>".
type Type struct {
	Name      string    `json:"name"`
	Interface bool      `json:"interface,omitempty"`
	File      string    `json:"file"`
	Line      int       `json:"line"`
	Uses      []TypeRef `json:"uses,omitempty"`
}

// Unread is a source file a scanner could not read as code, and why, in its
// parser's own words. Line is where the parser gave up, 0 when it does not
// say.
type Unread struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Why  string `json:"why,omitempty"`
}

// Module is the unit a language imports. ID is what imports point at; Path
// is its place in the folder tree ("" for the repo's root module, which
// goes by its name: see Place). Lang is
// the language it is written in, filled in once its source is known. Types
// are the types it declares and FuncUses what its functions on no type use,
// when its scanner reads types. Unread are the files of the module that
// its scanner could not read as code: none of their functions is in
// Functions, so the functions that are there are not all it has.
type Module struct {
	ID        string     `json:"ns"`
	Lang      string     `json:"lang,omitempty"`
	Path      string     `json:"path"`
	Name      string     `json:"name"`
	File      string     `json:"file,omitempty"`
	Dir       string     `json:"dir,omitempty"`
	Imports   []Import   `json:"imports"`
	Functions []Function `json:"functions"`
	Types     []Type     `json:"types,omitempty"`
	FuncUses  []TypeRef  `json:"func_uses,omitempty"`
	Unread    []Unread   `json:"unread,omitempty"`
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
// an empty Path and goes under its name, unless a scan has a folder of that
// name: lang.Merge then gives it a Path of its own.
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

// Mutants counts the mutants a mutation tool made of some code, by how each
// ended: killed by a test, survived every test that ran it, or made in code
// that no test runs, where nothing could kill it. A mutant the tool could
// not judge, as when its tests timed out, is in none of the three.
type Mutants struct {
	Killed    int `json:"killed"`
	Survived  int `json:"survived"`
	Uncovered int `json:"uncovered"`
}

// Total is how many mutants were judged.
func (m Mutants) Total() int { return m.Killed + m.Survived + m.Uncovered }

// Plus is the mutants of m and of o together.
func (m Mutants) Plus(o Mutants) Mutants {
	return Mutants{m.Killed + o.Killed, m.Survived + o.Survived, m.Uncovered + o.Uncovered}
}

// Mutation is the second lamp of a module, a type or a folder: its grade on
// the share of its mutants that were killed, and the mutants it was read
// from. A green one with no mutants has no functions to make any of.
type Mutation struct {
	Grade Grade `json:"grade"`
	Mutants
}

// Mutated is what the mutation reports say of a scan: the judged mutants of
// each function, by module ID and then by the function's name. A module of
// a source with no report is missing from it, and a function with no judged
// mutant is missing from its module's.
type Mutated map[string]map[string]Mutants

// Page is the document embedded in index.html and written to data.json.
// model.js is its only reader in the page. Levels is how many levels the
// policy's dependency rule has, 0 when it has none. Proposals are the
// policy's other ways to group the modules, each a tree of its own. Stale
// is the files that hold something else than they did when the tests that
// wrote their coverage report ran: the report tells lines by number, so
// their functions are left unmeasured until the tests run again, and
// nothing that has one of them is graded. StaleKnown is whether umlv can
// tell them at all: it can for a report it saw written, having run the
// tests itself, and then a page with no Stale has nothing changed. Mutation
// is absent until a mutation report is read, and with it every second lamp.
type Page struct {
	Repo         string            `json:"repo"`
	ScannedAt    string            `json:"scannedAt"`
	CoverageAt   string            `json:"coverageAt,omitempty"`
	Stale        []string          `json:"stale,omitempty"`
	StaleKnown   bool              `json:"staleKnown,omitempty"`
	EditorPrefix string            `json:"editorPrefix"`
	Bands        map[string]string `json:"bands,omitempty"`
	Mutation     *PageMutation     `json:"mutation,omitempty"`
	Levels       int               `json:"levels,omitempty"`
	Modules      []PageModule      `json:"modules"`
	Folders      Folders           `json:"folders"`
	Libraries    []Library         `json:"libraries"`
	Proposals    []Proposal        `json:"proposals,omitempty"`
	Notes        []string          `json:"notes,omitempty"`
}

// PageMutation is what the page says of the mutation reports behind its
// second lamps. At is when the oldest of them was written. Stale and
// StaleKnown are as the Page's own, of the files that hold something else
// than they did when the mutation tool ran: a mutant is told by its line,
// so their functions have none until the tool runs again, and nothing that
// has one of them has a second lamp lit. Bands describes each grade's
// cut-off on the share of mutants killed, for the card.
type PageMutation struct {
	At         string            `json:"at"`
	Stale      []string          `json:"stale,omitempty"`
	StaleKnown bool              `json:"staleKnown,omitempty"`
	Bands      map[string]string `json:"bands"`
}

// PageModule is a module as the page sees it. Tree is its folder path, ending
// with its own name; Uses holds module IDs and library IDs ("lib:<name>").
// Level is its place in the policy's levels, 1 for the outermost and 0 when
// the policy does not rank it; Breaks holds the modules in Uses that sit in
// an outer level, which the dependency rule forbids. Kinds says which of
// Uses it inherits from or implements, by module ID. Types are the types it
// declares, and Funcs its functions that are no type's methods; both are
// absent for a module whose scanner reads no types, or that declares none.
// Unread are its files that could not be read as code. Their functions are
// not in Functions, so a module that has one is not graded, and nor are its
// types: the functions left would pass for all of them. Mutation is its
// second lamp, absent when that is unlit: its source has no mutation
// report, a file of it has changed since the mutation tool ran or could not
// be read as code, or none of its functions has a judged mutant.
type PageModule struct {
	ID        string            `json:"id"`
	Lang      string            `json:"lang,omitempty"`
	Tree      []string          `json:"tree"`
	Name      string            `json:"name"`
	Source    string            `json:"source"`
	Grade     Grade             `json:"grade"`
	Stats     *Stats            `json:"stats,omitempty"`
	Mutation  *Mutation         `json:"mutation,omitempty"`
	Level     int               `json:"level,omitempty"`
	Functions []PageFunction    `json:"functions"`
	Uses      []string          `json:"uses"`
	Breaks    []string          `json:"breaks,omitempty"`
	Kinds     map[string]string `json:"kinds,omitempty"`
	Types     []PageType        `json:"types,omitempty"`
	Funcs     *PageFuncs        `json:"funcs,omitempty"`
	Unread    []Unread          `json:"unread,omitempty"`
}

// PageType is a type as the page sees it. Its methods are the module's
// functions named "<Name>.<method>", and its grade is theirs: unlit when the
// module was not measured or none of them was, green with no stats when it
// has none. Mutation is its second lamp, read from the mutants of those
// methods as a module's is from its functions'. Uses holds the types of
// modules on the page that it names, implements or embeds.
type PageType struct {
	Name      string    `json:"name"`
	Interface bool      `json:"interface,omitempty"`
	File      string    `json:"file"`
	Line      int       `json:"line"`
	Grade     Grade     `json:"grade"`
	Stats     *Stats    `json:"stats,omitempty"`
	Mutation  *Mutation `json:"mutation,omitempty"`
	Uses      []TypeRef `json:"uses,omitempty"`
}

// PageFuncs is the functions of a module that are no type's methods, taken
// together: their grade, their second lamp, and the types they name.
type PageFuncs struct {
	Grade    Grade     `json:"grade"`
	Stats    *Stats    `json:"stats,omitempty"`
	Mutation *Mutation `json:"mutation,omitempty"`
	Uses     []TypeRef `json:"uses,omitempty"`
}

// PageFunction is a function as the page sees it; Coverage and CRAP are
// absent when it was not measured, and Mutants when it has no judged mutant.
type PageFunction struct {
	Name     string   `json:"name"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Exported bool     `json:"exported"`
	CC       int      `json:"cc"`
	Coverage *float64 `json:"coverage,omitempty"`
	CRAP     *float64 `json:"crap,omitempty"`
	Mutants  *Mutants `json:"mutants,omitempty"`
}

// FolderScore is a folder's grade, pooled over every measured function under
// it, its own module's included. Functions counts that pool. Mutation is its
// second lamp, pooled over the judged mutants of every function under it. A
// folder can have either without the other: with no first lamp its Grade is
// unlit and it has no Stats.
type FolderScore struct {
	Grade     Grade     `json:"grade"`
	Stats     *Stats    `json:"stats"`
	Functions int       `json:"functions"`
	Mutation  *Mutation `json:"mutation,omitempty"`
}

// Folders is keyed by folder path ("orders", "orders/cart"). A folder
// missing from it has both lamps unlit. A lamp is unlit when nothing under
// the folder was measured for it, or a file under it has changed since the
// run behind that lamp or could not be read as code.
type Folders map[string]FolderScore

// Regrouping is a proposal of the policy, resolved against a scan: the
// place it gives each module it moves, and the modules it leaves out, both
// by module ID. ID is its name as a link carries it.
type Regrouping struct {
	ID, Name string
	Places   map[string]string
	Omit     map[string]bool
}

// Proposal is another way to group the page's modules into folders, one the
// code does not have. Trees gives each module it moves its folder path
// there and Omit names the modules it leaves out, both by module ID;
// Folders are the grades of the folders it makes.
type Proposal struct {
	ID      string              `json:"id"`
	Name    string              `json:"name"`
	Trees   map[string][]string `json:"trees"`
	Omit    []string            `json:"omit,omitempty"`
	Folders Folders             `json:"folders"`
}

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

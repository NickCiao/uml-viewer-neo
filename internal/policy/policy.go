// Package policy reads and writes .umlv/policy.toml: the one file in .umlv/
// that belongs to the user. umlv writes it once and never overwrites it.
package policy

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"uml-viewer-neo/internal/facts"
)

const File = ".umlv/policy.toml"

type Policy struct {
	Libraries []string   `toml:"libraries"`
	Omit      []string   `toml:"omit"`
	Levels    [][]string `toml:"levels"`
	Editor    string     `toml:"editor"`
	Coverage  struct {
		Command []string `toml:"command"`
		Report  string   `toml:"report"`
	} `toml:"coverage"`
}

// Default is the policy written on a repo's first scan.
func Default(scan facts.Scan) Policy {
	return Policy{Libraries: TopLibraries(scan, 8), Editor: "vscode"}
}

// TopLibraries returns the n outside libraries imported by the most modules,
// most first, ties by name.
func TopLibraries(scan facts.Scan, n int) []string {
	count := map[string]int{}
	for _, m := range scan.Modules {
		seen := map[string]bool{}
		for _, imp := range m.Imports {
			if imp.Project || imp.Std {
				continue
			}
			name := imp.Module
			if name == "" {
				name = imp.To
			}
			if !seen[name] {
				seen[name] = true
				count[name]++
			}
		}
	}
	names := make([]string, 0, len(count))
	for name := range count {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if count[names[i]] != count[names[j]] {
			return count[names[i]] > count[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > n {
		names = names[:n]
	}
	return names
}

// Write writes p to root's policy file, with comments explaining each key.
func Write(root string, p Policy) error {
	path := filepath.Join(root, File)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	text := "# umlv policy. Written once; edit freely, umlv never overwrites it.\n\n" +
		"# Outside libraries drawn as ovals. A name also covers its sub-packages.\n" +
		"libraries = " + list(p.Libraries) + "\n\n" +
		"# Folders or modules to leave out of the diagram and its grades, named as\n" +
		"# the page names them (\"orders/legacy\") or, when no box goes by that\n" +
		"# name, by their path in the repo (\"src/generated\"). Each also covers\n" +
		"# everything inside it.\n" +
		"omit = " + list(p.Omit) + "\n\n" +
		"# The dependency rule. List the levels from the outside in: entry points\n" +
		"# first, the core last, each a list of folders or modules named as omit\n" +
		"# names them. An import may point down the list or stay in its level; one\n" +
		"# that points back up is drawn red and dashed.\n" +
		"# levels = [[\"cmd\"], [\"app\", \"web\"], [\"domain\"]]\n\n" +
		"# Editor for source links: \"vscode\" or \"cursor\".\n" +
		"editor = " + strconv.Quote(p.Editor) + "\n\n" +
		"# To replace the language's coverage command, uncomment and edit.\n" +
		"# {report} in the command becomes the report path.\n" +
		"# [coverage]\n# command = [\"make\", \"cover\"]\n# report = \"build/cover.out\"\n"
	return os.WriteFile(path, []byte(text), 0o644)
}

func list(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// Load reads root's policy. A missing file is not an error: ok is false.
func Load(root string) (p Policy, ok bool, err error) {
	path := filepath.Join(root, File)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return Policy{}, false, nil
	}
	if _, err := toml.DecodeFile(path, &p); err != nil {
		var perr toml.ParseError
		if errors.As(err, &perr) {
			return Policy{}, true, fmt.Errorf("%s:%d: %s", path, perr.Position.Line, perr.Message)
		}
		return Policy{}, true, fmt.Errorf("%s: %w", path, err)
	}
	if p.Editor == "" {
		p.Editor = "vscode"
	}
	if p.Editor != "vscode" && p.Editor != "cursor" {
		return Policy{}, true, fmt.Errorf("%s: editor must be \"vscode\" or \"cursor\", not %q", path, p.Editor)
	}
	if twice := repeated(p.Levels); twice != "" {
		return Policy{}, true, fmt.Errorf("%s: levels names %q twice; a folder or module belongs to one level", path, twice)
	}
	return p, true, nil
}

// repeated is the first name that levels lists more than once, however it is
// written, or "".
func repeated(levels [][]string) string {
	seen := map[string]bool{}
	for _, level := range levels {
		for _, e := range entries(level) {
			if seen[e.path] {
				return e.raw
			}
			seen[e.path] = true
		}
	}
	return ""
}

// EditorPrefix is the start of a source link: append a repo-relative path,
// then ":<line>".
func (p Policy) EditorPrefix(root string) string {
	return p.Editor + "://file" + (&url.URL{Path: filepath.ToSlash(root)}).EscapedPath() + "/"
}

// OmitFrom leaves out the modules the omit list names; an entry also covers
// what is under it. Notes say how many were left out and name any entry that
// matched nothing, which is most likely a typo.
func (p Policy) OmitFrom(scan facts.Scan) facts.Scan {
	list := entries(p.Omit)
	if len(list) == 0 {
		return scan
	}
	drop := make([]bool, len(scan.Modules))
	var unmatched []string
	for _, e := range list {
		path, found := reading(scan.Modules, e), false
		for i, m := range scan.Modules {
			if within(path(m), e.path) {
				drop[i], found = true, true
			}
		}
		if !found {
			unmatched = append(unmatched, fmt.Sprintf("Nothing matches %q under omit in %s.", e.raw, File))
		}
	}
	kept := []facts.Module{}
	for i, m := range scan.Modules {
		if !drop[i] {
			kept = append(kept, m)
		}
	}
	notes := append([]string{}, scan.Notes...)
	if n := len(scan.Modules) - len(kept); n > 0 {
		notes = append(notes, fmt.Sprintf("Left out %d module%s named under omit in %s.", n, plural(n), File))
	}
	scan.Modules, scan.Notes = kept, append(notes, unmatched...)
	return scan
}

// Ranked gives every module the levels list covers its level, 1 for the
// first, outermost one, keyed by module ID. The most specific entry wins, so
// "internal/policy" can sit in another level than "internal". The scan it
// returns has a note for each entry that matched nothing.
func (p Policy) Ranked(scan facts.Scan) (facts.Scan, map[string]int) {
	ranks, depth := map[string]int{}, map[string]int{}
	notes := append([]string{}, scan.Notes...)
	for i, level := range p.Levels {
		for _, e := range entries(level) {
			path, found := reading(scan.Modules, e), false
			for _, m := range scan.Modules {
				if !within(path(m), e.path) {
					continue
				}
				found = true
				if len(e.path) > depth[m.ID] {
					ranks[m.ID], depth[m.ID] = i+1, len(e.path)
				}
			}
			if !found {
				notes = append(notes, fmt.Sprintf("Nothing matches %q under levels in %s.", e.raw, File))
			}
		}
	}
	if len(notes) > len(scan.Notes) {
		scan.Notes = notes
	}
	return scan, ranks
}

// entry is one folder or module the policy names: as written, and as a path
// without a leading "./" or surrounding slashes.
type entry struct{ raw, path string }

// entries drops empty names, which would otherwise cover the whole repo.
func entries(names []string) []entry {
	var out []entry
	for _, raw := range names {
		if path := strings.Trim(strings.TrimPrefix(raw, "./"), "/"); path != "" {
			out = append(out, entry{raw, path})
		}
	}
	return out
}

// reading is how e is compared with a module: with its place on the page
// when some box goes by e's name, else with its path in the repo, so a
// folder that could be named both ways is not taken twice.
func reading(modules []facts.Module, e entry) func(facts.Module) string {
	for _, m := range modules {
		if within(m.Place(), e.path) {
			return facts.Module.Place
		}
	}
	return facts.Module.Source
}

func within(path, entry string) bool {
	return path == entry || strings.HasPrefix(path, entry+"/")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

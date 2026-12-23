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
	Libraries []string `toml:"libraries"`
	Omit      []string `toml:"omit"`
	Levels    []Level  `toml:"levels"`
	Editor    string   `toml:"editor"`
	Coverage  struct {
		Command []string `toml:"command"`
		Report  string   `toml:"report"`
	} `toml:"coverage"`
	Sources   []Source   `toml:"sources"`
	Proposals []Proposal `toml:"proposals"`
}

// Source is one language to scan and the folder to scan it from, relative
// to the repo and "" for the repo itself. Command and Report, when set,
// replace that source's coverage command and report path.
type Source struct {
	Lang    string   `toml:"lang"`
	Root    string   `toml:"root"`
	Command []string `toml:"command"`
	Report  string   `toml:"report"`
}

// Level is one level of the dependency rule: the folders or modules in it.
type Level []string

var errLevels = errors.New(`levels must be a list of lists of names, such as [["cmd"], ["app", "web"], ["domain"]]`)

// UnmarshalTOML reads one level, so that a flat list of names, the likeliest
// slip, gets an answer a person can act on.
func (l *Level) UnmarshalTOML(v any) error {
	names, ok := v.([]any)
	if !ok {
		return errLevels
	}
	*l = Level{}
	for _, n := range names {
		name, ok := n.(string)
		if !ok {
			return errLevels
		}
		*l = append(*l, name)
	}
	return nil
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
		"# {report} in the command becomes the path to write the report to: in a\n" +
		"# folder of umlv's own, from which umlv moves it to report when the tests\n" +
		"# end, so that a page being served never reads half a report.\n" +
		"# [coverage]\n# command = [\"make\", \"cover\", \"OUT={report}\"]\n# report = \"build/cover.out\"\n\n" +
		"# What to scan. Left alone, umlv scans every language whose marker file\n" +
		"# (go.mod, package.json, pyproject.toml ...) it finds at the top of the\n" +
		"# repo, and in sub-folders for languages the top does not have. To choose\n" +
		"# yourself, list the sources; each may set its own coverage command and\n" +
		"# report, relative to its root.\n" +
		"# [[sources]]\n# lang = \"go\"\n# [[sources]]\n# lang = \"typescript\"\n# root = \"web\"\n\n" +
		"# Proposals: other ways to group the folders, to look at before any code\n" +
		"# is moved. The page lists each beside the diagram of the code as built.\n" +
		"# Under groups, a place in the proposal is given the folders or modules to\n" +
		"# put there, named as the page names them; what is inside each comes\n" +
		"# along. omit leaves modules out of this proposal only. Keep proposals\n" +
		"# last in this file: a key below [proposals.groups] is one of its groups.\n" +
		"# [[proposals]]\n# name = \"Shop as one component\"\n# omit = [\"report\"]\n" +
		"# [proposals.groups]\n# shop = [\"orders\", \"menu\"]\n# \"shop/pricing\" = [\"money\"]\n"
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
	meta, err := toml.DecodeFile(path, &p)
	if err != nil {
		var perr toml.ParseError
		if errors.As(err, &perr) {
			return Policy{}, true, fmt.Errorf("%s:%d: %s", path, perr.Position.Line, perr.Message)
		}
		return Policy{}, true, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		// a typo, or a key that landed below a [table] header and so inside that table
		return Policy{}, true, fmt.Errorf("%s: unknown key %q; a key written below a [table] header belongs to that table", path, unknown[0].String())
	}
	if err := p.check(); err != nil {
		return Policy{}, true, fmt.Errorf("%s: %w", path, err)
	}
	return p, true, nil
}

// umlv removes the old report before a test run, so a report path that left
// the folder could delete someone's file. Nor is the folder itself a report.
var errReport = errors.New("a coverage report must be a file inside the folder its tests run in")

// local is whether a report path is of a file inside the folder it is
// relative to.
func local(report string) bool {
	clean := filepath.ToSlash(filepath.Clean(report))
	return report == "" || (!filepath.IsAbs(report) && clean != "." && clean != ".." && !strings.HasPrefix(clean, "../"))
}

// tidy writes the root as a clean path with forward slashes, "" for the repo
// itself, and reports whether the source can be used.
func (s *Source) tidy() bool {
	outside := filepath.IsAbs(s.Root)
	if s.Root = strings.Trim(filepath.ToSlash(filepath.Clean(s.Root)), "/"); s.Root == "." {
		s.Root = ""
	}
	return s.Lang != "" && !outside && s.Root != ".." && !strings.HasPrefix(s.Root, "../")
}

// check fills in what the file left out and rejects what umlv cannot use.
func (p *Policy) check() error {
	if p.Editor == "" {
		p.Editor = "vscode"
	}
	if p.Editor != "vscode" && p.Editor != "cursor" {
		return fmt.Errorf("editor must be \"vscode\" or \"cursor\", not %q", p.Editor)
	}
	if err := p.checkSources(); err != nil {
		return err
	}
	if !local(p.Coverage.Report) {
		return errReport
	}
	p.Levels = filled(p.Levels)
	if twice := repeated(p.Levels); twice != "" {
		return fmt.Errorf("levels names %q in two levels; a folder or module belongs to one", twice)
	}
	return p.checkProposals()
}

// checkSources tidies each source and rejects one umlv cannot use, or one
// listed twice.
func (p *Policy) checkSources() error {
	listed := map[[2]string]bool{}
	for i := range p.Sources {
		src := &p.Sources[i]
		if !src.tidy() {
			return errors.New("each of sources needs a lang, and a root inside the repo")
		}
		if listed[[2]string{src.Lang, src.Root}] {
			return fmt.Errorf("sources lists %s at %q twice", src.Lang, src.Root)
		}
		listed[[2]string{src.Lang, src.Root}] = true
		if !local(src.Report) {
			return errReport
		}
	}
	return nil
}

// filled is levels without the empty ones, which would only shift the count.
func filled(levels []Level) []Level {
	var out []Level
	for _, level := range levels {
		if len(entries(level)) > 0 {
			out = append(out, level)
		}
	}
	return out
}

// repeated is the first name that two different levels list, however it is
// written, or "".
func repeated(levels []Level) string {
	seen := map[string]int{}
	for i, level := range levels {
		for _, e := range entries(level) {
			if at, ok := seen[e.path]; ok && at != i {
				return e.raw
			}
			seen[e.path] = i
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
	drop, unmatched := omitted(scan.Modules, list, "under omit in "+File)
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

// omitted marks the modules an omit list's entries name, with a note for
// each entry that names none. where says which list it is.
func omitted(modules []facts.Module, list []entry, where string) (drop []bool, unmatched []string) {
	drop = make([]bool, len(modules))
	for _, e := range list {
		path, _ := reading(modules, e)
		found := false
		for i, m := range modules {
			if within(path(m), e.path) {
				drop[i], found = true, true
			}
		}
		if !found {
			unmatched = append(unmatched, fmt.Sprintf("Nothing matches %q %s.", e.raw, where))
		}
	}
	return drop, unmatched
}

// cover is one name in the levels and the modules it covers, by their index
// in the scan. byPlace is whether the name was read as the page names a box
// rather than as a path in the repo, and depth how many folders deep it is.
type cover struct {
	level   int
	raw     string
	modules []int
	byPlace bool
	depth   int
}

// closer is whether c covers a module more closely than d: it covers fewer
// modules, or as many from deeper down the same tree, as "internal/cart"
// does beside an "internal" that holds nothing else.
func (c cover) closer(d cover) bool {
	if len(c.modules) != len(d.modules) {
		return len(c.modules) < len(d.modules)
	}
	return c.byPlace == d.byPlace && c.depth > d.depth
}

// Ranked gives every module the levels cover its level, 1 for the first,
// outermost one, keyed by module ID. When several names cover a module, the
// closest wins, so "internal/policy" can sit in another level than
// "internal" whichever way each is spelt. Two names in different levels
// that cover a module equally closely, as two spellings of one folder do,
// are an error. The scan it returns has a note for each name
// that matched nothing, and one saying how many modules no level covers.
func (p Policy) Ranked(scan facts.Scan) (facts.Scan, map[string]int, error) {
	covers, notes := p.covers(scan)
	ranks, unranked, err := levelsOf(scan.Modules, covers)
	if err != nil {
		return scan, nil, err
	}
	if len(covers) > 0 && len(unranked) > 0 {
		notes = append(notes, fmt.Sprintf("Levels in %s cover %d of %d modules; imports to or from the rest are not checked: %s.",
			File, len(ranks), len(scan.Modules), sample(unranked, 3)))
	}
	if len(notes) > 0 {
		scan.Notes = append(append([]string{}, scan.Notes...), notes...)
	}
	return scan, ranks, nil
}

// levelsOf is the level of the cover closest to each module, by module ID,
// and the places of the modules no cover reaches.
func levelsOf(modules []facts.Module, covers []cover) (map[string]int, []string, error) {
	over := make([][]cover, len(modules))
	for _, c := range covers {
		for _, i := range c.modules {
			over[i] = append(over[i], c)
		}
	}
	ranks, unranked := map[string]int{}, []string(nil)
	for i, m := range modules {
		if len(over[i]) == 0 {
			unranked = append(unranked, m.Place())
			continue
		}
		win, err := closest(over[i], m)
		if err != nil {
			return nil, nil, err
		}
		ranks[m.ID] = win.level
	}
	return ranks, unranked, nil
}

// covers resolves every name in the levels to the modules it covers, with a
// note for each that covers none.
func (p Policy) covers(scan facts.Scan) (covers []cover, notes []string) {
	for i, level := range p.Levels {
		for _, e := range entries(level) {
			path, byPlace := reading(scan.Modules, e)
			c := cover{level: i + 1, raw: e.raw, byPlace: byPlace, depth: strings.Count(e.path, "/")}
			for j, m := range scan.Modules {
				if within(path(m), e.path) {
					c.modules = append(c.modules, j)
				}
			}
			if len(c.modules) == 0 {
				notes = append(notes, fmt.Sprintf("Nothing matches %q under levels in %s.", e.raw, File))
				continue
			}
			covers = append(covers, c)
		}
	}
	return covers, notes
}

// closest is the cover that covers m most closely. Another just as close
// in a different level leaves m with no one level, which is an error.
func closest(over []cover, m facts.Module) (cover, error) {
	win := over[0]
	for _, c := range over[1:] {
		if c.closer(win) {
			win = c
		}
	}
	for _, c := range over {
		if c.level != win.level && !win.closer(c) {
			return cover{}, fmt.Errorf("levels: %q and %q cover %s equally closely but are in different levels; name it in one", win.raw, c.raw, m.Place())
		}
	}
	return win, nil
}

// sample is the first n of names, and how many more there are.
func sample(names []string, n int) string {
	if len(names) <= n {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:n], ", "), len(names)-n)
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
// when some box goes by e's name, which byPlace reports, else with its path
// in the repo, so a folder that could be named both ways is not taken twice.
func reading(modules []facts.Module, e entry) (path func(facts.Module) string, byPlace bool) {
	for _, m := range modules {
		if within(m.Place(), e.path) {
			return facts.Module.Place, true
		}
	}
	return facts.Module.Source, false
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

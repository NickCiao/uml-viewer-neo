package policy

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"

	"uml-viewer-neo/internal/facts"
)

// Proposal is another way to group the repo's folders, to look at before
// any code is moved. Groups says what goes where: a place in the proposal's
// tree, and the folders or modules put there, named as the page names
// them. Each keeps its own name under its new place, and what is inside it
// comes along. Omit leaves modules out of this proposal alone, named as the
// policy's own omit names them.
type Proposal struct {
	Name   string   `toml:"name"`
	Groups Groups   `toml:"groups"`
	Omit   []string `toml:"omit"`
}

// Groups is what a proposal puts where: each place in its tree, and the
// names put there.
type Groups map[string][]string

var errGroups = errors.New(`a proposal's groups must be a table of places, each with a list of names, such as shop = ["orders", "menu"] under [proposals.groups]`)

// UnmarshalTOML reads the groups, so that a list where the table should be
// gets an answer a person can act on and is not passed over.
func (g *Groups) UnmarshalTOML(v any) error {
	table, ok := v.(map[string]any)
	if !ok {
		return errGroups
	}
	*g = Groups{}
	for group, held := range table {
		names, ok := held.([]any)
		if !ok {
			return errGroups
		}
		(*g)[group] = make([]string, len(names))
		for i, n := range names {
			if (*g)[group][i], ok = n.(string); !ok {
				return errGroups
			}
		}
	}
	return nil
}

// slug is a name as a link can carry it: its letters and digits in lower
// case, with one hyphen for whatever lies between them.
func slug(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		gap = false
		b.WriteRune(r)
	}
	return b.String()
}

// place is a group's place in the proposal's tree as a clean path, or ""
// when it is none: empty, or with a "." or ".." or nothing between slashes.
func place(group string) string {
	group = strings.Trim(group, "/")
	for _, seg := range strings.Split(group, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ""
		}
	}
	return group
}

// checkProposals rejects a proposal with no name, two with one name, a
// group that is no place, and a folder or module put in two groups.
func (p *Policy) checkProposals() error {
	named := map[string]bool{}
	for _, pr := range p.Proposals {
		id := slug(pr.Name)
		if id == "" {
			return errors.New("each of proposals needs a name")
		}
		if named[id] {
			return fmt.Errorf("two proposals are named %q; a link to one could not tell them apart", pr.Name)
		}
		named[id] = true
		if err := pr.checkGroups(); err != nil {
			return fmt.Errorf("proposal %q: %w", pr.Name, err)
		}
	}
	return nil
}

func (pr Proposal) checkGroups() error {
	in := map[string]string{}
	for _, group := range pr.groups() {
		to := place(group)
		if to == "" {
			return fmt.Errorf("%q is no place for a group; name it as a path, such as \"shop\" or \"shop/pricing\"", group)
		}
		for _, e := range entries(pr.Groups[group]) {
			if other, ok := in[e.path]; ok && other != to {
				return fmt.Errorf("%q is in two groups, %s and %s; a folder or module goes in one", e.raw, other, to)
			}
			in[e.path] = to
		}
	}
	return nil
}

// groups is the proposal's group names in order, so that what is said of
// them is said the same way every run.
func (pr Proposal) groups() []string {
	names := make([]string, 0, len(pr.Groups))
	for name := range pr.Groups {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// move is one name in a group: what it covers, and where that goes.
type move struct {
	e  entry
	to string
}

// moves is every name the proposal's groups hold.
func (pr Proposal) moves() []move {
	var out []move
	for _, group := range pr.groups() {
		for _, e := range entries(pr.Groups[group]) {
			out = append(out, move{e, place(group)})
		}
	}
	return out
}

// moved is where the moves put a module at from: under the group of the
// name that covers it most closely, the longest one, below that name's own
// last part. ok is false when no name covers it.
func moved(from string, moves []move, used []bool) (to string, ok bool) {
	best := -1
	for i, mv := range moves {
		if within(from, mv.e.path) {
			used[i] = true
			if best < 0 || len(mv.e.path) > len(moves[best].e.path) {
				best = i
			}
		}
	}
	if best < 0 {
		return "", false
	}
	mv := moves[best]
	return path.Join(mv.to, path.Base(mv.e.path)) + strings.TrimPrefix(from, mv.e.path), true
}

// Regrouped resolves each proposal against the scan: where it puts every
// module it moves, and which it leaves out. Two modules that would land on
// one place are an error, for a box could show only one of them. The scan
// it returns has a note for each name that matched nothing.
func (p Policy) Regrouped(scan facts.Scan) (facts.Scan, []facts.Regrouping, error) {
	var out []facts.Regrouping
	var notes []string
	for _, pr := range p.Proposals {
		r, more, err := pr.over(scan.Modules)
		if err != nil {
			return scan, nil, fmt.Errorf("proposal %q: %w", pr.Name, err)
		}
		out, notes = append(out, r), append(notes, more...)
	}
	if len(notes) > 0 {
		scan.Notes = append(append([]string{}, scan.Notes...), notes...)
	}
	return scan, out, nil
}

// over is the proposal as it falls on these modules, with a note for each
// name of its that matches none. A name is matched by a module the
// proposal leaves out as well: the name is right, there is only nothing
// left to put there.
func (pr Proposal) over(modules []facts.Module) (facts.Regrouping, []string, error) {
	r := facts.Regrouping{ID: slug(pr.Name), Name: pr.Name, Places: map[string]string{}, Omit: map[string]bool{}}
	in := fmt.Sprintf("proposal %q in %s", pr.Name, File)
	drop, notes := omitted(modules, entries(pr.Omit), "under omit of "+in)
	moves := pr.moves()
	used := make([]bool, len(moves))
	for i, m := range modules {
		to, ok := moved(m.Place(), moves, used)
		switch {
		case drop[i]:
			r.Omit[m.ID] = true
		case ok && to != m.Place():
			r.Places[m.ID] = to
		}
	}
	for i, mv := range moves {
		if !used[i] {
			notes = append(notes, fmt.Sprintf("Nothing matches %q in %s.", mv.e.raw, in))
		}
	}
	return r, notes, clash(modules, r)
}

// clash is the error of two modules the regrouping leaves on one place,
// when it moved either of them there. Two the scan itself has on one
// place are not its doing.
func clash(modules []facts.Module, r facts.Regrouping) error {
	at := map[string]facts.Module{}
	for _, m := range modules {
		if r.Omit[m.ID] {
			continue
		}
		to, isMoved := r.Places[m.ID]
		if !isMoved {
			to = m.Place()
		}
		first, taken := at[to]
		if !taken {
			at[to] = m
			continue
		}
		if _, firstMoved := r.Places[first.ID]; isMoved || firstMoved {
			return fmt.Errorf("%s and %s would both be at %s; put them in different groups, or leave one out", first.Place(), m.Place(), to)
		}
	}
	return nil
}

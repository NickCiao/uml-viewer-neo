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

// Every key written below [proposals.groups] is a group, whatever it was
// meant to be: this is said where one cannot be.
const belowGroups = "a key written below [proposals.groups] is one of its groups, so the proposal's own name and omit go above that line, and the policy's own keys above the first [[proposals]]"

// Keys of the policy that hold a list of names, as a group does: written
// below [proposals.groups] by mistake, they would be taken for groups
// without a word.
var notGroups = map[string]bool{"omit": true, "libraries": true}

// UnmarshalTOML reads the groups, so that a list where the table should be,
// or a key that is no group, gets an answer a person can act on and is not
// passed over.
func (g *Groups) UnmarshalTOML(v any) error {
	table, ok := v.(map[string]any)
	if !ok {
		return errGroups
	}
	*g = Groups{}
	for group, held := range table {
		names, err := strs(held)
		if err != nil {
			return fmt.Errorf("the group %q is not a list of names; %s", group, belowGroups)
		}
		(*g)[group] = names
	}
	return nil
}

// strs is a list of strings as TOML hands it over.
func strs(v any) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, errGroups
	}
	out := make([]string, len(list))
	for i, n := range list {
		if out[i], ok = n.(string); !ok {
			return nil, errGroups
		}
	}
	return out, nil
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
// when it is none: empty, or with a "." or ".." or nothing between slashes,
// or with a part that begins or ends in a space, which no box would show.
func place(group string) string {
	group = strings.Trim(group, "/")
	for _, seg := range strings.Split(group, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.TrimSpace(seg) != seg {
			return ""
		}
	}
	return group
}

// checkProposals rejects a proposal with no name, two with one name, a
// group that is no place, and a folder or module put in two groups.
func (p *Policy) checkProposals() error {
	named := map[string]string{}
	for _, pr := range p.Proposals {
		id := slug(pr.Name)
		if id == "" {
			return fmt.Errorf("each of proposals needs a name with a letter or a digit in it; one is named %q", pr.Name)
		}
		if first, taken := named[id]; taken {
			return fmt.Errorf("the proposals %q and %q would share a link, %q; name them further apart", first, pr.Name, id)
		}
		named[id] = pr.Name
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
		if notGroups[to] {
			return fmt.Errorf("no group can be called %q: %s", to, belowGroups)
		}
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
// module it moves, and which it leaves out. A proposal that would put two
// modules on one place is left out, for a box could show only one of them;
// the code can come to that by itself, with the policy as it was, and the
// rest of the page is no worse for it. The scan it returns has a note for
// each such proposal, and for each name that matched nothing.
func (p Policy) Regrouped(scan facts.Scan) (facts.Scan, []facts.Regrouping) {
	var out []facts.Regrouping
	var notes []string
	for _, pr := range p.Proposals {
		r, more, err := pr.over(scan.Modules)
		notes = append(notes, more...)
		if err != nil {
			notes = append(notes, fmt.Sprintf("Proposal %q in %s is not shown: %v.", pr.Name, File, err))
			continue
		}
		out = append(out, r)
	}
	if len(notes) > 0 {
		scan.Notes = append(append([]string{}, scan.Notes...), notes...)
	}
	return scan, out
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

// clash is the error of two modules the regrouping brings together on one
// place, or of the repo's top module left on the place of a folder the
// regrouping makes. A scan has neither by itself.
func clash(modules []facts.Module, r facts.Regrouping) error {
	at, folders := map[string]string{}, map[string]bool{}
	for _, m := range modules {
		if r.Omit[m.ID] {
			continue
		}
		to, isMoved := r.Places[m.ID]
		if !isMoved {
			to = m.Place()
		}
		if first, taken := at[to]; taken {
			return fmt.Errorf("%s and %s would both be at %s; put them in different groups, or leave one out", first, m.Place(), to)
		}
		at[to] = m.Place()
		if top, _, below := strings.Cut(to, "/"); below {
			folders[top] = true
		}
	}
	return topAsFolder(modules, r, folders)
}

// topAsFolder is the error of the repo's top module staying where the
// regrouping has a folder of its name. It is not in that folder, and the
// page would draw it as the folder's own module.
func topAsFolder(modules []facts.Module, r facts.Regrouping, folders map[string]bool) error {
	for _, m := range modules {
		if _, isMoved := r.Places[m.ID]; m.Path != "" || isMoved || r.Omit[m.ID] || !folders[m.Name] {
			continue
		}
		return fmt.Errorf("%s is the repo's top module, and would be drawn as the folder %s the proposal has; give the group another name, or put the top module in a group", m.Name, m.Name)
	}
	return nil
}

// Package page turns scan facts and scores into the page: the data the page
// reads, and the HTML that carries it along with the bundled page code.
package page

import (
	"sort"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// Options are the parts of the page that do not come from the scan.
// Libraries, EditorPrefix, Levels, Ranks and Proposals are the policy,
// already resolved: Ranks is each ranked module's level, 1 for the
// outermost of Levels. Bands describes each grade's cut-off in words for
// the card. Stale is the files with functions that are not scored because
// they have changed since the tests ran: nothing that has one is graded.
// StaleKnown is whether those are all of them. Nor is anything graded that
// has a file its scanner could not read as code, which each module of the
// scan says for itself. Mutation is set when a mutation report was read,
// and Mutants is then what the reports say of the scan's functions: the
// second lamps are read from them, and are unlit for the same reasons, the
// files changed since the mutation tool ran being Mutation's own Stale.
type Options struct {
	Repo, ScannedAt, CoverageAt, EditorPrefix string
	Stale, Libraries                          []string
	StaleKnown                                bool
	Bands                                     map[string]string
	Mutation                                  *facts.PageMutation
	Mutants                                   facts.Mutated
	Levels                                    int
	Ranks                                     map[string]int
	Proposals                                 []facts.Regrouping
}

// Build makes the page data. Policy is applied here, so the page knows
// nothing about it: unlisted libraries and the standard library are dropped.
func Build(scan facts.Scan, scores facts.Scores, o Options) facts.Page {
	ids := map[string]bool{}
	declared := map[facts.TypeRef]bool{}
	for _, m := range scan.Modules {
		ids[m.ID] = true
		for _, t := range m.Types {
			declared[facts.TypeRef{Module: m.ID, Type: t.Name}] = true
		}
	}
	used, changed := map[string]bool{}, since{tests: map[string]bool{}, mutants: map[string]bool{}}
	for _, file := range o.Stale {
		changed.tests[file] = true
	}
	if o.Mutation != nil {
		for _, file := range o.Mutation.Stale {
			changed.mutants[file] = true
		}
	}
	p := facts.Page{
		Repo: o.Repo, ScannedAt: o.ScannedAt, CoverageAt: o.CoverageAt, Stale: o.Stale, StaleKnown: o.StaleKnown,
		EditorPrefix: o.EditorPrefix, Bands: o.Bands, Mutation: o.Mutation, Levels: o.Levels, Notes: scan.Notes,
		Modules: []facts.PageModule{}, Libraries: []facts.Library{},
	}
	for _, m := range scan.Modules {
		score, measured := gradable(m, scores)
		made, mutated := mutable(m, o)
		pm := facts.PageModule{
			ID: m.ID, Lang: m.Lang, Tree: tree(m), Name: m.Name, Source: m.Source(), Grade: facts.Unlit, Level: o.Ranks[m.ID],
			Functions: functions(m, score, made), Uses: uses(m, ids, o.Libraries, used), Unread: m.Unread,
		}
		pm.Breaks, pm.Kinds = breaks(pm, o.Ranks), kinds(m, ids)
		if measured && !changedIn(pm.Functions, changed.tests) {
			pm.Grade, pm.Stats = score.Grade, score.Stats
		}
		pm.Mutation = killed(pm.Functions, mutated, changed.mutants)
		pm.Types, pm.Funcs = types(m, pm.Functions, lit{measured, mutated}, declared, changed)
		p.Modules = append(p.Modules, pm)
	}
	sort.Slice(p.Modules, func(i, j int) bool { return p.Modules[i].ID < p.Modules[j].ID })
	p.Folders = metrics.Folders(p.Modules, changed.tests, changed.mutants)
	for _, r := range o.Proposals {
		p.Proposals = append(p.Proposals, proposal(p.Modules, r, changed))
	}
	for _, l := range o.Libraries {
		if used[l] {
			p.Libraries = append(p.Libraries, facts.Library{ID: "lib:" + l, Name: l})
		}
	}
	return p
}

// since is the files that have changed since each of the two runs a page's
// lamps are read from: of the tests, and of the mutation tool.
type since struct{ tests, mutants map[string]bool }

// lit is whether a module may have each of its two lamps lit at all: it was
// measured by the tests, and by the mutation tool.
type lit struct{ measured, mutated bool }

// mutable is the judged mutants of a module's functions, and whether the
// module may have its second lamp lit on them: a mutation report of its
// source was read, and every file of it was read as code, as for the first
// lamp.
func mutable(m facts.Module, o Options) (map[string]facts.Mutants, bool) {
	if o.Mutation == nil {
		return nil, false // no report was read: there are no mutants to speak of
	}
	made, mutated := o.Mutants[m.ID]
	return made, mutated && len(m.Unread) == 0
}

// gradable is a module's score, and whether the module may be graded on it:
// it was measured, and every file of it was read as code. With a file
// unread, the module has functions that are not in the scan, and any of
// its types may have methods among them: none of it is graded, though the
// functions that were read keep the scores they have.
func gradable(m facts.Module, scores facts.Scores) (facts.ModuleScore, bool) {
	score, measured := scores[m.ID]
	return score, measured && len(m.Unread) == 0
}

// functions is a module's functions as the page shows them, each with its
// coverage and CRAP when the score has it measured, and with its mutants
// when any of them was judged.
func functions(m facts.Module, score facts.ModuleScore, made map[string]facts.Mutants) []facts.PageFunction {
	out := []facts.PageFunction{}
	for _, f := range m.Functions {
		pf := facts.PageFunction{Name: f.Name, File: f.File, Line: f.Start, Exported: f.Exported, CC: f.CC}
		if fs, ok := score.Functions[f.Name]; ok {
			cov, crap := fs.Coverage, fs.CRAP
			pf.Coverage, pf.CRAP = &cov, &crap
		}
		if mutants, ok := made[f.Name]; ok {
			pf.Mutants = &mutants
		}
		out = append(out, pf)
	}
	return out
}

// proposal is the page's modules as r groups them: the tree of each one it
// moves, the ones it leaves out, and its folders graded as the page's own
// are, each from the measured functions under it.
func proposal(modules []facts.PageModule, r facts.Regrouping, changed since) facts.Proposal {
	out := facts.Proposal{ID: r.ID, Name: r.Name, Trees: map[string][]string{}}
	var kept []facts.PageModule
	for _, m := range modules {
		if r.Omit[m.ID] {
			out.Omit = append(out.Omit, m.ID)
			continue
		}
		if to, moved := r.Places[m.ID]; moved {
			m.Tree = strings.Split(to, "/")
			out.Trees[m.ID] = m.Tree
		}
		kept = append(kept, m)
	}
	out.Folders = metrics.Folders(kept, changed.tests, changed.mutants)
	return out
}

// tree is a module's folder path ending with its own name.
func tree(m facts.Module) []string {
	return strings.Split(m.Place(), "/")
}

func uses(m facts.Module, ids map[string]bool, libs []string, used map[string]bool) []string {
	set := map[string]bool{}
	for _, imp := range m.Imports {
		switch {
		case imp.Project:
			if ids[imp.To] && imp.To != m.ID {
				set[imp.To] = true
			}
		case !imp.Std:
			if lib, ok := library(imp, libs); ok {
				set["lib:"+lib] = true
				used[lib] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// kinds says which project modules m inherits from or implements, for the
// imports that are more than an import. Two imports can reach one module
// once sources are joined: inheriting then wins, as it does in one file.
func kinds(m facts.Module, ids map[string]bool) map[string]string {
	var out map[string]string
	for _, imp := range m.Imports {
		if !imp.Project || imp.Kind == "" || !ids[imp.To] || imp.To == m.ID || out[imp.To] == facts.Inherits {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[imp.To] = imp.Kind
	}
	return out
}

// types gives a module's types as the page sees them, each graded on its
// methods, and the module's other functions graded together. A module that
// declares no types has neither: there is nothing below it to open.
func types(m facts.Module, fns []facts.PageFunction, may lit, declared map[facts.TypeRef]bool, changed since) ([]facts.PageType, *facts.PageFuncs) {
	if len(m.Types) == 0 {
		return nil, nil
	}
	methods := map[string][]facts.PageFunction{}
	var others []facts.PageFunction
	for _, f := range fns {
		if owner, _, isMethod := strings.Cut(f.Name, "."); isMethod && declared[facts.TypeRef{Module: m.ID, Type: owner}] {
			methods[owner] = append(methods[owner], f)
		} else {
			others = append(others, f)
		}
	}
	out := make([]facts.PageType, 0, len(m.Types))
	for _, t := range m.Types {
		pt := facts.PageType{Name: t.Name, Interface: t.Interface, File: t.File, Line: t.Line, Uses: onPage(t.Uses, declared)}
		pt.Grade, pt.Stats = pooled(methods[t.Name], may.measured, changed.tests)
		pt.Mutation = killed(methods[t.Name], may.mutated, changed.mutants)
		out = append(out, pt)
	}
	funcs := &facts.PageFuncs{Uses: onPage(m.FuncUses, declared)}
	if len(others) == 0 && len(funcs.Uses) == 0 {
		return out, nil
	}
	funcs.Grade, funcs.Stats = pooled(others, may.measured, changed.tests)
	funcs.Mutation = killed(others, may.mutated, changed.mutants)
	return out, funcs
}

// changedIn is whether any of the functions is in a file that has changed
// since the tests ran. What has one is not graded: the functions left
// would pass for all of them, and a lamp could turn green for a file
// being saved.
func changedIn(fns []facts.PageFunction, changed map[string]bool) bool {
	for _, f := range fns {
		if changed[f.File] {
			return true
		}
	}
	return false
}

// pooled grades some of a module's functions taken together, as a module
// is graded: unlit when the module was not measured, none of them was, or
// one of them has changed since, and green with no stats when there are
// none to measure.
func pooled(fns []facts.PageFunction, measured bool, changed map[string]bool) (facts.Grade, *facts.Stats) {
	var craps []float64
	for _, f := range fns {
		if f.CRAP != nil {
			craps = append(craps, *f.CRAP)
		}
	}
	switch {
	case !measured || changedIn(fns, changed) || (len(craps) == 0 && len(fns) > 0):
		return facts.Unlit, nil
	case len(fns) == 0:
		return facts.Green, nil
	}
	stats := metrics.StatsOf(craps)
	return metrics.GradeOf(stats), stats
}

// killed is the second lamp of some of a module's functions taken together,
// as pooled is their first: unlit when the module may not have it lit, one
// of them has changed since the mutation tool ran, or none of them has a
// judged mutant, and green with no mutants when there are no functions to
// make any of. A function no mutant was judged in says nothing: the tool
// may have found nothing to change in it, or have been told to leave it.
func killed(fns []facts.PageFunction, mutated bool, changed map[string]bool) *facts.Mutation {
	switch {
	case !mutated || changedIn(fns, changed):
		return nil
	case len(fns) == 0:
		return &facts.Mutation{Grade: facts.Green}
	}
	return metrics.KilledOf(metrics.MutantsOf(fns))
}

// onPage keeps the uses of types that are on the page: omit can take a
// module off it, and its types go with it.
func onPage(refs []facts.TypeRef, declared map[facts.TypeRef]bool) []facts.TypeRef {
	var out []facts.TypeRef
	for _, r := range refs {
		if declared[facts.TypeRef{Module: r.Module, Type: r.Type}] {
			out = append(out, r)
		}
	}
	return out
}

// breaks lists the modules m uses that sit in a level outside its own: the
// dependency rule lets an import point inward or stay in its level. An end
// the policy does not rank is not judged.
func breaks(m facts.PageModule, ranks map[string]int) []string {
	var out []string
	for _, to := range m.Uses {
		if ranks[to] > 0 && ranks[to] < m.Level {
			out = append(out, to)
		}
	}
	return out
}

// library is the listed library an import belongs to: its own name, or a
// listed name it sits under ("ai" covers "ai/test", "google" covers
// "google.cloud.storage").
func library(imp facts.Import, libs []string) (string, bool) {
	name := imp.Module
	if name == "" {
		name = imp.To
	}
	for _, l := range libs {
		if name == l || strings.HasPrefix(name, l+"/") || strings.HasPrefix(name, l+".") {
			return l, true
		}
	}
	return "", false
}

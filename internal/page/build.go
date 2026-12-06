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
// Libraries, EditorPrefix, Levels and Ranks are the policy, already
// resolved: Ranks is each ranked module's level, 1 for the outermost of
// Levels. Bands describes each grade's cut-off in words for the card.
type Options struct {
	Repo, ScannedAt, CoverageAt, EditorPrefix string
	Libraries                                 []string
	Bands                                     map[string]string
	Levels                                    int
	Ranks                                     map[string]int
}

// Build makes the page data. Policy is applied here, so the page knows
// nothing about it: unlisted libraries and the standard library are dropped.
func Build(scan facts.Scan, scores facts.Scores, o Options) facts.Page {
	ids := map[string]bool{}
	for _, m := range scan.Modules {
		ids[m.ID] = true
	}
	used := map[string]bool{}
	p := facts.Page{
		Repo: o.Repo, ScannedAt: o.ScannedAt, CoverageAt: o.CoverageAt,
		EditorPrefix: o.EditorPrefix, Bands: o.Bands, Levels: o.Levels, Notes: scan.Notes,
		Modules: []facts.PageModule{}, Libraries: []facts.Library{},
	}
	for _, m := range scan.Modules {
		score, measured := scores[m.ID]
		pm := facts.PageModule{
			ID: m.ID, Lang: m.Lang, Tree: tree(m), Name: m.Name, Source: m.Source(), Grade: facts.Unlit, Level: o.Ranks[m.ID],
			Functions: []facts.PageFunction{}, Uses: uses(m, ids, o.Libraries, used),
		}
		pm.Breaks, pm.Kinds = breaks(pm, o.Ranks), kinds(m, ids)
		if measured {
			pm.Grade, pm.Stats = score.Grade, score.Stats
		}
		for _, f := range m.Functions {
			pf := facts.PageFunction{Name: f.Name, File: f.File, Line: f.Start, Exported: f.Exported, CC: f.CC}
			if fs, ok := score.Functions[f.Name]; ok {
				cov, crap := fs.Coverage, fs.CRAP
				pf.Coverage, pf.CRAP = &cov, &crap
			}
			pm.Functions = append(pm.Functions, pf)
		}
		p.Modules = append(p.Modules, pm)
	}
	sort.Slice(p.Modules, func(i, j int) bool { return p.Modules[i].ID < p.Modules[j].ID })
	p.Folders = metrics.Folders(p.Modules)
	for _, l := range o.Libraries {
		if used[l] {
			p.Libraries = append(p.Libraries, facts.Library{ID: "lib:" + l, Name: l})
		}
	}
	return p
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

package metrics

import (
	"fmt"

	"uml-viewer-neo/internal/facts"
)

// Fate is how a mutant ended, of those its tool judged.
type Fate int

const (
	// Killed is a mutant that made a test fail.
	Killed Fate = iota
	// Survived is one that every test that ran it passed with.
	Survived
	// Uncovered is one in code that no test runs.
	Uncovered
)

// Mutant is one change a mutation tool made to the code and judged: the
// line it changed, and how it ended.
type Mutant struct {
	File string
	Line int
	Fate Fate
}

// Mutations is one mutation report: the mutants its tool judged, how many
// more it tested and could not judge, as when their tests timed out or
// could not be run, and how many it made and left untried, as its settings
// told it to. Neither of the last two counts either way.
type Mutations struct {
	Mutants  []Mutant
	Unjudged int
	Skipped  int
}

// The share of its mutants, in percent, that code needs killed for each
// grade. A mutant that no test runs is one that was not killed.
const greenKilled, amberKilled = 80, 60

// KilledBands describes each grade's cut-off on the share of mutants
// killed, for the card.
var KilledBands = map[string]string{
	"green": fmt.Sprintf("%d%% or more", greenKilled),
	"amber": fmt.Sprintf("%d%% or more, under %d%%", amberKilled, greenKilled),
	"red":   fmt.Sprintf("under %d%%", amberKilled),
}

// KilledGrade reads the share of the mutants that were killed against the
// cut-offs. With no mutant judged there is nothing to read.
func KilledGrade(m facts.Mutants) facts.Grade {
	switch total := m.Total(); {
	case total == 0:
		return facts.Unlit
	case m.Killed*100 >= greenKilled*total:
		return facts.Green
	case m.Killed*100 >= amberKilled*total:
		return facts.Amber
	default:
		return facts.Red
	}
}

// owner is a function as a mutant is matched to it: whose it is, and the
// lines it is written on.
type owner struct {
	module, name string
	start, end   int
}

// inner is whether a is written inside b, of two functions that hold the
// same line.
func (a owner) inner(b owner) bool {
	return a.start > b.start || (a.start == b.start && a.end < b.end)
}

// Mutated counts the judged mutants of each of the scan's functions. A
// mutant is told by its line, and belongs to the function written there:
// to the innermost, where one function is written inside another, so that
// no mutant is counted twice. One outside every function, as in the value
// of a constant, is not counted: the page scores functions. Every module
// of the scan is in the result, even with no function in it, for the
// report is of its source.
func Mutated(scan facts.Scan, report *Mutations) facts.Mutated {
	out, byFile := facts.Mutated{}, map[string][]owner{}
	for _, m := range scan.Modules {
		out[m.ID] = map[string]facts.Mutants{}
		for _, f := range m.Functions {
			byFile[f.File] = append(byFile[f.File], owner{m.ID, f.Name, f.Start, f.End})
		}
	}
	for _, mu := range report.Mutants {
		var at *owner
		for i, o := range byFile[mu.File] {
			if mu.Line >= o.start && mu.Line <= o.end && (at == nil || o.inner(*at)) {
				at = &byFile[mu.File][i]
			}
		}
		if at == nil {
			continue
		}
		out[at.module][at.name] = out[at.module][at.name].Plus(one(mu.Fate))
	}
	return out
}

// one is a single mutant that ended as fate says.
func one(fate Fate) facts.Mutants {
	switch fate {
	case Killed:
		return facts.Mutants{Killed: 1}
	case Survived:
		return facts.Mutants{Survived: 1}
	default:
		return facts.Mutants{Uncovered: 1}
	}
}

// MutantsOf is the judged mutants of the functions, taken together.
func MutantsOf(fns []facts.PageFunction) facts.Mutants {
	var sum facts.Mutants
	for _, f := range fns {
		if f.Mutants != nil {
			sum = sum.Plus(*f.Mutants)
		}
	}
	return sum
}

// KilledOf is the second lamp of the code the mutants were made of, or nil
// when none was judged: with nothing to read, the lamp is unlit.
func KilledOf(m facts.Mutants) *facts.Mutation {
	if m.Total() == 0 {
		return nil
	}
	return &facts.Mutation{Grade: KilledGrade(m), Mutants: m}
}

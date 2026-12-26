// Package metrics turns coverage into scores: CRAP for each function, and
// for each module and folder the mean, spread, worst and grade. The grade cut-offs live
// here and nowhere else.
package metrics

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"uml-viewer-neo/internal/facts"
)

// NoCol marks a unit from a report that gives no column.
const NoCol = -1

// Unit is one piece of a coverage report: a Go block, an istanbul statement
// or a coverage.py line. Weight is how many statements it stands for. Call
// marks a unit that stands for a function the report names, on the line it
// starts on: Hit is then whether that function was ever called.
type Unit struct {
	File      string
	Line, Col int
	Weight    int
	Hit       bool
	Call      bool
}

// Coverage is one report: the files it covered, and their units. A file
// missing from Files was not measured at all.
type Coverage struct {
	Files map[string]bool
	Units []Unit
}

// Command runs a repo's tests with coverage, or its mutation tool. In Args,
// {report} becomes the absolute path the run is to write its report to, and
// {reportdir} the folder that is in. Report is where the report is read,
// relative to the folder the command runs in unless it is absolute. Note,
// when set, is something the person should be told when the command runs.
//
// Gather is for a tool that does not write its report where it is told. It
// is called as the run begins, with the folder the tool runs in, so that
// it can see what is there before; and what it returns is called when the
// tool has run to its end, with the path the report is to be written to
// and whether the tool ended badly. That writes the report there, of what
// the tool left, or none when the tool left nothing of this run.
//
// Missing, when set, names a tool the command needs and the repo has not
// installed, which its language could tell before the run: Begin then
// fails as it does for a program that is not on PATH.
//
// Ready, when set, is asked as the run begins, with the folder the tool
// runs in, what there is against running it there as things are: a tool
// that is not installed, or is too old for its report to be read, or
// settings of the repo's that would keep the run to a part. Begin fails
// with what it says, and nothing is run. It is asked of a command that is
// about to run and of no other, so it can take the time to ask the tool.
//
// Verdict is the exit codes, besides 0, by which the tool says what it
// found of the code, having run to its end: cargo-mutants ends with 2 when
// a mutant was missed. A run that ends with one of them and has its
// report ended well; with no report it found nothing, and the code is of
// a failure.
type Command struct {
	Args, Env []string
	Report    string
	Note      string
	Gather    func(dir string) func(report string, failed bool) error
	Missing   string
	Ready     func(dir string) error
	Verdict   []int
}

// ReportIn is the report's place when the command runs in dir: where it is
// read.
func (c Command) ReportIn(dir string) string {
	if filepath.IsAbs(c.Report) {
		return c.Report
	}
	return filepath.Join(dir, c.Report)
}

// told is whether the run is given the path to write its report to: the
// command, or what gathers its report.
func (c Command) told() bool {
	return c.Gather != nil || slices.ContainsFunc(c.Args, func(arg string) bool {
		return strings.Contains(arg, "{report}") || strings.Contains(arg, "{reportdir}")
	})
}

const greenMax, amberMax = 8.0, 12.0

// Bands describes each grade's cut-off on μ + σ, for the card.
var Bands = map[string]string{
	"green": fmt.Sprintf("%.0f or less", greenMax),
	"amber": fmt.Sprintf("over %.0f, up to %.0f", greenMax, amberMax),
	"red":   fmt.Sprintf("over %.0f", amberMax),
}

// CRAP is CC² × (1 − coverage)³ + CC, with coverage from 0 to 1.
func CRAP(cc int, coverage float64) float64 {
	c, miss := float64(cc), 1-coverage
	return c + c*c*miss*miss*miss
}

// covers says whether u belongs to f's body. Coverage before the body's
// start (a def line, the `const f =` of an arrow function) ran at import.
// A line with no code on it has nothing to cover, though a report that
// goes by line, as Node's does, counts it with the code around it.
func covers(f facts.Function, u Unit) bool {
	from, col := f.CoverStart, f.CoverCol
	if from == 0 {
		from, col = f.Start, 0
	}
	if u.File != f.File || u.Line < from || u.Line > f.End {
		return false
	}
	if u.Line == from && u.Col != NoCol && u.Col < col {
		return false
	}
	_, blank := slices.BinarySearch(f.Blank, u.Line)
	return !blank
}

// neverCalled is whether the report names the functions that start where f
// does, on the lines up to its body, and says none was ever called: f is
// one of them. Its lines did not run then, whatever the report says of
// them. What the report says of the functions inside f is not asked: one
// of those that was never called says nothing of f.
func neverCalled(f facts.Function, units []Unit) bool {
	named := false
	for _, u := range units {
		if u.Call && u.File == f.File && u.Line >= f.Start && u.Line <= max(f.Start, f.CoverStart) {
			if u.Hit {
				return false
			}
			named = true
		}
	}
	return named
}

// FunctionCoverage is the weighted share of f's body that ran. A function
// with nothing to cover counts as covered, and one the report says was
// never called as not covered at all.
func FunctionCoverage(f facts.Function, units []Unit) float64 {
	if neverCalled(f, units) {
		return 0
	}
	total, hit := 0, 0
	for _, u := range units {
		if covers(f, u) {
			total += u.Weight
			if u.Hit {
				hit += u.Weight
			}
		}
	}
	if total == 0 {
		return 1
	}
	return float64(hit) / float64(total)
}

// StatsOf is the mean, population standard deviation and worst of scores.
func StatsOf(crap []float64) *facts.Stats {
	if len(crap) == 0 {
		return nil
	}
	sum, worst := 0.0, crap[0]
	for _, c := range crap {
		sum += c
		worst = math.Max(worst, c)
	}
	mu := sum / float64(len(crap))
	sq := 0.0
	for _, c := range crap {
		sq += (c - mu) * (c - mu)
	}
	return &facts.Stats{Mu: mu, Sigma: math.Sqrt(sq / float64(len(crap))), Max: worst}
}

// GradeOf reads μ + σ against the cut-offs.
func GradeOf(s *facts.Stats) facts.Grade {
	switch {
	case s == nil:
		return facts.Unlit
	case s.Mu+s.Sigma <= greenMax:
		return facts.Green
	case s.Mu+s.Sigma <= amberMax:
		return facts.Amber
	default:
		return facts.Red
	}
}

// Score measures every function whose file is in the report. A module with
// no measured function is left out, which leaves its lamp unlit; a module
// with no functions at all has nothing to cover, so it is green with no stats.
func Score(scan facts.Scan, cov *Coverage) facts.Scores {
	scores := facts.Scores{}
	if cov == nil {
		return scores
	}
	byFile := map[string][]Unit{}
	for _, u := range cov.Units {
		byFile[u.File] = append(byFile[u.File], u)
	}
	for _, m := range scan.Modules {
		if len(m.Functions) == 0 {
			scores[m.ID] = facts.ModuleScore{Grade: facts.Green, Functions: map[string]facts.FunctionScore{}}
			continue
		}
		fns := map[string]facts.FunctionScore{}
		var craps []float64
		for _, f := range m.Functions {
			if !cov.Files[f.File] {
				continue
			}
			c := FunctionCoverage(f, byFile[f.File])
			crap := CRAP(f.CC, c)
			fns[f.Name] = facts.FunctionScore{Coverage: c, CRAP: crap}
			craps = append(craps, crap)
		}
		if len(craps) > 0 {
			stats := StatsOf(craps)
			scores[m.ID] = facts.ModuleScore{Grade: GradeOf(stats), Stats: stats, Functions: fns}
		}
	}
	return scores
}

// scored is the scores of a module's measured functions.
func scored(m facts.PageModule) []float64 {
	var craps []float64
	for _, f := range m.Functions {
		if f.CRAP != nil {
			craps = append(craps, *f.CRAP)
		}
	}
	return craps
}

// ungraded is whether a module is not to be graded on the scores it has:
// one of its functions is in a file that has changed since the tests ran,
// or one of its files could not be read as code, and its functions are not
// among the module's at all.
func ungraded(m facts.PageModule, changed map[string]bool) bool {
	return len(m.Unread) > 0 || slices.ContainsFunc(m.Functions, func(f facts.PageFunction) bool { return changed[f.File] })
}

// holding is the folders that hold a module that is not to be graded. A
// module's own place is among them: it is a folder too when other modules
// sit under it.
func holding(modules []facts.PageModule, changed map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, m := range modules {
		if !ungraded(m, changed) {
			continue
		}
		for depth := 1; depth <= len(m.Tree); depth++ {
			out[strings.Join(m.Tree[:depth], "/")] = true
		}
	}
	return out
}

// Folders grades every folder from all the measured functions under it, so a
// big folder's lamp says how much of its code is risky rather than taking
// its one worst module. Unmeasured functions are left out of the pool. A
// folder that holds a function of a file in changed, one that has changed
// since the tests ran, has no grade, as a module that holds one has none:
// the functions left would pass for all of them, and the lamp could turn
// green for a file being saved. Nor has a folder that holds a module with a
// file that could not be read as code, for the same reason.
//
// A folder's second lamp is read the same way, from the judged mutants of
// every function under it, and is unlit for the same reasons: its files
// that have changed since the mutation tool ran are those in
// mutantsChanged. Either lamp can be lit without the other.
func Folders(modules []facts.PageModule, changed, mutantsChanged map[string]bool) facts.Folders {
	pools, mutants, folders := map[string][]float64{}, map[string]facts.Mutants{}, map[string]bool{}
	for _, m := range modules {
		craps, made := scored(m), MutantsOf(m.Functions)
		// Depth len(m.Tree) is the module's own path, which is a folder too
		// when other modules sit under it (a Go package with sub-packages).
		for depth := 1; depth <= len(m.Tree); depth++ {
			key := strings.Join(m.Tree[:depth], "/")
			pools[key] = append(pools[key], craps...)
			mutants[key] = mutants[key].Plus(made)
			folders[key] = folders[key] || depth < len(m.Tree)
		}
	}
	for key := range holding(modules, changed) {
		delete(pools, key)
	}
	for key := range holding(modules, mutantsChanged) {
		delete(mutants, key)
	}
	out := facts.Folders{}
	for key, isFolder := range folders {
		score := facts.FolderScore{Grade: facts.Unlit, Mutation: KilledOf(mutants[key])}
		if craps := pools[key]; len(craps) > 0 {
			score.Stats, score.Functions = StatsOf(craps), len(craps)
			score.Grade = GradeOf(score.Stats)
		}
		if isFolder && (score.Stats != nil || score.Mutation != nil) {
			out[key] = score
		}
	}
	return out
}

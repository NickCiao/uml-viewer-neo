// Package python scans Python projects with Python's own ast module, by
// piping the embedded pyscan.py into python3.
package python

import (
	"bytes"
	_ "embed"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
)

//go:embed pyscan.py
var script []byte

// Lang is Python: recognised by pyproject.toml or setup.py.
var Lang = lang.Language{
	Name: "python", Markers: []string{"pyproject.toml", "setup.py"}, Endings: []string{".py"}, Scan: Scan,
	Coverage: coverageCommand, Read: readCoverage, FileIDs: true,
	CoverageHint: "pytest needs pytest-cov installed in the repo's Python environment (pip install pytest-cov).",
	Mutate:       mutateCommand, ReadMutants: readMutants,
	MutateHint: "Python's mutants are made by mutmut, which needs `python3 -m pytest` to pass.",
}

// Scan reports the modules, imports and functions of the Python project at root.
func Scan(root string) (facts.Scan, error) {
	return lang.RunScript("python3", bytes.NewReader(script), root)
}

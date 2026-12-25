package golang

import "uml-viewer-neo/internal/lang"

// Lang is Go: recognised by go.mod, scanned in-process.
var Lang = lang.Language{
	Name: "go", Markers: []string{"go.mod"}, Endings: []string{".go", "go.work"}, Scan: Scan,
	Coverage: coverageCommand, Read: readCoverage,
	CoverageHint: "Go needs nothing extra; check that `go test ./...` passes.",
	Mutate:       mutateCommand, ReadMutants: readMutants,
	MutateHint: "Go's mutants are made by gremlins, which needs `go test ./...` to pass.",
}

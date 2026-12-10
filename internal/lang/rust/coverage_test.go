package rust

import (
	"path/filepath"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func TestCoverageRunsCargoLlvmCovOverTheWholeWorkspace(t *testing.T) {
	c := Lang.Coverage("")
	if got := strings.Join(c.Args, " "); got != "cargo llvm-cov --workspace --lcov --output-path {report}" || c.Report != ".umlv/raw/lcov.info" {
		t.Fatalf("command = %+v", c)
	}
	// a generic function is in the report once for each type it is built for; the line is what counts
	root := t.TempDir()
	report := "SF:" + filepath.Join(root, "a.rs") + "\nFN:1,a::f::<u8>\nFN:1,a::f::<u16>\nFNDA:3,a::f::<u8>\nFNDA:0,a::f::<u16>\nDA:1,3\n"
	cov, err := Lang.Read([]byte(report), root, facts.Scan{})
	if err != nil || !cov.Files["a.rs"] || len(cov.Units) != 1 || !cov.Units[0].Hit {
		t.Fatalf("cov = %+v, err = %v", cov, err)
	}
	if !strings.Contains(Lang.CoverageHint, "cargo install cargo-llvm-cov") || Lang.Name != "rust" || !Lang.FileIDs {
		t.Fatalf("lang = %+v", Lang)
	}
}

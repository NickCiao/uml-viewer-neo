package rust

import (
	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

func coverageCommand(string) metrics.Command {
	return metrics.Command{
		Args:   []string{"cargo", "llvm-cov", "--workspace", "--lcov", "--output-path", "{report}"},
		Report: ".umlv/raw/lcov.info",
	}
}

// readCoverage reads the lcov report cargo-llvm-cov writes. Its lines say
// what ran: the line a function is declared on is counted with the function.
func readCoverage(report []byte, root string, _ facts.Scan) (metrics.Coverage, error) {
	return metrics.ReadLCOV(report, root, false)
}

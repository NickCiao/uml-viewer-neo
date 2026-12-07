package rust

import (
	"bufio"
	"bytes"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// ReadLCOV reads an lcov report, as cargo-llvm-cov writes with --lcov: one
// unit per line, without columns. Files are named by their path from root;
// those outside it, a dependency's sources, are left out.
func ReadLCOV(data []byte, root string) (metrics.Coverage, error) {
	p := &project{root: real(root)}
	cov := metrics.Coverage{Files: map[string]bool{}}
	file, records := "", 0
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		tag, value, _ := strings.Cut(strings.TrimSpace(lines.Text()), ":")
		switch tag {
		case "SF":
			records++
			file = ""
			if rel, inside := p.reported(value); inside {
				file = rel
				cov.Files[file] = true
			}
		case "DA":
			if u, ok := lineUnit(file, value); ok {
				cov.Units = append(cov.Units, u)
			}
		}
	}
	if records == 0 {
		return metrics.Coverage{}, errors.New("lcov report: no SF: records in it")
	}
	return cov, lines.Err()
}

// reported is a file a coverage report names, as the scan names it: by its
// path from the scanned folder. A path that is not absolute is taken to
// start there already.
func (p *project) reported(file string) (string, bool) {
	if filepath.IsAbs(file) {
		return p.rel(file)
	}
	file = filepath.ToSlash(filepath.Clean(file))
	return file, file != ".." && !strings.HasPrefix(file, "../")
}

// lineUnit reads the "<line>,<times run>" of a DA record of file.
func lineUnit(file, value string) (metrics.Unit, bool) {
	parts := strings.Split(value, ",")
	if file == "" || len(parts) < 2 {
		return metrics.Unit{}, false
	}
	line, err := strconv.Atoi(parts[0])
	runs, err2 := strconv.ParseFloat(parts[1], 64)
	if err != nil || err2 != nil {
		return metrics.Unit{}, false
	}
	return metrics.Unit{File: file, Line: line, Col: metrics.NoCol, Weight: 1, Hit: runs > 0}, true
}

func coverageCommand(string) metrics.Command {
	return metrics.Command{
		Args:   []string{"cargo", "llvm-cov", "--workspace", "--lcov", "--output-path", "{report}"},
		Report: ".umlv/raw/lcov.info",
	}
}

func readCoverage(report []byte, root string, _ facts.Scan) (metrics.Coverage, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return metrics.Coverage{}, err
	}
	return ReadLCOV(report, root)
}

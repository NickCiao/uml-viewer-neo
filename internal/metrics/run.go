package metrics

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"uml-viewer-neo/internal/facts"
)

// Run runs c in root, streaming the tool's output to out. The report is
// written where FreshIn says, with nothing left there of a run before. A
// failing test run comes back as *exec.ExitError, and whatever report it
// wrote is kept. The run is stopped when ctx is done. A run that ended is
// followed by Place, and one that did not by Drop.
func Run(ctx context.Context, root string, c Command, out io.Writer) error {
	if len(c.Args) == 0 {
		return errors.New("no coverage command")
	}
	if err := findProgram(root, c.Args[0]); err != nil {
		return err
	}
	report := c.FreshIn(root)
	if err := c.clear(root); err != nil {
		return err
	}
	fill := strings.NewReplacer("{reportdir}", filepath.Dir(report), "{report}", report)
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = fill.Replace(a)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// findProgram checks that prog can be run: a relative path with a separator,
// like "./scripts/cov.sh", is looked for under root; anything else on PATH.
func findProgram(root, prog string) error {
	if strings.ContainsAny(prog, string(filepath.Separator)) && !filepath.IsAbs(prog) {
		if _, err := os.Stat(filepath.Join(root, prog)); err != nil {
			return &facts.MissingToolError{Tool: prog}
		}
	} else if _, err := exec.LookPath(prog); err != nil {
		return &facts.MissingToolError{Tool: prog}
	}
	return nil
}

// clear makes the folder a run in dir writes its report in, with no report
// in it. A run with a folder of its own gets an empty one. One that writes
// to the report's place has the old report removed first, so that a run
// that writes nothing cannot pass off a stale one.
func (c Command) clear(dir string) error {
	fresh := c.FreshIn(dir)
	if fresh != c.ReportIn(dir) {
		if err := os.RemoveAll(filepath.Dir(fresh)); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(fresh), 0o755); err != nil {
		return err
	}
	return gone(os.Remove(fresh))
}

// gone is err, unless err is that what was to be removed is not there.
func gone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Place ends a test run in dir that ran to its end, however its tests
// went. What the run wrote in a folder of its own is moved to where the
// command would have put it had it written beside the report's place: the
// other files first, over the ones there, and the report last, over the
// one before it. When the run wrote no report, the one before it is
// removed: a run that writes nothing cannot pass off a stale one. A run
// that wrote to the report's place has nothing to move.
func (c Command) Place(dir string) error {
	fresh, place := c.FreshIn(dir), c.ReportIn(dir)
	if fresh == place {
		return nil
	}
	own := filepath.Dir(fresh)
	defer os.RemoveAll(own)
	if err := moveInto(own, filepath.Dir(place), fresh); err != nil {
		return err
	}
	err := os.Rename(fresh, place)
	if errors.Is(err, fs.ErrNotExist) {
		return gone(os.Remove(place))
	}
	return err
}

// moveInto moves each file under from to the same path under to, over the
// file that is there, but for the one named last. The folders of to are
// left as they are, with whatever else they hold.
func moveInto(from, to, last string) error {
	return filepath.WalkDir(from, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || file == last {
			return err
		}
		rel, err := filepath.Rel(from, file)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(to, rel)), 0o755); err != nil {
			return err
		}
		return os.Rename(file, filepath.Join(to, rel))
	})
}

// Drop ends a test run in dir that was stopped, or never began: what it
// wrote in a folder of its own is cleared away, and the report before it
// is still the one there is.
func (c Command) Drop(dir string) {
	if fresh := c.FreshIn(dir); fresh != c.ReportIn(dir) {
		os.RemoveAll(filepath.Dir(fresh))
	}
}

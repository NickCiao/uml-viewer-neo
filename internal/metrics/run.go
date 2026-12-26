package metrics

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"uml-viewer-neo/internal/facts"
)

// Attempt is one run of a coverage command in a folder. A command that is
// told where to write is given a folder of the run's own for it, which
// umlv makes inside a folder of its own and no other run uses: tests can
// take minutes and write their report in steps, and whoever reads the
// report meanwhile, as a served page does, still finds the one before it,
// whole. Any other command writes where it likes, which has to be the
// report's place. A run that ended is followed by Place, and one that did
// not by Drop.
type Attempt struct {
	c   Command
	dir string
	// own is the run's own folder, and "" for a command that is not told
	// where to write.
	own string
	// was is when the report in its place was last written, as the run
	// began: a command may be told where to write and write there all the
	// same.
	was time.Time
	// gather makes the report of what the tool left, for a command whose
	// report is gathered; lost is that it could not.
	gather func(report string, failed bool) error
	lost   bool
}

// Begin gets a run of c in dir ready. scratch is a folder of umlv's own, in
// which the run's folder is made: nowhere a command has cause to clear,
// and nothing of anyone else's. The folder the report goes in is made as
// well, so that tests are not run for minutes with nowhere to put it. A
// command that writes to the report's place has the old report removed
// first, so that a run that writes nothing cannot pass off a stale one.
func (c Command) Begin(dir, scratch string) (*Attempt, error) {
	if len(c.Args) == 0 {
		return nil, errors.New("no coverage command")
	}
	if c.Missing != "" {
		return nil, &facts.MissingToolError{Tool: c.Missing}
	}
	if err := findProgram(dir, c.Args[0]); err != nil {
		return nil, err
	}
	if c.Ready != nil {
		if err := c.Ready(dir); err != nil {
			return nil, err
		}
	}
	a, place := &Attempt{c: c, dir: dir}, c.ReportIn(dir)
	if c.Gather != nil {
		a.gather = c.Gather(dir)
	}
	if err := os.MkdirAll(filepath.Dir(place), 0o755); err != nil {
		return nil, err
	}
	if !c.told() {
		return a, gone(os.Remove(place))
	}
	if st, err := os.Stat(place); err == nil {
		a.was = st.ModTime()
	}
	sweep(scratch)
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return nil, err
	}
	own, err := os.MkdirTemp(scratch, ownPrefix)
	a.own = own
	return a, err
}

// ownPrefix starts the name of every run's own folder, and stale is how
// long one is left alone: a run that was killed cannot clear its own away.
const (
	ownPrefix = "run-"
	stale     = 24 * time.Hour
)

// sweep clears away the folders in scratch of runs that ended long ago
// without clearing up. One that may still be running is left alone.
func sweep(scratch string) {
	entries, _ := os.ReadDir(scratch)
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && e.IsDir() && strings.HasPrefix(e.Name(), ownPrefix) && time.Since(info.ModTime()) > stale {
			os.RemoveAll(filepath.Join(scratch, e.Name()))
		}
	}
}

// staged is where a run with a folder of its own writes its report.
func (a *Attempt) staged() string {
	return filepath.Join(a.own, filepath.Base(a.c.ReportIn(a.dir)))
}

// Run runs the command, streaming the tool's output to out. A failing test
// run comes back as *exec.ExitError, and whatever report it wrote is kept.
//
// The run is stopped when ctx is done. Tests have things of their own to
// clear away, so they are not killed at once: they are given Teardown to
// end in, and killed only after it. A stop that reached umlv alone is
// passed on to them first, which the cause of ctx says: see PassOn.
//
// What a command started may live on when it has ended, with the
// command's output still open. That is waited for no longer than Teardown
// either, and a command that ended well has ended well all the same.
//
// A command whose report is gathered has it gathered when it ran to its
// end, well or badly, and was not stopped. What could not be gathered
// comes back as a *GatherError.
//
// A tool that ends with one of the command's Verdict codes and has its
// report has said what it found, and ended well.
func (a *Attempt) Run(ctx context.Context, out io.Writer) error {
	report := a.c.ReportIn(a.dir)
	if a.own != "" {
		report = a.staged()
	}
	fill := strings.NewReplacer("{reportdir}", filepath.Dir(report), "{report}", report)
	args := make([]string, len(a.c.Args))
	for i, arg := range a.c.Args {
		args[i] = fill.Replace(arg)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = a.dir
	cmd.Env = append(os.Environ(), a.c.Env...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Cancel = func() error { return passOn(ctx, cmd.Process) }
	cmd.WaitDelay = Teardown
	ran := cmd.Run()
	if errors.Is(ran, exec.ErrWaitDelay) {
		ran = nil
	}
	ran = a.gathered(ctx, report, ran)
	if _, err := os.Stat(report); err == nil && a.c.verdict(ran) {
		ran = nil
	}
	return ran
}

// verdict is whether the command ended with an exit code by which its
// tool says what it found, which is no failure of the run when the report
// of what it found is there.
func (c Command) verdict(ran error) bool {
	var exit *exec.ExitError
	return errors.As(ran, &exit) && slices.Contains(c.Verdict, exit.ExitCode())
}

// gathered has the report made of what the tool left, when that is how
// the command comes by one, and is how the run ended. A tool that was
// stopped, or never started, left nothing of a whole run.
func (a *Attempt) gathered(ctx context.Context, report string, ran error) error {
	var exit *exec.ExitError
	failed := errors.As(ran, &exit)
	if a.gather == nil || ctx.Err() != nil || ran != nil && !failed {
		return ran
	}
	if err := a.gather(report, failed); err != nil {
		os.Remove(report) // half a report is none
		a.lost = true
		return &GatherError{err}
	}
	return ran
}

// Lost is whether the run ended with what the tool left not made into a
// report, which Run has said why: no more is to be said of a report that
// is not there.
func (a *Attempt) Lost() bool { return a != nil && a.lost }

// Writing tells one writing of a file from another: when, and how long it
// is. A file that is not there is the zero of both.
type Writing struct {
	at   time.Time
	size int64
}

// WritingOf is the writing of the file as it is now.
func WritingOf(file string) Writing {
	st, err := os.Stat(file)
	if err != nil {
		return Writing{}
	}
	return Writing{st.ModTime(), st.Size()}
}

// Is reports whether the two are one writing.
func (w Writing) Is(other Writing) bool { return w.at.Equal(other.at) && w.size == other.size }

// Since reports whether the file is there and was written since before
// was taken of it.
func (w Writing) Since(before Writing) bool { return !w.Is(Writing{}) && !w.Is(before) }

// GatherError is why a command that ran to its end has no report all the
// same: what it left could not be made into one.
type GatherError struct{ Err error }

func (e *GatherError) Error() string { return e.Err.Error() }
func (e *GatherError) Unwrap() error { return e.Err }

// Teardown is how long tests that were stopped are given to end by
// themselves before they are killed. It is a variable for tests to
// shorten.
var Teardown = 10 * time.Second

// PassOn is the cause of a context that was done by a signal the tests
// have not had themselves, as when umlv alone is killed. A Ctrl-C at a
// terminal is none: it reaches the tests as it reaches umlv, and many take
// a second one to mean that they are to end without clearing up.
type PassOn struct{ Signal os.Signal }

func (p PassOn) Error() string { return "stopped by " + p.Signal.String() }

// passOn tells a command of the stop that ended ctx, when it has not heard
// of it itself.
func passOn(ctx context.Context, command *os.Process) error {
	var by PassOn
	if !errors.As(context.Cause(ctx), &by) {
		return nil
	}
	if err := command.Signal(by.Signal); err != nil {
		return command.Kill() // where a program cannot be told, as on Windows
	}
	return nil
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

// gone is err, unless err is that what was to be removed is not there.
func gone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Fresh is where the report the run wrote is, before Place has moved it:
// in the run's own folder, or in the report's place when the command wrote
// it there. It is "" when the run wrote none.
func (a *Attempt) Fresh() string {
	if a.own != "" {
		if _, err := os.Lstat(a.staged()); err == nil {
			return a.staged()
		}
	}
	if a.wroteInPlace() {
		return a.c.ReportIn(a.dir)
	}
	return ""
}

// wroteInPlace is whether the report in its place was written since the
// run began.
func (a *Attempt) wroteInPlace() bool {
	st, err := os.Stat(a.c.ReportIn(a.dir))
	return err == nil && !st.ModTime().Equal(a.was)
}

// Place ends a run that ran to its end, however its tests went. The report
// it wrote in its own folder is moved to the report's place, over the one
// before it, and then the other files it wrote there, to where the command
// would have put them had it written beside the report: over the files
// there, in the folders there. left is what could not be moved of those,
// which is nothing to the report. When the run wrote no report, the one
// before it is removed: a run that writes nothing cannot pass off a stale
// one. A run that wrote to the report's place has nothing to move.
func (a *Attempt) Place() (left, err error) {
	if a.own == "" {
		return nil, nil
	}
	defer os.RemoveAll(a.own)
	place := a.c.ReportIn(a.dir)
	switch fresh := a.Fresh(); fresh {
	case place:
	case "":
		err = gone(os.Remove(place))
	default:
		err = moveTo(fresh, place)
	}
	if err != nil {
		return nil, err
	}
	return moveInto(a.own, filepath.Dir(place)), nil
}

// rename is os.Rename, to be stood in for by a test.
var rename = os.Rename

// moveTo moves the file from to to, over the file that is there, making
// the folder to is in. Where it cannot be moved, as from one disk to
// another, it is copied beside to and moved from there, so that to is
// never found half written.
func moveTo(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	moving := rename(from, to)
	if moving == nil {
		return nil
	}
	beside, err := copyBeside(from, to)
	if err != nil {
		return moving
	}
	if err := rename(beside, to); err != nil {
		os.Remove(beside)
		return moving
	}
	os.Remove(from)
	return nil
}

// copyBeside copies the file from into the folder to is in, under a name
// of its own, and says which.
func copyBeside(from, to string) (string, error) {
	in, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(to), filepath.Base(to)+".*")
	if err != nil {
		return "", err
	}
	mode := fs.FileMode(0o644)
	if info, err := in.Stat(); err == nil {
		mode = info.Mode().Perm() // as the tool made it
	}
	_, err = io.Copy(out, in)
	if err = cmp.Or(err, out.Close(), os.Chmod(out.Name(), mode)); err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

// moveInto moves each file under from to the same path under to, over the
// file that is there. The folders of to are left as they are, with
// whatever else they hold. It says where it could not move a file to, and
// goes on with the rest. What is not there any more, as when the tests
// cleared it away, is nothing to move.
func moveInto(from, to string) error {
	var left []string
	filepath.WalkDir(from, func(file string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(from, file)
		if err == nil && !entry.IsDir() {
			err = moveTo(file, filepath.Join(to, rel))
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			left = append(left, fmt.Sprintf("%s (%v)", filepath.Join(to, rel), reason(err)))
		}
		return nil
	})
	if more := len(left) - mostLeft; more > 0 {
		left = append(left[:mostLeft], fmt.Sprintf("and %d more", more))
	}
	if left == nil {
		return nil
	}
	return errors.New(strings.Join(left, ", "))
}

// mostLeft is how many of the files that could not be moved are named.
const mostLeft = 3

// reason is what went wrong, without the paths that an error of the file
// system names with it.
func reason(err error) error {
	var link *os.LinkError
	var path *fs.PathError
	switch {
	case errors.As(err, &link):
		return link.Err
	case errors.As(err, &path):
		return path.Err
	}
	return err
}

// Drop ends a run that was stopped, or never began: what it wrote in a
// folder of its own is cleared away, and the report before it is still
// the one there is.
func (a *Attempt) Drop() {
	if a != nil && a.own != "" {
		os.RemoveAll(a.own)
	}
}

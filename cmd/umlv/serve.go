package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/live"
	"uml-viewer-neo/internal/policy"
)

// tick is how often a served repo's files are looked at for changes.
var tick = 500 * time.Millisecond

// errStopped is what comes of a scan that was running when the serving was
// stopped.
var errStopped = errors.New("stopped")

// serve scans the repo, serves its page on this machine alone, and scans
// again each time a file changes, until ctx is done. Every open copy of the
// page is told of each scan, and draws it in place. Only the first scan
// runs the tests, with --metrics, and writes a policy where there is none:
// the ones after it read the coverage reports again, as a plain run does,
// and a report that is written anew is a change like any other. A later
// scan that fails is said, to the open pages too, and the last good page
// stays. A scan that is running when ctx is done is given up: nothing of
// it is written, shown or opened.
func serve(ctx context.Context, o options, stdout, stderr io.Writer, open func(string) error, now func() time.Time) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", o.port))
	if err != nil {
		return fmt.Errorf("could not serve on port %d (%v); pass --port to choose another", o.port, err)
	}
	defer ln.Close()
	stdout, stderr = quiet{ctx, stdout}, quiet{ctx, stderr}
	scan := func() (result, error) {
		return until(ctx, o.clearing(), func() (result, error) { return scanned(ctx, o, stdout, stderr, now) })
	}
	w := watching(o.root) // before the scan: what is saved while it runs is news
	r, err := scan()
	if errors.Is(err, errStopped) {
		return nil
	}
	if err != nil {
		return err
	}
	s := live.NewServer()
	if err := show(s, r); err != nil {
		return err
	}
	go http.Serve(ln, s)
	url := "http://" + ln.Addr().String() + "/"
	fmt.Fprintf(stdout, "umlv: serving %s, and scanning again when a file changes; Ctrl-C stops\n", url)
	openPage(o, url, open, stderr)

	// A scan that reads other reports than the one before changes the
	// stamp by that alone, and one more scan follows it: rare, and harmless.
	o.later = true
	reports := r.reports
	live.Watch(ctx, tick, w.first(reports), func() string { return w.stamp(reports) }, func() {
		r, err := scan()
		if err == nil {
			err = show(s, r)
		}
		switch {
		case errors.Is(err, errStopped):
		case err != nil:
			fmt.Fprintln(stderr, "umlv:", explain(err))
			s.Fail(explain(err))
		default:
			reports = r.reports
		}
	})
	return nil
}

// watch is what a served repo is watched by: the files a scan reads. They
// are its sources, its policy and its coverage reports.
type watch struct {
	root, policy string
	// The sources and the policy as they were before the first scan. A
	// policy that was not there counts as the one that scan wrote.
	sources, written string
}

func watching(root string) watch {
	w := watch{root: root, policy: filepath.Join(root, filepath.FromSlash(policy.File))}
	w.sources = live.Tree(root, isSource)
	if _, err := os.Stat(w.policy); err == nil {
		w.written = live.Files([]string{w.policy})
	}
	return w
}

// isSource is whether a scan reads a file of this name.
func isSource(name string) bool { return lang.Reads(name, languages) }

// stamp is the mark of the files now, the reports being where the last scan
// looked for them.
func (w watch) stamp(reports []string) string {
	return live.Tree(w.root, isSource) + live.Files([]string{w.policy}) + live.Files(reports)
}

// first is the mark of the files as the first scan found them: the reports
// as they are after it, which may have written them, and the rest as it
// was before, so that what was saved meanwhile is seen to have changed.
func (w watch) first(reports []string) string {
	if w.written == "" {
		w.written = live.Files([]string{w.policy})
	}
	return w.sources + w.written + live.Files(reports)
}

// until returns what the scan makes, or errStopped once ctx is done. A
// scan cannot be stopped half way, so it is left to end by itself: it
// writes nothing once ctx is done, and says nothing. It is waited for no
// longer than clearing, which is what its tests need to clear up after
// themselves. One that fails is asked whether ctx is about to be done: it
// may have failed of the Ctrl-C.
func until(ctx context.Context, clearing time.Duration, scan func() (result, error)) (result, error) {
	type made struct {
		r   result
		err error
	}
	done := make(chan made, 1)
	go func() {
		r, err := scan()
		done <- made{r, err}
	}()
	var m made
	select {
	case m = <-done:
	case <-ctx.Done():
		select {
		case <-done:
		case <-time.After(clearing):
		}
	}
	if ctx.Err() != nil || (m.err != nil && stopping(ctx)) {
		return result{}, errStopped
	}
	return m.r, m.err
}

// quiet passes on what is written until ctx is done.
type quiet struct {
	ctx context.Context
	w   io.Writer
}

func (q quiet) Write(p []byte) (int, error) {
	if q.ctx.Err() != nil {
		return len(p), nil
	}
	return q.w.Write(p)
}

// show gives the server the page a scan wrote, and its data.
func show(s *live.Server, r result) error {
	data, err := json.Marshal(r.page)
	if err != nil {
		return err
	}
	s.Show(r.html, data)
	return nil
}

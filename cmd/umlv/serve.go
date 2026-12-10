package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"uml-viewer-neo/internal/live"
)

// tick is how often a served repo's files are looked at for changes.
var tick = 500 * time.Millisecond

// serve scans the repo, serves its page on this machine alone, and scans
// again each time a file changes, until ctx is done. Every open copy of the
// page is told of each scan, and draws it in place. Only the first scan
// runs the tests, with --metrics: the ones after it read the coverage
// reports again, as a plain run does, and a report that is written anew is
// a change like any other. A later scan that fails is said, to the open
// pages too, and the last good page stays.
func serve(ctx context.Context, o options, stdout, stderr io.Writer, open func(string) error, now func() time.Time) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", o.port))
	if err != nil {
		return fmt.Errorf("could not serve on port %d (%v); pass --port to choose another", o.port, err)
	}
	defer ln.Close()
	tree := live.Tree(o.root) // before the scan: what is saved while it runs is news
	r, err := scanned(o, stdout, stderr, now)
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
	o.metrics = false
	read := r.read
	stamp := func() string { return live.Tree(o.root) + live.Files(read) }
	live.Watch(ctx, tick, tree+live.Files(read), stamp, func() {
		r, err := scanned(o, stdout, stderr, now)
		if err == nil {
			err = show(s, r)
		}
		if err != nil {
			fmt.Fprintln(stderr, "umlv:", explain(err))
			s.Fail(explain(err))
			return
		}
		read = r.read
	})
	return nil
}

// show gives the server the page a scan wrote, and its data.
func show(s *live.Server, r result) error {
	html, err := os.ReadFile(r.out)
	if err != nil {
		return err
	}
	data, err := json.Marshal(r.page)
	if err != nil {
		return err
	}
	s.Show(html, data)
	return nil
}

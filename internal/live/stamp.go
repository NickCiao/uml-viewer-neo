// Package live keeps an open page up to date: it notices when a repo's
// files change, and serves the page with a channel that tells every open
// copy of it about each new scan.
package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Folders no source is kept in, and that can hold more files than the rest
// of a repo put together.
var skipped = map[string]bool{"node_modules": true, "__pycache__": true, "site-packages": true}

// Tree is a mark of the state of the files under root that a scan reads,
// which read tells by their names: it changes whenever one of them is
// added, removed or written. Any other file, a log that is written all day
// say, changes nothing. It leaves out the folders nobody edits by hand:
// those whose names start with a dot, the packages a tool fetched, cargo's
// target and a Python virtual environment.
func Tree(root string, read func(name string) bool) string {
	var lines []string
	walk(root, read, true, &lines)
	return mark(lines)
}

// Files is a mark of the state of the files named, wherever they are, such
// as the policy and the coverage reports in .umlv. One that is missing
// counts as that.
func Files(files []string) string {
	lines := make([]string, len(files))
	for i, file := range files {
		lines[i] = line(file)
	}
	return mark(lines)
}

func mark(lines []string) string {
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:8])
}

// line is what the stamp holds of one file: its path, size and time of
// writing, or that it is not there.
func line(file string) string {
	st, err := os.Stat(file)
	if err != nil || st.IsDir() {
		return file + " -"
	}
	return fmt.Sprintf("%s %d %d", file, st.Size(), st.ModTime().UnixNano())
}

// walk adds a line for each file under dir that a scan reads. A folder that
// cannot be read adds none: what is in it cannot be scanned either. top is
// whether dir is the repo itself.
func walk(dir string, read func(name string) bool, top bool, lines *[]string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	if names["pyvenv.cfg"] && !top {
		return // a Python virtual environment, whatever it is called; one made of the repo itself still has the repo's code
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		switch {
		case e.IsDir():
			if watched(e.Name(), names) && !mutmutWork(path) {
				walk(path, read, false, lines)
			}
		case read(e.Name()):
			*lines = append(*lines, line(path))
		}
	}
}

// mutmutWork is whether a folder is one mutmut keeps its mutated copies of
// a Python repo's code in, which it rewrites as it runs. The rule is the
// scan's (lang.MutmutWork), written out here so that this package needs no
// other: mutmut's stats in the folder, whatever it is called, or its
// results beside a copy in one called mutants.
func mutmutWork(dir string) bool {
	if st, err := os.Stat(filepath.Join(dir, "mutmut-stats.json")); err == nil && !st.IsDir() {
		return true
	}
	if filepath.Base(dir) != "mutants" {
		return false
	}
	found := false
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".py.meta") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// watched is whether a folder is one to look in, given the names beside it.
func watched(name string, beside map[string]bool) bool {
	if strings.HasPrefix(name, ".") || skipped[name] {
		return false
	}
	return name != "target" || !beside["Cargo.toml"] // cargo's build output
}

// A look at the files is paced so that looking takes at most one part in
// this many of the time: a repo too big to stamp in a twentieth of a second
// is looked at less often.
const pace = 10

// patience is how many looks in a row may find the files changed again
// before they are scanned as they are: files that never hold still, such
// as one a tool writes every moment, do not keep the page waiting for ever.
const patience = 6

// Watch calls changed each time the stamp is no longer the one scanned and
// has then held still from one look to the next, so that files saved
// together are scanned together; when it will not hold still, it calls
// changed all the same once its patience is at an end. It looks every so
// often, and less often when a look takes long. scanned is the stamp of
// the files as the last scan saw them. changed runs on Watch's own
// goroutine: what is saved while it runs is seen at the next look. Watch
// returns when ctx is done.
func Watch(ctx context.Context, every time.Duration, scanned string, stamp func() string, changed func()) {
	last, wait, restless := scanned, every, 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		began := time.Now()
		now := stamp()
		wait = max(every, pace*time.Since(began))
		switch {
		case now == scanned:
			restless = 0
		case now == last || restless == patience:
			scanned, restless = now, 0
			changed()
		default:
			restless++
		}
		last = now
	}
}

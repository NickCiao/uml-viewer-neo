package lang

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// What mutmut, Python's mutation tool, writes where it keeps its work: the
// folder it is called unless mutmut's mutants_dir setting says otherwise,
// what ends the name of its results for one code file, and its stats.
const (
	MutmutFolder = "mutants"
	MutmutMeta   = ".py.meta"
	MutmutStats  = "mutmut-stats.json"
)

// MutmutWork reports whether dir is a folder mutmut keeps its work in:
// copies of the code, the tests and whatever else is beside them, which
// are none of the repo's, in whatever language they are. It is told by
// what mutmut writes there. Its stats tell it whatever the folder is
// called. A first run whose tests fail leaves no stats, only its results
// beside the copies, and those tell it under mutmut's own name for it. A
// folder of the repo's own that is only called mutants is neither.
func MutmutWork(dir string) bool {
	if st, err := os.Stat(filepath.Join(dir, MutmutStats)); err == nil && !st.IsDir() {
		return true
	}
	if filepath.Base(dir) != MutmutFolder {
		return false
	}
	found := false
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), MutmutMeta) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// UnderMutmutWork reports whether the folder at rel, a path from root, is
// one mutmut keeps its work in, or is in one.
func UnderMutmutWork(root, rel string) bool {
	dir := root
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		dir = filepath.Join(dir, part)
		if MutmutWork(dir) {
			return true
		}
	}
	return false
}

package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/norlinga/trellis/internal/fingerprint"
)

// physical returns a path that still names the same file after it is cleaned.
// Cleaning link/.. drops the link, and discovery does not enter a linked
// folder. A path without these problems comes back as written, so that output
// keeps the form that the user typed.
func physical(path string) string {
	linked := false
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Stat(path)
		linked = err == nil && target.IsDir()
	}
	if !linked && !strings.Contains(path, "..") {
		return path
	}
	dir, name := path, ""
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		dir, name = filepath.Split(path)
	}
	real, err := fingerprint.RealDir(dir)
	if err != nil {
		return path // the command reports the missing folder
	}
	if clean, err := filepath.Abs(dir); err == nil && !linked {
		a, errA := os.Stat(clean)
		b, errB := os.Stat(real)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return path
		}
	}
	return filepath.Join(real, name)
}

// searchRoots returns the folders and files that a command searches.
func searchRoots(args []string) []string {
	if len(args) == 0 {
		return []string{"."}
	}
	roots := make([]string, len(args))
	for i, arg := range args {
		roots[i] = physical(arg)
	}
	return roots
}

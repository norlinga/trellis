package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/spf13/cobra"

	"github.com/norlinga/trellis/internal/fingerprint"
)

const coverageFile = ".trellis-coverage"

type coverageScope struct {
	include, exclude []string
}

func newCoverageCmd() *cobra.Command {
	var scope coverageScope
	var check bool
	cmd := &cobra.Command{
		Use:   "coverage [directory]",
		Short: "List missing sidecars, missing sources and reconciliation totals",
		Long: "Scan all regular files outside hidden directories. Limit the scope with " +
			".trellis-coverage or repeatable, root-relative glob flags. Excludes win. " +
			"Use ** for zero or more directories. The report does not run tests.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := "."
			if len(args) != 0 {
				root = args[0]
			}
			return reportCoverage(cmd, root, scope, check)
		},
	}
	cmd.Flags().StringArrayVar(&scope.include, "include", nil, "add a source glob (e.g. 'app/**/*.rb')")
	cmd.Flags().StringArrayVar(&scope.exclude, "exclude", nil, "exclude a source glob (e.g. 'app/generated/**')")
	cmd.Flags().BoolVar(&check, "check", false, "fail on missing sidecars, missing sources or an empty scope")
	return cmd
}

func (s *coverageScope) load(root string) error {
	name := filepath.Join(root, coverageFile)
	data, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, pattern, _ := strings.Cut(line, " ")
		pattern = strings.TrimSpace(pattern)
		switch key {
		case "include":
			s.include = append(s.include, pattern)
		case "exclude":
			s.exclude = append(s.exclude, pattern)
		default:
			return fmt.Errorf("%s:%d: expected include or exclude followed by a glob", name, i+1)
		}
	}
	for _, patterns := range [][]string{s.include, s.exclude} {
		for _, pattern := range patterns {
			if !fs.ValidPath(pattern) || pattern == "." || !doublestar.ValidatePattern(pattern) {
				return fmt.Errorf("invalid root-relative coverage glob %q", pattern)
			}
		}
	}
	return nil
}

func matchesCoverage(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if doublestar.MatchUnvalidated(pattern, name) {
			return true
		}
	}
	return false
}

type coveragePair struct{ source, sidecar bool }

// Match both halves on the source name so that deletion of a source file
// cannot hide its remaining sidecar. Only regular files count as either half.
func (s coverageScope) discover(root string) (map[string]coveragePair, error) {
	pairs := make(map[string]coveragePair)
	err := fs.WalkDir(os.DirFS(root), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name != "." && strings.HasPrefix(entry.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if name == "." {
			return fmt.Errorf("%s is not a directory", root)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		source, sidecar := strings.CutSuffix(name, ".trellis")
		if source == coverageFile || strings.HasSuffix(source, ".trellis-policy") ||
			(len(s.include) > 0 && !matchesCoverage(s.include, source)) || matchesCoverage(s.exclude, source) {
			return nil
		}
		pair := pairs[source]
		if sidecar {
			pair.sidecar = true
		} else {
			pair.source = true
		}
		pairs[source] = pair
		return nil
	})
	return pairs, err
}

func reportCoverage(cmd *cobra.Command, root string, scope coverageScope, check bool) error {
	if err := scope.load(root); err != nil {
		return err
	}
	pairs, err := scope.discover(root)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(pairs))
	for name := range pairs {
		names = append(names, name)
	}
	sort.Strings(names)
	var missing, orphans, invalid, current, untracked, drift, linked int
	out := cmd.OutOrStdout()
	for _, name := range names {
		pair := pairs[name]
		switch {
		case !pair.source:
			orphans++
			fmt.Fprintf(out, "missing source: %s.trellis\n", name)
		case !pair.sidecar:
			missing++
			fmt.Fprintf(out, "missing sidecar: %s\n", name)
		default:
			state, err := fingerprint.InspectWithin(filepath.Join(root, filepath.FromSlash(name)+".trellis"), root)
			if err != nil {
				invalid++
				fmt.Fprintf(out, "inspection failed: %s.trellis: %v\n", name, err)
				continue
			}
			if len(state.Tests) > 0 {
				linked++
			}
			switch status := state.Status(); status {
			case "current":
				current++
			case "untracked":
				untracked++
			default:
				drift++
				fmt.Fprintf(out, "drift: %s.trellis: %s\n", name, status)
			}
		}
	}
	sources := len(pairs) - orphans
	fmt.Fprintf(out, "sources: %d\npaired: %d\nmissing sidecars: %d\nmissing sources: %d\n",
		sources, sources-missing, missing, orphans)
	fmt.Fprintf(out, "current: %d\nuntracked: %d\ndrift: %d\ninspection failures: %d\nwith test references: %d\n",
		current, untracked, drift, invalid, linked)
	if invalid > 0 {
		return errors.New("coverage inspection failed")
	}
	if check && (sources == 0 || missing+orphans != 0) {
		return errors.New("coverage requires at least one source and a sidecar for each source in scope, with no missing sources")
	}
	return nil
}

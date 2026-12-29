package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/spf13/cobra"

	"github.com/norlinga/trellis/internal/coverage"
	"github.com/norlinga/trellis/internal/fingerprint"
)

const coverageFile = coverage.File

func newCoverageCmd() *cobra.Command {
	var scope coverage.Scope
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
				root = physical(args[0])
			}
			return reportCoverage(cmd, root, scope, check)
		},
	}
	cmd.Flags().StringArrayVar(&scope.Include, "include", nil, "add a source glob (e.g. 'app/**/*.rb')")
	cmd.Flags().StringArrayVar(&scope.Exclude, "exclude", nil, "exclude a source glob (e.g. 'app/generated/**')")
	cmd.Flags().BoolVar(&check, "check", false, "fail on missing sidecars, missing sources or an empty scope")
	return cmd
}

func reportCoverage(cmd *cobra.Command, root string, scope coverage.Scope, check bool) error {
	pairs, err := scope.Discover(root)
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
		case !pair.Source:
			orphans++
			fmt.Fprintf(out, "missing source: %s.trellis\n", name)
		case !pair.Sidecar:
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

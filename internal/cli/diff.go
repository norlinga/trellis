package cli

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/norlinga/trellis/internal/changes"
	"github.com/norlinga/trellis/internal/fingerprint"
	"github.com/norlinga/trellis/internal/graph"
	"github.com/spf13/cobra"
)

func newDiffCmd() *cobra.Command {
	var base string
	cmd := &cobra.Command{
		Use:   "diff [directory]",
		Short: "Compare contracts, sources, and referenced tests against a Git revision",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) > 0 {
				dir = physical(args[0])
			}
			return diffContracts(cmd.OutOrStdout(), dir, base)
		},
	}
	cmd.Flags().StringVar(&base, "base", "HEAD", "Git revision to compare with the working tree")
	return cmd
}

func graphOf(contracts map[string]*changes.Contract) *graph.Graph {
	var files []*graph.Sidecar
	for _, c := range contracts {
		files = append(files, c.Sidecar)
	}
	return graph.Build(files)
}

func consumers(g *graph.Graph, name string) string {
	seen := map[string]bool{}
	for _, edge := range g.Dependents(g.Lookup(name)) {
		seen[edge.From.Path] = true
	}
	if len(seen) == 0 {
		return "none"
	}
	return strings.Join(slices.Sorted(maps.Keys(seen)), ", ")
}

func diffContracts(out io.Writer, dir, base string) error {
	// Git compares real folders, and names files relative to them.
	dir, err := fingerprint.RealDir(dir)
	if err != nil {
		return err
	}
	baseline, err := changes.Open(dir, base, false)
	if err != nil {
		return err
	}
	if err := baseline.CompareWorkingTree(); err != nil {
		return err
	}
	saved, err := baseline.Contracts()
	if err != nil {
		return err
	}
	old := map[string]*changes.Contract{}
	for _, name := range slices.Sorted(maps.Keys(saved)) {
		if old[name], err = changes.Parse(name, saved[name]); err != nil {
			return fmt.Errorf("%s: %w", base, err)
		}
	}
	now, err := workingContracts(dir)
	if err != nil {
		return err
	}
	before, after := graphOf(old), graphOf(now)
	all := maps.Clone(old)
	maps.Copy(all, now)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		a, b := old[name], now[name]
		var report strings.Builder
		deltas := changes.Compare(a, b)
		if a == nil {
			fmt.Fprintln(&report, "  Contract added")
			a = &changes.Contract{}
		} else if b == nil {
			fmt.Fprintln(&report, "  Contract removed")
			b = &changes.Contract{}
		}
		for _, d := range deltas {
			fmt.Fprintf(&report, "  %s\n", d.Section)
			for _, item := range d.Removed {
				fmt.Fprintln(&report, "    -", item)
			}
			for _, item := range d.Added {
				fmt.Fprintln(&report, "    +", item)
			}
		}
		for _, key := range a.Fingerprints {
			if !slices.Contains(b.Fingerprints, key) {
				fmt.Fprintf(&report, "  Review fingerprint removed: %s\n", key)
			}
		}
		if a.Note != b.Note {
			fmt.Fprintf(&report, "  Reconciliation: %s -> %s\n", a.Note, b.Note)
		}
		tests := slices.Concat(a.Tests, b.Tests)
		slices.Sort(tests)
		for i, file := range append([]string{graph.SourcePathFor(name)}, slices.Compact(tests)...) {
			if !filepath.IsLocal(file) {
				continue
			}
			label := "Implementation"
			if i > 0 {
				label = "Test " + file
			}
			change, err := baseline.Change(file)
			if err != nil {
				return err
			}
			if change != "" {
				fmt.Fprintf(&report, "  %s %s\n", label, change)
			}
		}
		if report.Len() > 0 {
			fmt.Fprintf(out, "%s\n%s  Direct consumers before: %s\n  Direct consumers after: %s\n", name, &report, consumers(before, name), consumers(after, name))
		}
	}
	return nil
}

func workingContracts(dir string) (map[string]*changes.Contract, error) {
	files, err := graph.DiscoverTrellisFiles([]string{dir})
	if err != nil {
		return nil, err
	}
	now := map[string]*changes.Contract{}
	for _, file := range files {
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return nil, err
		}
		name := filepath.ToSlash(rel)
		now[name], err = changes.Parse(name, data)
		if err != nil {
			return nil, err
		}
	}
	return now, nil
}

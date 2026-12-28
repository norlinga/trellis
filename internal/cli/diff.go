package cli

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/parser"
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
				dir = args[0]
			}
			return diffContracts(cmd.OutOrStdout(), dir, base)
		},
	}
	cmd.Flags().StringVar(&base, "base", "HEAD", "Git revision to compare with the working tree")
	return cmd
}

type contractView struct {
	sidecar      *graph.Sidecar
	entries      map[string][]string
	tests        []string
	note         string
	fingerprints []string
}

func readContract(name string, data []byte) (contractView, error) {
	var view contractView
	tree, err := parser.Parse(data)
	if err != nil {
		return view, err
	}
	defer tree.Close()
	root := tree.RootNode()
	if root.HasError() {
		return view, fmt.Errorf("%s: invalid sidecar", name)
	}
	sc, err := graph.Extract(tree, data, name)
	if err != nil {
		return view, err
	}
	view.sidecar = sc
	view.entries = map[string][]string{"Feature": {sc.FeatureName}, "Summary": {sc.FeatureSummary}}
	if fm := root.ChildByFieldName("frontmatter"); fm != nil {
		for i := uint(0); i < fm.NamedChildCount(); i++ {
			entry := fm.NamedChild(i)
			if entry.Kind() != "frontmatter_entry" {
				continue
			}
			key := entry.ChildByFieldName("key").Utf8Text(data)
			value := entry.ChildByFieldName("value").Utf8Text(data)
			switch key {
			case "@reviewed":
				continue
			case "@source-hash", "@contract-hash", "@verification-hash":
				view.fingerprints = append(view.fingerprints, key)
				continue
			case "@reconciliation":
				view.note = value
				continue
			case "@test":
				test := strings.Trim(value, "\"")
				if test != "" && !filepath.IsAbs(test) {
					view.tests = append(view.tests, path.Join(path.Dir(name), filepath.ToSlash(test)))
				}
			}
			view.entries["Metadata"] = append(view.entries["Metadata"], entry.Utf8Text(data))
		}
	}
	feature := root.ChildByFieldName("feature")
	for i := uint(0); i < feature.NamedChildCount(); i++ {
		block := feature.NamedChild(i)
		switch block.Kind() {
		case "scenario_block":
			// Compare whole scenarios so that changing step order remains visible.
			var lines []string
			for _, line := range strings.Split(block.Utf8Text(data), "\n") {
				if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
					lines = append(lines, line)
				}
			}
			view.entries["Scenarios"] = append(view.entries["Scenarios"], strings.Join(lines, "\n      "))
		case "provides_block", "consumes_block", "invariants_block", "out_of_scope_block":
			section := strings.TrimSuffix(block.Child(0).Utf8Text(data), ":")
			for j := uint(0); j < block.NamedChildCount(); j++ {
				entry := block.NamedChild(j)
				if entry.Kind() != "comment" {
					view.entries[section] = append(view.entries[section], strings.TrimSpace(strings.TrimPrefix(entry.Utf8Text(data), "-")))
				}
			}
		}
	}
	return view, nil
}

type revision map[string]contractView

func (r revision) graph() *graph.Graph {
	var files []*graph.Sidecar
	for _, v := range r {
		files = append(files, v.sidecar)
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

func gitOutput(dir string, input io.Reader, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = input
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		return nil, fmt.Errorf("git %s: %s (%w)", args[0], strings.TrimSpace(string(exit.Stderr)), err)
	}
	return out, err
}

// Read blobs by object ID in one batch. No checkout or per-sidecar process.
func baseContracts(dir, base string) (revision, map[string]bool, error) {
	listing, err := gitOutput(dir, nil, "ls-tree", "-rz", "--end-of-options", base)
	if err != nil {
		return nil, nil, err
	}
	exists := map[string]bool{}
	var ids strings.Builder
	var names []string
	for _, record := range bytes.Split(listing, []byte{0}) {
		header, file, ok := bytes.Cut(record, []byte{'\t'})
		if !ok || !bytes.HasPrefix(header, []byte("100")) {
			continue
		}
		name := string(file)
		exists[name] = true
		if !strings.HasSuffix(name, ".trellis") || strings.Contains(path.Dir("/"+name), "/.") {
			continue
		}
		names = append(names, name)
		fmt.Fprintln(&ids, strings.Fields(string(header))[2])
	}
	data, err := gitOutput(dir, strings.NewReader(ids.String()), "cat-file", "--batch")
	if err != nil {
		return nil, nil, err
	}
	reader := bufio.NewReader(bytes.NewReader(data))
	old := revision{}
	for _, name := range names {
		var id, kind string
		var size int
		if _, err := fmt.Fscanln(reader, &id, &kind, &size); err != nil {
			return nil, nil, err
		}
		blob := make([]byte, size+1)
		if _, err := io.ReadFull(reader, blob); err != nil {
			return nil, nil, err
		}
		old[name], err = readContract(name, blob[:size])
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", base, err)
		}
	}
	return old, exists, nil
}

func diffContracts(out io.Writer, dir, base string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	rev, err := gitOutput(dir, nil, "rev-parse", "--verify", "--end-of-options", base+"^{tree}")
	if err != nil {
		return err
	}
	tree := strings.TrimSpace(string(rev))
	old, exists, err := baseContracts(dir, tree)
	if err != nil {
		return err
	}
	changes, err := gitOutput(dir, nil, "diff", "--no-ext-diff", "--no-renames", "--relative", "--name-only", "-z", tree, "--", ".")
	if err != nil {
		return err
	}
	changed := map[string]bool{}
	for _, name := range strings.Split(string(changes), "\x00") {
		changed[name] = true
	}
	now, err := workingContracts(dir)
	if err != nil {
		return err
	}
	before, after := old.graph(), now.graph()
	all := maps.Clone(old)
	maps.Copy(all, now)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		a, b := old[name], now[name]
		var report strings.Builder
		if a.sidecar == nil {
			fmt.Fprintln(&report, "  Contract added")
		} else if b.sidecar == nil {
			fmt.Fprintln(&report, "  Contract removed")
		}
		for _, section := range []string{"Feature", "Summary", "Metadata", "Provides", "Consumes", "Invariants", "OutOfScope", "Scenarios"} {
			delta := contractDelta(a.entries[section], b.entries[section])
			if delta != "" {
				fmt.Fprintf(&report, "  %s\n%s", section, delta)
			}
		}
		for _, key := range a.fingerprints {
			if !slices.Contains(b.fingerprints, key) {
				fmt.Fprintf(&report, "  Review fingerprint removed: %s\n", key)
			}
		}
		if a.note != b.note {
			fmt.Fprintf(&report, "  Reconciliation: %s -> %s\n", a.note, b.note)
		}
		tests := slices.Concat(a.tests, b.tests)
		slices.Sort(tests)
		for i, file := range append([]string{graph.SourcePathFor(name)}, slices.Compact(tests)...) {
			if !filepath.IsLocal(file) {
				continue
			}
			label := "Implementation"
			if i > 0 {
				label = "Test " + file
			}
			_, err := os.Lstat(filepath.Join(dir, file))
			switch {
			case os.IsNotExist(err):
				if exists[file] {
					fmt.Fprintf(&report, "  %s removed\n", label)
				}
			case err != nil:
				return err
			case !exists[file]:
				fmt.Fprintf(&report, "  %s added\n", label)
			case changed[file]:
				fmt.Fprintf(&report, "  %s changed\n", label)
			}
		}
		if report.Len() > 0 {
			fmt.Fprintf(out, "%s\n%s  Direct consumers before: %s\n  Direct consumers after: %s\n", name, &report, consumers(before, name), consumers(after, name))
		}
	}
	return nil
}

// Preserve duplicates, but ignore the order of independent declarations.
func contractDelta(a, b []string) string {
	counts := map[string]int{}
	for _, item := range a {
		counts[item]--
	}
	for _, item := range b {
		counts[item]++
	}
	var out strings.Builder
	for _, item := range a {
		if counts[item] < 0 {
			fmt.Fprintln(&out, "    -", item)
			counts[item]++
		}
	}
	for _, item := range b {
		if counts[item] > 0 {
			fmt.Fprintln(&out, "    +", item)
			counts[item]--
		}
	}
	return out.String()
}

func workingContracts(dir string) (revision, error) {
	files, err := graph.DiscoverTrellisFiles([]string{dir})
	if err != nil {
		return nil, err
	}
	now := revision{}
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
		now[name], err = readContract(name, data)
		if err != nil {
			return nil, err
		}
	}
	return now, nil
}

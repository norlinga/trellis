package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/norlinga/trellis/internal/fingerprint"
	"github.com/norlinga/trellis/internal/graph"
	"github.com/spf13/cobra"
)

func newReconcileCmd() *cobra.Command {
	var check, require, initial, updated, unchanged bool
	var reason, expected string
	cmd := &cobra.Command{
		Use: "reconcile [path]", Short: "Check review fingerprints or record one explicit review",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			write := initial || updated || unchanged
			if write && (check || require) {
				return errors.New("check mode cannot record a review")
			}
			guarded := cmd.Flags().Changed("expect-review")
			if guarded && !write {
				return errors.New("--expect-review requires a review decision")
			}
			if !write && reason != "" {
				return errors.New("choose a review decision with --reason")
			}
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if info.IsDir() {
				if write {
					return errors.New("record one source file or sidecar at a time")
				}
				if strings.Contains(path, "..") {
					if path, err = fingerprint.RealDir(path); err != nil {
						return err
					}
				}
				paths, err := graph.DiscoverTrellisFiles([]string{path})
				if err != nil {
					return err
				}
				if len(paths) == 0 {
					return errors.New("no sidecars found")
				}
				pending := 0
				for _, p := range paths {
					s, err := fingerprint.InspectWithin(p, path)
					if err != nil {
						fmt.Fprintf(cmd.OutOrStdout(), "%s: %v\n", relPath(p), err)
						pending++
						continue
					}
					if reportState(cmd, s, require) {
						pending++
					}
				}
				if pending > 0 {
					return fmt.Errorf("%d sidecar(s) require review", pending)
				}
				return nil
			}
			if !strings.HasSuffix(path, ".trellis") {
				path += ".trellis"
			}
			// Name the real file before anything cleans link/.. from the path.
			if dir, name := filepath.Split(path); strings.Contains(dir, "..") {
				real, err := fingerprint.RealDir(dir)
				if err != nil {
					return err
				}
				path = filepath.Join(real, name)
			}
			// A single file uses the invocation directory for sibling test trees.
			root := "."
			abs, err := filepath.Abs(path)
			if err != nil {
				return err
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			if !resolvedWithin(cwd, filepath.Dir(abs)) {
				root = filepath.Dir(abs)
			}
			s, err := fingerprint.InspectWithin(path, root)
			if err != nil {
				return err
			}
			if !write {
				if reportState(cmd, s, require) {
					return errors.New("review required")
				}
				return nil
			}
			if guarded && expected != s.ReviewID() {
				return errors.New("review inputs changed, inspect the saved files again")
			}
			if strings.TrimSpace(reason) == "" {
				return errors.New("supply --reason to record the review")
			}
			decision := "unchanged contract"
			switch {
			case initial:
				decision = "initial review"
			case updated:
				decision = "updated contract"
			}
			switch {
			case (s.Status() == "untracked") != initial:
				return errors.New("use --init only for a first review")
			case s.Status() == "current":
				return errors.New("already current")
			case !initial && updated != s.ContractChanged():
				return errors.New("review decision disagrees with contract fingerprint")
			}
			data, err := s.Render(decision + ": " + strings.TrimSpace(reason))
			if err != nil {
				return err
			}
			if err := saveReview(s, root, data); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", relPath(path), decision)
			return nil
		}}
	f := cmd.Flags()
	f.BoolVar(&check, "check", false, "report drift without writing (default)")
	f.BoolVar(&require, "require", false, "also fail for sidecars without fingerprints")
	f.BoolVar(&initial, "init", false, "record the first review")
	f.BoolVar(&updated, "updated-contract", false, "acknowledge a changed contract")
	f.BoolVar(&unchanged, "unchanged-contract", false, "acknowledge changes that preserve the contract")
	f.StringVar(&expected, "expect-review", "", "record only if the inspected review ID still matches")
	f.StringVar(&reason, "reason", "", "explain the review decision")
	cmd.MarkFlagsMutuallyExclusive("init", "updated-contract", "unchanged-contract")
	return cmd
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

// An editor can name files through a symlinked workspace while the process
// sees the resolved working directory. Compare both after resolution.
func resolvedWithin(root, path string) bool {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	path, err = filepath.EvalSymlinks(path)
	return err == nil && within(root, path)
}

func reportState(cmd *cobra.Command, s *fingerprint.State, require bool) bool {
	status := s.Status()
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", relPath(s.Path), status)
	return status != "current" && (require || status != "untracked")
}

// Write beside the original so rename is atomic. Check the staged review
// against the live inputs and refuse to overwrite concurrent sidecar edits.
func saveReview(s *fingerprint.State, root string, data []byte) error {
	info, err := os.Lstat(s.Path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".review-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(info.Mode().Perm())
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	live, err := fingerprint.InspectWithin(s.Path, root)
	if err != nil {
		return err
	}
	if !bytes.Equal(live.Raw, s.Raw) || !s.SameInputs(live) {
		return errors.New("files changed during review, retry")
	}
	return os.Rename(f.Name(), s.Path)
}

// Package evidence reads saved contracts, sources and linked tests for tools.
// It never writes, and it leaves protocol types to its callers.
package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/norlinga/trellis/internal/fingerprint"
)

// Review is the saved fingerprint state of one contract. Paths are absolute.
type Review struct {
	Status          string
	ID              string
	ContractChanged bool
	Tests           []string
	Missing         string // the absent input, when it lies inside the root
	Detail          string
	Malformed       bool   // Detail describes the sidecar text itself
	Raw             []byte // the sidecar bytes behind ID, nil if unavailable
}

// InScope reports whether path names a sidecar that discovery under root
// would visit. It compares names only, so resolve symlinks separately.
func InScope(root, path string) bool {
	if root == "" || !strings.HasSuffix(path, ".trellis") {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	for _, dir := range strings.Split(filepath.Dir(rel), string(filepath.Separator)) {
		if dir != "." && strings.HasPrefix(dir, ".") {
			return false
		}
	}
	return true
}

func unavailable(err error) *Review {
	return &Review{Status: "unavailable", Detail: err.Error()}
}

// SavedReview returns nil for a missing sidecar or one outside root.
func SavedReview(root, path string) *Review {
	if !InScope(root, path) {
		return nil
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return unavailable(err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return unavailable(err)
	}
	// InspectWithin checks linked tests and rejects symlink leaves. Check
	// parent directories too, before reading the sidecar or paired source.
	if !InScope(base, resolved) {
		return nil
	}
	state, err := fingerprint.InspectWithin(path, root)
	if err != nil {
		result := unavailable(err)
		var malformed *fingerprint.MalformedError
		result.Malformed = errors.As(err, &malformed)
		// A first inspection can fail before we have a list of linked tests.
		// Name the missing local input so that callers can watch for it.
		var pe *os.PathError
		if errors.Is(err, os.ErrNotExist) && errors.As(err, &pe) {
			if rel, e := filepath.Rel(base, pe.Path); e == nil && filepath.IsLocal(rel) {
				result.Missing = filepath.Join(root, rel)
			}
		}
		return result
	}
	result := &Review{Status: state.Status(), ID: state.ReviewID(), ContractChanged: state.ContractChanged(), Raw: state.Raw}
	for _, test := range state.Tests {
		result.Tests = append(result.Tests, filepath.Join(filepath.Dir(path), test))
	}
	return result
}

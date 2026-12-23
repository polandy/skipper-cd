package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/polandy/skipper-cd/internal/commitstatus"
)

// commitPattern is a full or abbreviated commit SHA; seven characters is git's shortest default abbreviation.
var commitPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// errCommitFormat tells a caller what commitPattern accepts.
const errCommitFormat = "commit: give 7 to 64 hex characters of a commit SHA"

// maxNamedMatches caps the commits an ambiguous prefix's error names.
const maxNamedMatches = 5

// AmbiguousCommitError is a prefix that matches several commits.
type AmbiguousCommitError struct {
	Prefix  string
	Matches []string
}

func (e *AmbiguousCommitError) Error() string {
	return fmt.Sprintf("commit %s is ambiguous (%s); give more characters", e.Prefix, strings.Join(e.Matches[:min(len(e.Matches), maxNamedMatches)], ", "))
}

// CommitHandler serves GET /api/v1/commits/{sha}; lookup gets a validated lower-case SHA or prefix.
func CommitHandler(lookup func(ctx context.Context, sha string) (commitstatus.Status, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sha := strings.ToLower(r.PathValue("sha"))
		if !commitPattern.MatchString(sha) {
			writeError(w, http.StatusBadRequest, errCommitFormat)
			return
		}
		status, err := lookup(r.Context(), sha)
		var ambiguous *AmbiguousCommitError
		switch {
		case errors.As(err, &ambiguous):
			writeError(w, http.StatusBadRequest, ambiguous.Error())
		case err != nil:
			slog.Warn("commit status: could not read the repo clone", "commit", sha, "err", err)
			writeError(w, http.StatusServiceUnavailable, "could not read the repo clone; see the log")
		default:
			writeJSON(w, status)
		}
	})
}

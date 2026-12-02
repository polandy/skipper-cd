// Package registry is a minimal read-only Registry HTTP API v2 client: tags and manifest digests only (ADR-0054).
package registry

import (
	"fmt"
	"strings"

	"github.com/polandy/skipper-cd/internal/imageref"
)

// dockerHubAPIHost is where the docker.io registry actually answers the v2 API.
const dockerHubAPIHost = "registry-1.docker.io"

// Reference is a parsed image reference normalized for API access; a short-image-id suffix (ADR-0053) is not a digest and is dropped.
type Reference struct {
	Host   string
	Repo   string
	Tag    string
	Digest string
}

// String renders the reference as repo:tag, without host or digest.
func (r Reference) String() string { return r.Repo + ":" + r.Tag }

// ParseReference parses like docker: the first segment is a host only if it has "." or ":" or is "localhost".
func ParseReference(s string) (Reference, error) {
	if s == "" {
		return Reference{}, fmt.Errorf("empty image reference")
	}
	name, tag, digest := imageref.Split(s)
	ref := Reference{Tag: tag, Digest: digest}
	if ref.Tag == "" {
		ref.Tag = imageref.DefaultTag
	}

	host := "docker.io"
	rest := name
	if first, remainder, ok := strings.Cut(name, "/"); ok &&
		(strings.ContainsAny(first, ".:") || first == "localhost") {
		host = first
		rest = remainder
	}
	if rest == "" {
		return Reference{}, fmt.Errorf("image reference %q has no repository", s)
	}

	switch host {
	case "docker.io", "index.docker.io":
		host = dockerHubAPIHost
		if !strings.Contains(rest, "/") {
			rest = "library/" + rest
		}
	}
	ref.Host = host
	ref.Repo = rest
	return ref, nil
}

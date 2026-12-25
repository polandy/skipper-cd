// Package relnotes reads release lists from forges and picks the span between two versions; it follows no link in a note.
package relnotes

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/polandy/skipper-cd/internal/imageref"
)

// Kind says how a source's releases are read.
type Kind string

// The kinds of sources.
const (
	KindGitHub Kind = "github"
	KindGitLab Kind = "gitlab"
	KindGitea  Kind = "gitea"
	KindPage   Kind = "page"
)

// Source says where the releases of a project are.
type Source struct {
	Kind              Kind
	Host, Owner, Repo string
	Page              string // kind "page": the address with {version}
}

const (
	hostGitHub    = "github.com"
	githubAPIHost = "api.github.com"
	hostGitLab    = "gitlab.com"
	ghcrPrefix    = "ghcr.io/"
	giteaPrefix   = "gitea+"
	// versionPlaceholder stands for the version in a page address.
	versionPlaceholder = "{version}"
)

// APIHost is the host that the requests for s go to.
func (s Source) APIHost() string {
	if s.Kind == KindGitHub {
		return githubAPIHost
	}
	return s.Host
}

// kindByHost names the forges a label may point to.
var kindByHost = map[string]Kind{
	hostGitHub:     KindGitHub,
	hostGitLab:     KindGitLab,
	"codeberg.org": KindGitea,
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ParseSource turns an image source label into a Source by the strict rule; ok is false for anything else.
func ParseSource(label string) (Source, bool) {
	u, err := url.Parse(label)
	// A bare "?" or "#" leaves no trace in the parsed fields.
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(label, "?#") {
		return Source{}, false
	}
	host := strings.ToLower(u.Host)
	kind, known := kindByHost[host]
	path, rooted := strings.CutPrefix(u.EscapedPath(), "/")
	if !known || !rooted {
		return Source{}, false
	}
	return newSource(kind, host, strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git"))
}

// ParseConfigSource turns a release_notes value from the config into a Source.
func ParseConfigSource(value string) (Source, bool) {
	if src, ok := ParseSource(value); ok {
		return src, true
	}
	if address, ok := strings.CutPrefix(value, giteaPrefix); ok {
		return parseGiteaSource(address)
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || !strings.Contains(value, versionPlaceholder) {
		return Source{}, false
	}
	return Source{Kind: KindPage, Host: u.Host, Page: value}, true
}

// parseGiteaSource reads "https://host/owner/repo" of a Gitea or Forgejo of any host.
func parseGiteaSource(address string) (Source, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(address, "?#") {
		return Source{}, false
	}
	path, rooted := strings.CutPrefix(u.EscapedPath(), "/")
	if !rooted || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return Source{}, false
	}
	return newSource(KindGitea, strings.ToLower(u.Host), path)
}

// FromImage returns the GitHub source of a ghcr.io/owner/repo image.
func FromImage(ref string) (Source, bool) {
	name, _, _ := imageref.Split(ref)
	path, ghcr := strings.CutPrefix(name, ghcrPrefix)
	if !ghcr {
		return Source{}, false
	}
	return newSource(KindGitHub, hostGitHub, path)
}

// newSource builds a Source from "owner/repo".
func newSource(kind Kind, host, path string) (Source, bool) {
	owner, repo, _ := strings.Cut(path, "/")
	if !validName(owner) || !validName(repo) {
		return Source{}, false
	}
	return Source{Kind: kind, Host: host, Owner: owner, Repo: repo}, true
}

func validName(s string) bool { return s != "." && s != ".." && nameRe.MatchString(s) }

// Package repourl knows the forms of a Git remote URL — pure string work, no I/O.
package repourl

import (
	"net/url"
	"strings"
)

// WebURL derives the forge browse URL from a clone URL, dropping credentials; SSH forms map to https without the SSH port, "" when none can be derived.
func WebURL(cloneURL string) string {
	raw := strings.TrimSpace(cloneURL)
	if raw == "" {
		return ""
	}
	if host, path, ok := parseSCPLike(raw); ok {
		return buildWebURL("https", host, path)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	switch u.Scheme {
	case "http", "https":
		return buildWebURL(u.Scheme, u.Host, u.Path)
	case "ssh", "git":
		return buildWebURL("https", u.Hostname(), u.Path)
	default:
		return "" // file:// and local paths have no web UI
	}
}

// parseSCPLike splits "git@host:owner/repo.git"; false for URLs with a scheme and local paths.
func parseSCPLike(raw string) (host, path string, ok bool) {
	if strings.Contains(raw, "://") {
		return "", "", false
	}
	colon := strings.Index(raw, ":")
	if colon < 0 {
		return "", "", false
	}
	if slash := strings.Index(raw, "/"); slash >= 0 && slash < colon {
		return "", "", false // a path, not host:path
	}
	host, path, _ = strings.Cut(raw, ":")
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:] // drop the ssh user
	}
	if host == "" || path == "" {
		return "", "", false
	}
	return host, "/" + strings.TrimPrefix(path, "/"), true
}

// buildWebURL trims ".git" and trailing slashes; a path that trims to nothing yields "".
func buildWebURL(scheme, host, path string) string {
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	path = strings.TrimRight(path, "/")
	if host == "" || path == "" || path == "/" {
		return ""
	}
	return scheme + "://" + host + path
}

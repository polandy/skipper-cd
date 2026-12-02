package config

import (
	"fmt"
	"net/url"
)

// Peer is another skipper instance whose read data this one fans in (ADR-0048).
type Peer struct {
	// Name is the display label and identity key the merged UI groups and colours by; must be unique.
	Name string `yaml:"name"`

	// URL is the peer's skipper base URL, reachable from this instance.
	URL string `yaml:"url"`
}

// validatePeers requires a unique name and a valid http(s) URL per entry.
func validatePeers(peers []Peer) error {
	seen := make(map[string]bool, len(peers))
	for i, p := range peers {
		if p.Name == "" {
			return fmt.Errorf("peers[%d]: name is required (the host label shown in the UI)", i)
		}
		if seen[p.Name] {
			return fmt.Errorf("peers[%d]: duplicate peer name %q — peer names must be unique", i, p.Name)
		}
		seen[p.Name] = true
		if p.URL == "" {
			return fmt.Errorf("peers[%d] (%s): url is required (the peer's skipper base URL, e.g. http://host-b:8001)", i, p.Name)
		}
		if u, err := url.ParseRequestURI(p.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("peers[%d] (%s): url %q must be a valid http(s) URL", i, p.Name, p.URL)
		} else if u.User != nil {
			return fmt.Errorf("peers[%d] (%s): url must not embed credentials (user:pass@); remove them, a peer is read without authentication", i, p.Name)
		}
	}
	return nil
}

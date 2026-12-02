package config

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Enforced in internal/ui (RequireAllowedHost) and cmd/skipper (the bind); see ADR-0067.

// localhostName is the one accepted non-IP listen_address: it never resolves off the host.
const localhostName = "localhost"

// ListenAddr returns listen_address joined with port, ":<port>" when empty.
func (c *Config) ListenAddr() string {
	return net.JoinHostPort(c.ListenAddress, strconv.Itoa(c.Port))
}

// MetricsAddr returns listen_address joined with metrics_port, so the metrics follow the same bind as the UI.
func (c *Config) MetricsAddr() string {
	return net.JoinHostPort(c.ListenAddress, strconv.Itoa(c.MetricsPort))
}

// openUIWarning is the startup warning for a UI nothing narrows: no login, every interface, every Host.
func (c *Config) openUIWarning() (string, bool) {
	if c.UIEnabled == nil || !*c.UIEnabled || c.ListenAddress != "" || len(c.AllowedHosts) != 0 {
		return "", false
	}
	return "the web UI is open to every host that can reach port " + strconv.Itoa(c.Port) + ": it has no login, and listen_address and allowed_hosts are both empty — anyone on the network can read it and pause autosync; set listen_address: 127.0.0.1 behind a reverse proxy or authenticating gateway, or list the host names under allowed_hosts; in a container leave listen_address empty and publish the port on 127.0.0.1 instead", true
}

// validateListen checks listen_address and allowed_hosts.
func validateListen(listenAddress string, allowedHosts []string) error {
	if listenAddress != "" && !isBindableAddress(listenAddress) {
		if host, _, err := net.SplitHostPort(listenAddress); err == nil && isBindableAddress(host) {
			return fmt.Errorf("listen_address %q includes a port; give the address only (e.g. \"127.0.0.1\") — the port is set by port", listenAddress)
		}
		return fmt.Errorf("listen_address %q must be an IP address (e.g. \"127.0.0.1\" or \"::1\") or \"localhost\"; leave it empty to listen on every interface", listenAddress)
	}
	for i, h := range allowedHosts {
		if err := validateAllowedHost(h); err != nil {
			return fmt.Errorf("allowed_hosts[%d] %q: %w", i, h, err)
		}
	}
	return nil
}

func isBindableAddress(addr string) bool {
	return addr == localhostName || net.ParseIP(addr) != nil
}

// validateAllowedHost checks one allowed_hosts entry: host or IP, optional :port, as in the address bar.
func validateAllowedHost(h string) error {
	switch {
	case strings.TrimSpace(h) == "":
		return fmt.Errorf("is empty; give a host name such as \"skipper.example.com\"")
	case strings.ContainsAny(h, "/?#@"):
		return fmt.Errorf("give a host name (optionally with :port), not a URL — e.g. \"skipper.example.com\"")
	case strings.Contains(h, "*"):
		return fmt.Errorf("wildcards are not supported; list every name the UI is reached by")
	}
	if _, port, err := net.SplitHostPort(h); err == nil {
		if n, err := strconv.Atoi(port); err != nil || n < minPort || n > maxPort {
			return fmt.Errorf("port %q must be a number between %d and %d", port, minPort, maxPort)
		}
	}
	return nil
}

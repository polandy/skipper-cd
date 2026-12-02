// Command skipper-mcp is a read-only MCP server over stdio for debugging skipper-cd (ADR-0075).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/mcpserver"
)

// version is injected via -ldflags, like skipper's own.
var version = "dev"

// sshAuthEnv names the file sshd writes the authenticating key to under ExposeAuthInfo.
const sshAuthEnv = "SSH_USER_AUTH"

func main() {
	opts, err := parseFlags(os.Args[1:], os.Stderr, os.Getenv)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "skipper-mcp:", err)
		os.Exit(2)
	}
	if err := serve(opts); err != nil {
		fmt.Fprintln(os.Stderr, "skipper-mcp:", err)
		os.Exit(1)
	}
}

// serve runs the server on stdio until the client disconnects or a signal arrives.
func serve(opts mcpserver.Options) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := mcpserver.New(opts).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// parseFlags turns the command line into server options; the audit log goes to stderr.
func parseFlags(args []string, stderr io.Writer, getenv func(string) string) (mcpserver.Options, error) {
	fs := flag.NewFlagSet("skipper-mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	api := fs.String("api", "", "skipper base URL, e.g. http://127.0.0.1:8080 (required)")
	hostHeader := fs.String("host-header", "", "Host header to send, a name in skipper's allowed_hosts (default: the --api host)")
	client := fs.String("client", "", "name of the caller recorded in the audit log, e.g. the ssh key's owner")
	maxBytes := fs.Int("max-bytes", mcpserver.DefaultMaxBytes, "upper bound for the JSON of one tool answer")
	maxDiffLines := fs.Int("max-diff-lines", mcpserver.DefaultMaxDiffLines, "upper bound for the diff lines skipper_deploy returns")
	metrics := fs.String("metrics", "", "skipper's metrics base URL, e.g. http://127.0.0.1:9120; enables skipper_metrics")
	noContainerLogs := fs.Bool("no-container-logs", false, "leave out skipper_container_logs, so no container output reaches the client")
	allowMutations := fs.Bool("allow-mutations", false, "add skipper_retry and skipper_autosync; the user confirms every call")
	if err := fs.Parse(args); err != nil {
		return mcpserver.Options{}, err
	}
	if fs.NArg() > 0 {
		return mcpserver.Options{}, fmt.Errorf("unexpected argument %q; skipper-mcp takes flags only", fs.Arg(0))
	}
	if *api == "" {
		return mcpserver.Options{}, errors.New("--api is required: give skipper's base URL, e.g. --api http://127.0.0.1:8080")
	}
	if *maxBytes <= 0 || *maxDiffLines <= 0 {
		return mcpserver.Options{}, errors.New("--max-bytes and --max-diff-lines must be positive")
	}
	c, err := mcpserver.NewClient(*api, *hostHeader)
	if err != nil {
		return mcpserver.Options{}, err
	}
	var mc *mcpserver.Client
	if *metrics != "" {
		if mc, err = mcpserver.NewMetricsClient(*metrics); err != nil {
			return mcpserver.Options{}, err
		}
	}
	return mcpserver.Options{
		Client: c, Metrics: mc, Version: version, MaxBytes: *maxBytes, MaxDiffLines: *maxDiffLines, NoContainerLogs: *noContainerLogs,
		AllowMutations: *allowMutations,
		Audit:          mcpserver.NewAuditLog(stderr, callerOf(*client, mcpserver.SSHKeyFingerprint(getenv(sshAuthEnv)))),
	}, nil
}

// callerOf joins the configured client name and the ssh key fingerprint, either may be empty.
func callerOf(name, fingerprint string) string {
	parts := make([]string, 0, 2)
	for _, p := range []string{name, fingerprint} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " ")
}

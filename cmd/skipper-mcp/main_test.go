package main

import (
	"io"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/mcpserver"
)

func noEnv(string) string { return "" }

func TestParseFlags_Defaults(t *testing.T) {
	opts, err := parseFlags([]string{"--api", "http://127.0.0.1:8080"}, io.Discard, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if opts.MaxBytes != mcpserver.DefaultMaxBytes || opts.MaxDiffLines != mcpserver.DefaultMaxDiffLines || opts.Audit == nil || opts.Client == nil {
		t.Errorf("opts = %+v", opts)
	}
}

func TestParseFlags_NoContainerLogs(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{[]string{"--api", "http://h"}, false},
		{[]string{"--api", "http://h", "--no-container-logs"}, true},
	} {
		opts, err := parseFlags(tt.args, io.Discard, noEnv)
		if err != nil {
			t.Fatal(err)
		}
		if opts.NoContainerLogs != tt.want {
			t.Errorf("%v: NoContainerLogs = %v, want %v", tt.args, opts.NoContainerLogs, tt.want)
		}
	}
}

func TestParseFlags_MutationsOnlyWhenAllowed(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{[]string{"--api", "http://h"}, false},
		{[]string{"--api", "http://h", "--allow-mutations"}, true},
	} {
		opts, err := parseFlags(tt.args, io.Discard, noEnv)
		if err != nil {
			t.Fatal(err)
		}
		if opts.AllowMutations != tt.want {
			t.Errorf("%v: AllowMutations = %v, want %v", tt.args, opts.AllowMutations, tt.want)
		}
	}
}

func TestParseFlags_MetricsOnlyWhenGiven(t *testing.T) {
	opts, err := parseFlags([]string{"--api", "http://h"}, io.Discard, noEnv)
	if err != nil || opts.Metrics != nil {
		t.Fatalf("without --metrics: metrics %v, err %v", opts.Metrics, err)
	}
	opts, err = parseFlags([]string{"--api", "http://h", "--metrics", "http://127.0.0.1:9120"}, io.Discard, noEnv)
	if err != nil || opts.Metrics == nil {
		t.Fatalf("with --metrics: metrics %v, err %v", opts.Metrics, err)
	}
}

func TestParseFlags_RejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"missing api", nil, "--api is required"},
		{"api with path", []string{"--api", "http://h:1/api"}, "scheme and host only"},
		{"not http", []string{"--api", "ftp://h"}, "http(s) base URL"},
		{"zero budget", []string{"--api", "http://h", "--max-bytes", "0"}, "must be positive"},
		{"metrics with path", []string{"--api", "http://h", "--metrics", "http://h:9120/metrics"}, "--metrics"},
		{"positional", []string{"--api", "http://h", "extra"}, `unexpected argument "extra"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseFlags(tt.args, io.Discard, noEnv)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestCallerOf(t *testing.T) {
	for _, tt := range []struct{ name, fp, want string }{
		{"laptop", "SHA256:x", "laptop SHA256:x"},
		{"", "SHA256:x", "SHA256:x"},
		{"laptop", "", "laptop"},
		{"", "", ""},
	} {
		if got := callerOf(tt.name, tt.fp); got != tt.want {
			t.Errorf("callerOf(%q, %q) = %q, want %q", tt.name, tt.fp, got, tt.want)
		}
	}
}

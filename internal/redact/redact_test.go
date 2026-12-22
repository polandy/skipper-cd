package redact

import (
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestText_MasksURLCredentials(t *testing.T) {
	var s *Secrets // a nil set still masks URL credentials
	tests := []struct {
		name, in, want string
	}{
		{"user and password", "fatal: unable to access 'https://bot:s3cr3t@git.example/r.git/'", "fatal: unable to access 'https://bot:xxxxx@git.example/r.git/'"},
		{"bare token", "remote https://ghp_abc123@github.com/o/r.git", "remote https://xxxxx@github.com/o/r.git"},
		{"dsn in a value", "dial postgres://app:hunter2@db:5432/app failed", "dial postgres://app:xxxxx@db:5432/app failed"},
		{"ssh login kept", "ssh://git@host/r.git: permission denied", "ssh://git@host/r.git: permission denied"},
		{"ssh password masked", "ssh://git:pw@host/r.git", "ssh://git:xxxxx@host/r.git"},
		{"no userinfo", "pull https://registry.example/v2/ failed", "pull https://registry.example/v2/ failed"},
		{"email is not a url", "contact ops@example.com", "contact ops@example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := s.Text(tt.in); got != tt.want {
				t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestAddEnv_MasksValuesOfSecretKeysOnly(t *testing.T) {
	s := New()
	s.AddEnv([]string{
		"DB_PASSWORD=hunter2hunter2",
		"API_TOKEN=tok-123456",
		"Github_Secret=abcdef",
		"IMAGE_TAG=1.2.3-alpine",
		"PORT=8080",
		"SHORT_KEY=abcde", // under minSecretLen: masking it would mangle unrelated text
		"NOEQUALS",
	})
	in := "auth hunter2hunter2 tok-123456 abcdef failed for nginx:1.2.3-alpine on 8080 abcde"
	want := "auth *** *** *** failed for nginx:1.2.3-alpine on 8080 abcde"
	if got := s.Text(in); got != want {
		t.Errorf("Text = %q, want %q", got, want)
	}
}

func TestAddEnv_SkipsLookalikeKeysAndPlainValues(t *testing.T) {
	s := New()
	s.AddEnv([]string{
		"GIT_AUTHOR_NAME=Andy Pollari",    // AUTH inside a word, not a credential
		"KEYCLOAK_URL=https://kc.example", // KEY starts a word, not a key
		"SMTP_AUTH=enabled",               // a switch, not a secret
		"API_KEY_ROTATE_DAYS=900000",      // a number
		"BASICAUTH=user-pass-pair",        // a word ending in AUTH
		"OIDC_CLIENTKEY=client-key-value", // a word ending in KEY
	})
	in := "Andy Pollari https://kc.example enabled 900000 user-pass-pair client-key-value"
	want := "Andy Pollari https://kc.example enabled 900000 *** ***"
	if got := s.Text(in); got != want {
		t.Errorf("Text = %q, want %q", got, want)
	}
}

func TestAddEnv_LongestSecretMaskedFirst(t *testing.T) {
	s := New()
	s.AddEnv([]string{"A_TOKEN=abcdef", "B_TOKEN=abcdefgh"})
	if got, want := s.Text("x abcdefgh y"), "x *** y"; got != want {
		t.Errorf("Text = %q, want %q", got, want)
	}
}

func TestSecrets_ConcurrentAddAndText(t *testing.T) {
	s := New()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() { defer wg.Done(); s.AddEnv([]string{"X_SECRET=value-12345"}) }()
		go func() { defer wg.Done(); _ = s.Text("value-12345") }()
	}
	wg.Wait()
	if got := s.Text("value-12345"); got != Mask {
		t.Errorf("Text = %q, want %q", got, Mask)
	}
}

func TestEnvFileError_NeverQuotesTheFile(t *testing.T) {
	const secret = "Zx9-invented-secret"
	const path = "/srv/stacks/web/.env"
	const head = "failed to read " + path + ": "
	tests := []struct {
		name, detail, want string
	}{
		{"missing =", `line 2: unexpected character "!" in variable name "` + secret + `!x"`, "line 2: unexpected character in variable name"},
		{"bad variable name", `line 1: unexpected character "$" in variable name "A$B=` + secret + `"`, "line 1: unexpected character in variable name"},
		{"unterminated double quote", `line 3: unterminated quoted value "` + secret, "line 3: unterminated quoted value"},
		{"unterminated single quote", `line 1: unterminated quoted value '` + secret, "line 1: unterminated quoted value"},
		{"key with a space", "line 1: key cannot contain a space", "line 1: key cannot contain a space"},
		{"empty key", "line 1: key cannot be empty", "line 1: key cannot be empty"},
		{"unclosed reference", `Invalid template: "${` + secret + `"`, "invalid template"},
		{"required variable", "required variable " + secret + " is missing a value: " + secret, "required variable is missing a value"},
		{"unknown form with a line", "line 7: some new complaint about " + secret, "line 7: cannot parse env file"},
		{"unknown form without a line", "some new complaint: " + secret, "cannot parse env file"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ComposeEnvFileError(head + tc.detail)
			if !ok || got != head+tc.want {
				t.Fatalf("ComposeEnvFileError = %q, %v; want %q, true", got, ok, head+tc.want)
			}
			if strings.Contains(got, secret) {
				t.Errorf("secret published: %q", got)
			}
			if again, _ := ComposeEnvFileError(got); again != got {
				t.Errorf("second pass = %q, want %q unchanged", again, got)
			}
		})
	}
}

func TestEnvFileError_LeavesOtherErrorsAlone(t *testing.T) {
	for _, line := range []string{
		"",
		"failed to read dockerfile: open Dockerfile: no such file or directory",
		"env file /srv/stacks/web/app.env not found: stat /srv/stacks/web/app.env: no such file or directory",
		"Error response from daemon: port is already allocated",
	} {
		if got, ok := EnvFileError(line); ok || got != line {
			t.Errorf("EnvFileError(%q) = %q, %v; want it unchanged, false", line, got, ok)
		}
	}
}

// A multi-line value can continue the message on further lines.
func TestEnvFileFilter_WithholdsEverythingAfterTheError(t *testing.T) {
	var f EnvFileFilter
	var got []string
	for _, line := range []string{
		"level=warning msg=before",
		"failed to read /srv/.env: required variable A is missing a value: first",
		"Zx9-invented-secret",
	} {
		if out, ok := f.Line(line); ok {
			got = append(got, out)
		}
	}
	want := []string{"level=warning msg=before", "failed to read /srv/.env: required variable is missing a value"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// Another program's output of a similar shape is published as it is.
func TestEnvFileError_LeavesOtherProgramsLinesAlone(t *testing.T) {
	for _, line := range []string{
		"error: failed to read /etc/app/conf: permission denied",
		"#6 1.204 failed to read /etc/app/conf: line 2: unexpected character",
		"failed to read /etc/app/conf: permission denied",
	} {
		var f EnvFileFilter
		if got, _ := f.Line(line); got != line {
			t.Errorf("Line(%q) = %q, want it unchanged", line, got)
		}
		if got, ok := f.Line("next"); !ok || got != "next" {
			t.Errorf("after %q the next line = %q, %v; want it published", line, got, ok)
		}
	}
}

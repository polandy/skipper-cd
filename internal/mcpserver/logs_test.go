package mcpserver

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// logRequests returns the query of every /api/v1/logs request the fake received.
func (f *fakeSkipper) logQueries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if r.URL.Path == pathLogs {
			out = append(out, r.URL.RawQuery)
		}
	}
	return out
}

func TestLogs_ReturnsSkipperLinesOldestFirstAsUntrusted(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out logsOut
	res := h.ok(t, "skipper_logs", nil, &out)
	if out.Log == nil || out.Log.Source != srcSkipperLog || out.Lines != 3 {
		t.Fatalf("out = %+v", out)
	}
	lines := strings.Split(out.Log.Text, "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "2026-11-20T09:02:00Z ERROR deploy failed") || !strings.Contains(lines[2], "run complete deployed=1") {
		t.Errorf("lines = %q", lines)
	}
	if !strings.Contains(lines[0], "stack=traefik") {
		t.Errorf("attrs missing: %q", lines[0])
	}
	if !strings.Contains(text(res), "3 log lines") {
		t.Errorf("summary %q", text(res))
	}
}

func TestLogs_PassesFiltersToTheAPI(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	h := connect(t, scenario(), func(o *Options) { o.Now = func() time.Time { return now } })
	var out logsOut
	h.ok(t, "skipper_logs", map[string]any{"stack": "nextcloud", "level": "warn", "since": "90m", "limit": 7}, &out)
	want := "level=warn&limit=7&since=2026-11-20T08%3A30%3A00Z&stack=nextcloud"
	if got := h.fake.logQueries(); !slices.Equal(got, []string{want}) {
		t.Errorf("queries = %q, want %q", got, want)
	}
	if out.Lines != 1 || !strings.Contains(out.Log.Text, "pull slow") {
		t.Errorf("out = %+v", out)
	}
	h.ok(t, "skipper_logs", map[string]any{"since": "2026-11-20T09:00:00Z"}, &out)
	if got := h.fake.logQueries(); got[len(got)-1] != "limit=100&since=2026-11-20T09%3A00%3A00Z" {
		t.Errorf("absolute since sent as %q", got[len(got)-1])
	}
}

func TestLogs_NoLinesIsNotAnError(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out logsOut
	res := h.ok(t, "skipper_logs", map[string]any{"stack": "gitea"}, &out)
	if out.Log != nil || out.Lines != 0 || !strings.Contains(text(res), "No log lines") {
		t.Errorf("out = %+v text %q", out, text(res))
	}
}

func TestLogs_RejectsBadArguments(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"level": "loud"}, `level "loud": give one of`},
		{map[string]any{"limit": 501}, "limit 501: give 1 to 500"},
		{map[string]any{"limit": -1}, "limit -1: give 1 to 500"},
		{map[string]any{"since": "yesterday"}, `since "yesterday": give an RFC3339 time`},
		{map[string]any{"since": "-5m"}, `since "-5m": give an RFC3339 time`},
	} {
		res := h.call(t, "skipper_logs", tc.args)
		if !res.IsError || !strings.Contains(text(res), tc.want) {
			t.Errorf("%v: got %q, want a tool error containing %q", tc.args, text(res), tc.want)
		}
	}
	if q := h.fake.logQueries(); len(q) != 0 {
		t.Errorf("rejected arguments still reached the API: %q", q)
	}
	if res := h.call(t, "skipper_logs", map[string]any{"level": "error"}); res.IsError {
		t.Fatalf("the valid control call failed: %s", text(res))
	}
	if q := h.fake.logQueries(); len(q) != 1 {
		t.Errorf("valid call made %d requests, want 1", len(q))
	}
}

func TestLogs_ManyLinesKeepTheNewest(t *testing.T) {
	f := newFakeSkipper()
	for i := range 400 {
		f.logs.Append(t0.Add(time.Duration(i)*time.Second), "INFO", fmt.Sprintf("line-%03d %s", i, strings.Repeat("x", 200)), nil)
	}
	h := connect(t, f, nil)
	var out logsOut
	h.ok(t, "skipper_logs", map[string]any{"limit": 400}, &out)
	if !out.Truncated || out.Lines == 0 || out.Lines >= 400 {
		t.Fatalf("truncated=%v lines=%d", out.Truncated, out.Lines)
	}
	if !strings.Contains(out.Log.Text, "line-399") || strings.Contains(out.Log.Text, "line-000") {
		t.Error("truncation must drop the oldest lines and keep the newest")
	}
	if n := strings.Count(out.Log.Text, "\n") + 1; n != out.Lines {
		t.Errorf("lines = %d, text has %d", out.Lines, n)
	}
}

func TestContainerLogs_LastLinesWithoutFollow(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out containerLogsOut
	res := h.ok(t, "skipper_container_logs", map[string]any{"stack": "nextcloud", "service": "app", "tail": 1}, &out)
	if out.Log == nil || out.Log.Source != srcContainerLog || out.Log.Text != "app line 2" || out.Lines != 1 {
		t.Fatalf("out = %+v", out)
	}
	args := h.fake.lastLogArgs()
	if slices.Contains(args, "--follow") {
		t.Errorf("argv %v follows; the tool must end after the backlog", args)
	}
	if i := slices.Index(args, "--tail"); i < 0 || args[i+1] != "1" || args[len(args)-1] != "app" {
		t.Errorf("argv %v, want --tail 1 for service app", args)
	}
	if !strings.Contains(text(res), "1 line") {
		t.Errorf("summary %q", text(res))
	}
}

func TestContainerLogs_WholeStackByDefault(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out containerLogsOut
	h.ok(t, "skipper_container_logs", map[string]any{"stack": "nextcloud"}, &out)
	if out.Lines != 3 {
		t.Errorf("lines = %d, want every service's lines: %q", out.Lines, out.Log.Text)
	}
	if i := slices.Index(h.fake.lastLogArgs(), "--tail"); i < 0 || h.fake.lastLogArgs()[i+1] != "100" {
		t.Errorf("default tail: argv %v", h.fake.lastLogArgs())
	}
}

func TestContainerLogs_RedactsSecretsButKeepsOrdinaryWords(t *testing.T) {
	h := connect(t, scenario(), nil)
	var out containerLogsOut
	res := h.ok(t, "skipper_container_logs", map[string]any{"stack": "traefik"}, &out)
	if strings.Contains(wire(t, res), plantedSecret) {
		t.Fatalf("container log leaks the secret: %s", out.Log.Text)
	}
	if !strings.Contains(out.Log.Text, "API_TOKEN=") {
		t.Errorf("the masked line must stay, only its value goes: %q", out.Log.Text)
	}
	if !strings.Contains(out.Log.Text, "KEYCLOAK_URL=https://auth.example/realms/home") {
		t.Errorf("an ordinary key=value was masked: %q", out.Log.Text)
	}
	if strings.Contains(out.Log.Text, "\x1b") {
		t.Errorf("terminal escapes survived: %q", out.Log.Text)
	}
}

func TestContainerLogs_RejectsBadArgumentsBeforeAnyRequest(t *testing.T) {
	h := connect(t, scenario(), nil)
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"stack": "traefik", "tail": 201}, "tail 201: give 1 to 200"},
		{map[string]any{"stack": "traefik", "tail": -1}, "tail -1: give 1 to 200"},
		{map[string]any{"stack": ""}, `stack "": give a stack name`},
		{map[string]any{"stack": "../v1/snapshot"}, `stack "../v1/snapshot": give a stack name`},
		{map[string]any{"stack": ".."}, `stack "..": give a stack name`},
		{map[string]any{"stack": "traefik", "service": "a,b"}, `service "a,b": give one service name`},
		{map[string]any{"stack": "traefik", "since": "soon"}, `since "soon": give an RFC3339 time`},
	} {
		res := h.call(t, "skipper_container_logs", tc.args)
		if !res.IsError || !strings.Contains(text(res), tc.want) {
			t.Errorf("%v: got %q, want a tool error containing %q", tc.args, text(res), tc.want)
		}
	}
	if got := h.fake.paths(); len(got) != 0 {
		t.Errorf("rejected arguments reached the API: %v", got)
	}
	h.ok(t, "skipper_container_logs", map[string]any{"stack": "traefik", "tail": 200}, &containerLogsOut{})
	if got := h.fake.paths(); len(got) != 1 {
		t.Errorf("the valid control call made %v", got)
	}
}

func TestContainerLogs_SinceKeepsTheTailCap(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	h := connect(t, scenario(), func(o *Options) { o.Now = func() time.Time { return now } })
	var out containerLogsOut
	h.ok(t, "skipper_container_logs", map[string]any{"stack": "nextcloud", "since": "10m", "tail": 2}, &out)
	args := h.fake.lastLogArgs()
	if i := slices.Index(args, "--since"); i < 0 || args[i+1] != "2026-11-20T09:50:00Z" {
		t.Errorf("argv %v, want --since 2026-11-20T09:50:00Z", args)
	}
	if out.Lines != 2 {
		t.Errorf("lines = %d, want the tail cap of 2: %q", out.Lines, out.Log.Text)
	}
}

func TestContainerLogs_UnknownStackOrServiceSaysWhatExists(t *testing.T) {
	h := connect(t, scenario(), nil)
	res := h.call(t, "skipper_container_logs", map[string]any{"stack": "nope"})
	if !res.IsError || !strings.Contains(text(res), "valid stacks") || !strings.Contains(text(res), "nextcloud") {
		t.Errorf("unknown stack: %s", text(res))
	}
	res = h.call(t, "skipper_container_logs", map[string]any{"stack": "nextcloud", "service": "nope"})
	if !res.IsError || !strings.Contains(text(res), "skipper_health") {
		t.Errorf("unknown service: %s", text(res))
	}
}

func TestContainerLogs_ManyLongLinesKeepTheNewest(t *testing.T) {
	f := scenario()
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%03d %s", i, strings.Repeat("y", 900))
	}
	f.containers["gitea"] = map[string][]string{"gitea": lines}
	h := connect(t, f, nil)
	var out containerLogsOut
	res := h.ok(t, "skipper_container_logs", map[string]any{"stack": "gitea", "tail": 200}, &out)
	if !out.Truncated || !strings.Contains(out.Log.Text, "line-199") || strings.Contains(out.Log.Text, "line-000") {
		t.Fatalf("truncated=%v lines=%d", out.Truncated, out.Lines)
	}
	if n := len(wire(t, res)); n > DefaultMaxBytes {
		t.Errorf("result is %d bytes, over the cap", n)
	}
}

func TestNoContainerLogsLeavesTheToolOut(t *testing.T) {
	h := connect(t, scenario(), func(o *Options) { o.NoContainerLogs = true })
	res, err := h.session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "skipper_logs") {
		t.Fatalf("tools = %v; the list must still carry the other tools", names)
	}
	if slices.Contains(names, "skipper_container_logs") {
		t.Errorf("tools = %v, want no skipper_container_logs", names)
	}
	_, err = h.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "skipper_container_logs", Arguments: map[string]any{"stack": "traefik"}})
	if want := `unknown tool "skipper_container_logs"`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to contain %q", err, want)
	}
	if args := h.fake.lastLogArgs(); args != nil {
		t.Errorf("container logs were read: %v", args)
	}
}

func TestContainerLogs_StackNameIsEscapedOnce(t *testing.T) {
	h := connect(t, scenario(), nil)
	h.call(t, "skipper_container_logs", map[string]any{"stack": "a%41 b"})
	if got := h.fake.paths(); !slices.Contains(got, "GET "+pathContainerLogs+"a%41 b") {
		t.Errorf("requests %v, want the stack name to arrive unchanged", got)
	}
}

// pemBody are the invented body lines of a private key; none may reach the client.
var pemBody = []string{"MIIinventedAAAA1111", "inventedBBBB2222", "inventedCCCC3333"}

const (
	pemBegin = "-----BEGIN RSA PRIVATE KEY-----"
	pemEnd   = "-----END RSA PRIVATE KEY-----"
)

func assertNoPEMBody(t *testing.T, got string) {
	t.Helper()
	for _, body := range pemBody {
		if strings.Contains(got, body) {
			t.Errorf("key body %q leaks: %q", body, got)
		}
	}
}

func TestContainerLogs_MasksAPrivateKeyPrintedOverSeveralLines(t *testing.T) {
	const prefix = "gitea-1  | 2026-11-20T09:00:00.000000000Z "
	for _, begin := range []string{pemBegin, "tls_key: " + pemBegin, "-----BEGIN RSA\u200b PRIVATE KEY-----"} {
		t.Run(begin, func(t *testing.T) {
			f := scenario()
			lines := []string{prefix + "before the key", prefix + begin}
			for _, body := range pemBody {
				lines = append(lines, prefix+body)
			}
			f.containers["gitea"] = map[string][]string{"gitea": append(lines, prefix+pemEnd)}
			h := connect(t, f, nil)

			var out containerLogsOut
			res := h.ok(t, "skipper_container_logs", map[string]any{"stack": "gitea"}, &out)

			assertNoPEMBody(t, wire(t, res))
			if !strings.HasPrefix(out.Log.Text, prefix+"before the key\n") || !strings.Contains(out.Log.Text, "***") {
				t.Errorf("text = %q, want the line before the key and the mask", out.Log.Text)
			}
			if n := strings.Count(out.Log.Text, "\n") + 1; out.Lines != n || !strings.HasPrefix(text(res), fmt.Sprintf("%d lines ", n)) {
				t.Errorf("lines = %d, summary %q; the text has %d", out.Lines, text(res), n)
			}
		})
	}
}

// Cleaning the lines as one text must not let one line change how the next ones read.
func TestContainerLogs_ALineDoesNotUnmaskOrHideTheNextOnes(t *testing.T) {
	for name, first := range map[string]string{
		"open quote after a secret key": `password: "`,
		"secret key without a value":    `password:`,
		"unterminated terminal escape":  "\x1b]0;title",
	} {
		t.Run(name, func(t *testing.T) {
			f := scenario()
			f.containers["gitea"] = map[string][]string{"gitea": {first, `api_token: "` + plantedSecret + `"`, "last line"}}
			h := connect(t, f, nil)

			var out containerLogsOut
			res := h.ok(t, "skipper_container_logs", map[string]any{"stack": "gitea"}, &out)

			if strings.Contains(wire(t, res), plantedSecret) {
				t.Errorf("the next line's secret leaks: %q", out.Log.Text)
			}
			if !strings.HasSuffix(out.Log.Text, "\nlast line") {
				t.Errorf("text = %q, want the last line kept", out.Log.Text)
			}
		})
	}
}

func TestLogs_MasksAPrivateKeyInAMessageOrAttribute(t *testing.T) {
	key := pemBegin + "\n" + strings.Join(pemBody, "\n") + "\n" + pemEnd
	for name, add := range map[string]func(f *fakeSkipper){
		"message": func(f *fakeSkipper) { f.logs.Append(t0, "ERROR", "hook failed: "+key+"\nafter", nil) },
		"attribute": func(f *fakeSkipper) {
			f.logs.Append(t0, "ERROR", "hook failed", map[string]string{"err": key + "\nafter"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSkipper()
			add(f)
			h := connect(t, f, nil)

			var out logsOut
			res := h.ok(t, "skipper_logs", nil, &out)

			assertNoPEMBody(t, wire(t, res))
			if want := pemBegin + `\n***\n` + pemEnd + `\nafter`; !strings.Contains(out.Log.Text, want) || out.Lines != 1 {
				t.Errorf("lines = %d, text = %q, want one line with %q", out.Lines, out.Log.Text, want)
			}
		})
	}
}

func TestLogs_ASchemeWordAtALineEndDoesNotUnmaskTheNextLine(t *testing.T) {
	for _, val := range []string{
		"upstream wants Basic\npassword: " + plantedSecret,
		"upstream wants Bearer\nAPI_TOKEN: " + plantedSecret,
		"auth: Bearer " + plantedSecret,
	} {
		for name, add := range map[string]func(f *fakeSkipper){
			"message":   func(f *fakeSkipper) { f.logs.Append(t0, "ERROR", val, nil) },
			"attribute": func(f *fakeSkipper) { f.logs.Append(t0, "ERROR", "failed", map[string]string{"err": val}) },
		} {
			t.Run(name+" "+val, func(t *testing.T) {
				f := newFakeSkipper()
				add(f)
				var out logsOut
				res := connect(t, f, nil).ok(t, "skipper_logs", nil, &out)

				if strings.Contains(wire(t, res), plantedSecret) {
					t.Errorf("the secret leaks: %q", out.Log.Text)
				}
				if out.Lines != 1 || !strings.Contains(out.Log.Text, "***") {
					t.Errorf("lines = %d, text = %q, want one masked line", out.Lines, out.Log.Text)
				}
			})
		}
	}
}

func TestContainerLogs_ASecretOnOneLineKeepsHiddenCharactersOfOthersShown(t *testing.T) {
	f := scenario()
	f.containers["gitea"] = map[string][]string{"gitea": {
		"a\u200bb", "password=" + plantedSecret, "pass\u200bword=" + plantedSecret, "c\u202ed",
	}}
	var out containerLogsOut
	connect(t, f, nil).ok(t, "skipper_container_logs", map[string]any{"stack": "gitea"}, &out)

	if want := "a<U+200B>b\npassword=***\npassword=***\nc<U+202E>d"; out.Log.Text != want {
		t.Errorf("text = %q, want %q", out.Log.Text, want)
	}
}

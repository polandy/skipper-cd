package deploy

import "testing"

func TestMaskDiff_EnvFileHidesValuesKeepsKeys(t *testing.T) {
	diff := "diff --git a/s/app.env b/s/app.env\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/s/app.env\n" +
		"+++ b/s/app.env\n" +
		"@@ -1,3 +1,3 @@ HEADER_SECRET=ctx\n" +
		" # rotated monthly\n" +
		"-API_TOKEN=old-secret\n" +
		"+API_TOKEN=new-secret\n" +
		" DB_URL=postgres://u:p@db/x?a=b\n" +
		"\\ No newline at end of file\n"

	want := "diff --git a/s/app.env b/s/app.env\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/s/app.env\n" +
		"+++ b/s/app.env\n" +
		"@@ -1,3 +1,3 @@\n" +
		" # rotated monthly\n" +
		"-API_TOKEN=***\n" +
		"+API_TOKEN=***\n" +
		" DB_URL=***\n" +
		"\\ No newline at end of file\n"

	if got := maskDiff(diff, true, diffSources{}); got != want {
		t.Errorf("maskDiff:\n got %q\nwant %q", got, want)
	}
}

// Inside a hunk a removed "-- k=v" reads "--- k=v": content, not a file header, so it is masked.
func TestMaskDiff_EnvFileMasksHeaderLookalikeContentLines(t *testing.T) {
	diff := "--- a/x.sql\n+++ b/x.sql\n@@ -1,2 +1,2 @@\n--- key=old\n+++ key=new\n"
	want := "--- a/x.sql\n+++ b/x.sql\n@@ -1,2 +1,2 @@\n-***\n+***\n"

	if got := maskDiff(diff, true, diffSources{}); got != want {
		t.Errorf("maskDiff:\n got %q\nwant %q", got, want)
	}
}

func TestMaskDiff_KeyedValuesByContent(t *testing.T) {
	const head = "diff --git a/s/docker-compose.yml b/s/docker-compose.yml\n--- a/s/docker-compose.yml\n+++ b/s/docker-compose.yml\n@@ -1,9 +1,9 @@ services:\n"
	tests := []struct{ name, in, want string }{
		{"list form", "-      - POSTGRES_PASSWORD=Old123\n+      - POSTGRES_PASSWORD=New456\n", "-      - POSTGRES_PASSWORD=***\n+      - POSTGRES_PASSWORD=***\n"},
		{"quoted list entry", "+      - \"API_KEY=New456\"\n", "+      - \"API_KEY=***\n"},
		{"map form", "-      DB_PASSWORD: Old123\n+      DB_PASSWORD: \"New456\"\n", "-      DB_PASSWORD: ***\n+      DB_PASSWORD: ***\n"},
		{"json form", "+  \"token\": \"New456\",\n", "+  \"token\": ***\n"},
		{"commented out", "-      # - DB_PASSWORD=Old123\n", "-      # - DB_PASSWORD=***\n"},
		{"unchanged context line", "       DB_PASSWORD: Same123\n", "       DB_PASSWORD: ***\n"},
		{"plain keys stay readable", "-    image: app:1.2.3\n+    image: app:1.2.4\n+      - TZ=Europe/Paris\n", "-    image: app:1.2.3\n+    image: app:1.2.4\n+      - TZ=Europe/Paris\n"},
		{"reference and switch stay readable", "+      DB_PASSWORD: ${DB_PASSWORD}\n+      - SMTP_AUTH=true\n", "+      DB_PASSWORD: ${DB_PASSWORD}\n+      - SMTP_AUTH=true\n"},
		{"reference with a default is masked", "+      DB_PASSWORD: ${DB_PASSWORD:-hunter2}\n", "+      DB_PASSWORD: ***\n"},
		{"named volume and section stay readable", "+      - db_secrets:/data\n+secrets:\n+  db_password:\n+    file: ./x\n", "+      - db_secrets:/data\n+secrets:\n+  db_password:\n+    file: ./x\n"},
		{"quoted value over several lines, per side", "-  KEY: \"old1\n+  KEY: \"new1\n-  old2\"\n+  new2\n+  new3\"\n   image: app:1\n", "-  KEY: ***\n+  KEY: ***\n-  ***\n+  ***\n+  ***\n   image: app:1\n"},
		{"block scalar", "+  PRIVATE_KEY: |\n+    body1\n+\n+    body2\n+  image: app:1\n", "+  PRIVATE_KEY: |\n+    ***\n+\n+    ***\n+  image: app:1\n"},
		{"value behind a lone quote", "+  PRIVATE_KEY: \"\n+    body1\n+    body2\"\n   image: app:1\n", "+  PRIVATE_KEY: ***\n+    ***\n+    ***\n   image: app:1\n"},
		{"value on the next line", "+  DB_PASSWORD:\n+# note\n+    hunter2\n+  image: app:1\n", "+  DB_PASSWORD:\n+# note\n+    ***\n+  image: app:1\n"},
		{"quoted values on the next line", "+  DB_PASSWORD:\n+    \"hunter: 2\n+  two\"\n+  DB_PASSWORD:\n+    \"hunter: 2\"\n+  API_KEY:\n+    'hunter: 2'\n", "+  DB_PASSWORD:\n+    ***\n+  ***\n+  DB_PASSWORD:\n+    ***\n+  API_KEY:\n+    ***\n"},
		{"block header on the next line", "+  DB_PASSWORD:\n+    |\n+    user: hunter2\n", "+  DB_PASSWORD:\n+    ***\n+    ***\n"},
		{"tagged and anchored blocks", "+  DB_PASSWORD: !!str |\n+    hunter2\n+  DB_PASSWORD: &pw |\n+    hunter2\n", "+  DB_PASSWORD: !!str |\n+    ***\n+  DB_PASSWORD: &pw |\n+    ***\n"},
		{"anchor alone before the value", "+  DB_PASSWORD: &pw\n+    hunter2\n", "+  DB_PASSWORD: &pw\n+    ***\n"},
		{"plain scalar over several lines", "+  DB_PASSWORD: first\n+    second\n+  image: app:1\n", "+  DB_PASSWORD: ***\n+    ***\n+  image: app:1\n"},
		{"list at the key's indent", "+  API_TOKENS: # all\n+  - abc123\n+# old\n+  - def456\n+  image: app:1\n", "+  API_TOKENS: ***\n+  ***\n+# old\n+  ***\n+  image: app:1\n"},
		{"siblings stay readable", "+  - password: abc123\n+    user: bob\n+      - DB_PASSWORD=\n+      - TZ=UTC\n", "+  - password: ***\n+    user: bob\n+      - DB_PASSWORD=\n+      - TZ=UTC\n"},
		{"list value looking like a block header", "+      - DB_PASSWORD=>#hunter2\n", "+      - DB_PASSWORD=***\n"},
		{"triple double quote over lines", "+password = \"\"\"\n+line1\n+hunter2\n+\"\"\"\n+port = 1\n", "+password = ***\n+***\n+***\n+***\n+port = 1\n"},
		{"triple single quote over lines", "+password = '''\n+line1\n+hunter2\n+'''\n+port = 1\n", "+password = ***\n+***\n+***\n+***\n+port = 1\n"},
		{"triple quote closed on its line", "+token = \"\"\"abc\"\"\"\n+port = 1\n", "+token = ***\n+port = 1\n"},
		{"triple quote under a plain key stays readable", "+note = \"\"\"\n+hello\n+\"\"\"\n", "+note = \"\"\"\n+hello\n+\"\"\"\n"},
		{"triple quote on the line below the key", "+  DB_PASSWORD:\n+    \"\"\"\n+    hunter2\n+    \"\"\"\n+  image: app:1\n", "+  DB_PASSWORD:\n+    ***\n+    ***\n+    ***\n+  image: app:1\n"},
		{"dedented line in a triple quote below the key", "+  DB_PASSWORD:\n+    \"\"\"\n+hunter2\n+    \"\"\"\n+  image: app:1\n", "+  DB_PASSWORD:\n+    ***\n+***\n+    ***\n+  image: app:1\n"},
		{"empty diff body", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maskDiff(head+tt.in, false, diffSources{}); got != head+tt.want {
				t.Errorf("maskDiff:\n got %q\nwant %q", got, head+tt.want)
			}
		})
	}
}

func TestMaskDiff_MasksTheSourceLineInAHunkHeader(t *testing.T) {
	if got, want := maskDiff("@@ -5 +5 @@ API_TOKEN=abc123\n", false, diffSources{}), "@@ -5 +5 @@ API_TOKEN=***\n"; got != want {
		t.Errorf("maskDiff = %q, want %q", got, want)
	}
}

func TestMaskDiff_EnvFileMasksMultiLineValues(t *testing.T) {
	in := "@@ -1,4 +1,4 @@\n+PRIVATE_KEY=\"-----BEGIN KEY-----\n+MIIEbody1\n+MIIEbody2==\n+-----END KEY-----\"\n PORT=80\n"
	want := "@@ -1,4 +1,4 @@\n+PRIVATE_KEY=***\n+***\n+***\n+***\n PORT=***\n"
	if got := maskDiff(in, true, diffSources{}); got != want {
		t.Errorf("maskDiff:\n got %q\nwant %q", got, want)
	}
}

// Compose knows no triple quote: the first two quotes close each other.
func TestMaskDiff_EnvFileKnowsNoTripleQuote(t *testing.T) {
	if got, want := maskDiff("@@ -1,2 +1,2 @@\n+PW=\"\"\"\n+PORT=80\n", true, diffSources{}), "@@ -1,2 +1,2 @@\n+PW=***\n+PORT=***\n"; got != want {
		t.Errorf("maskDiff = %q, want %q", got, want)
	}
}

func TestMaskDiff_EnvFileMasksAContinuationWhoseStartIsOutsideTheHunk(t *testing.T) {
	if got, want := maskDiff("@@ -7,2 +7,2 @@\n MIIEbody7\n+MIIEbody8\n", true, diffSources{}), "@@ -7,2 +7,2 @@\n ***\n+***\n"; got != want {
		t.Errorf("maskDiff = %q, want %q", got, want)
	}
}

func TestMaskDiff_EmptyStaysEmpty(t *testing.T) {
	for _, envFile := range []bool{true, false} {
		if got := maskDiff("", envFile, diffSources{}); got != "" {
			t.Errorf("maskDiff(\"\", %v) = %q, want empty", envFile, got)
		}
	}
}

// A hunk may start inside a value, which only the lines above it in the file can tell.
func TestMaskDiff_HunkStartingInsideAValueIsMasked(t *testing.T) {
	tests := []struct {
		name, source, in, want string
		envFile                bool
	}{
		{"block scalar", "a:\n  PRIVATE_KEY: |\n    body1\n    body2\n    body3\n  image: app:1\n", "@@ -4,3 +4,3 @@\n     body2\n-    body3\n+    body3\n   image: app:1\n", "@@ -4,3 +4,3 @@\n     ***\n-    ***\n+    ***\n   image: app:1\n", false},
		{"quoted value", "KEY: \"body1\nbody2\nbody3\"\nimage: app:1\n", "@@ -2,3 +2,3 @@\n body2\n body3\"\n image: app:1\n", "@@ -2,3 +2,3 @@\n ***\n ***\n image: app:1\n", false},
		{"quoted env value", "PEM=\"body1\nbody2\nc2VjcmV0dGFpbA==\"\nPORT=80\n", "@@ -3,2 +3,2 @@\n c2VjcmV0dGFpbA==\"\n PORT=80\n", "@@ -3,2 +3,2 @@\n ***\n PORT=***\n", true},
		{"unreadable source", "", "@@ -4,2 +4,2 @@\n     body2\n+    body3\n", "@@ -4,2 +4,2 @@\n     ***\n+    ***\n", false},
		{"padded base64 tail", "", "@@ -1 +1 @@\n+c2VjcmV0dGFpbA==\n", "@@ -1 +1 @@\n+***\n", true},
		{"env value looking like a block header", "", "@@ -1 +1 @@\n+PASSWORD=>#hunter2\n", "@@ -1 +1 @@\n+PASSWORD=***\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := diffSources{before: []byte(tt.source), after: []byte(tt.source)}
			if got := maskDiff(tt.in, tt.envFile, src); got != tt.want {
				t.Errorf("maskDiff:\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

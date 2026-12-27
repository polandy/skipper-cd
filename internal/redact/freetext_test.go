package redact

import (
	"strings"
	"testing"
)

func TestFreeText_MasksSecretShapes(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"env assignment", "DB_PASSWORD=hunter2hunter2 started", "DB_PASSWORD=*** started"},
		{"yaml style", "api-token: tok-123456 ok", "api-token: *** ok"},
		{"json pair", `{"client_secret": "abcdefgh", "port": 8080}`, `{"client_secret": "***", "port": 8080}`},
		{"single quoted", "auth_key='abcdefgh'", "auth_key='***'"},
		{"query string", "GET /cb?access_token=abcdefgh&x=1", "GET /cb?access_token=***&x=1"},
		{"dotted key", "db.password=hunter2hunter2", "db.password=***"},
		{"camel key", `"apiKey":"abcdefgh"`, `"apiKey":"***"`},
		{"bearer header", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.abc", "Authorization: Bearer ***"},
		{"basic header", "authorization: Basic dXNlcjpwYXNzd29yZA==", "authorization: Basic ***"},
		{"github token", "push with ghp_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789 failed", "push with *** failed"},
		{"gitlab token", "glpat-abcdefghij1234567890 rejected", "*** rejected"},
		{"aws key id", "key AKIAABCDEFGHIJKLMNOP leaked", "key *** leaked"},
		{"url credentials", "clone https://bot:s3cr3t@git.example/r.git", "clone https://bot:xxxxx@git.example/r.git"},
		{"pem block", "x\n-----BEGIN RSA PRIVATE KEY-----\nMIIEow\nabc\n-----END RSA PRIVATE KEY-----\ny", "x\n-----BEGIN RSA PRIVATE KEY-----\n***\n-----END RSA PRIVATE KEY-----\ny"},
		{"pair inside a prefix", "up failed: DB_PASSWORD=hunter2hunter2 x", "up failed: DB_PASSWORD=*** x"},
		{"pair after a non-secret pair", "env=prod,secret=hunter2hunter2", "env=prod,secret=***"},
		{"open quote on the line above", "password: \"\napi_token=\"abcdefgh\"", "password: \"***\"***\""},
		{"secret key without a value above", "password:\napi_token: \"abcdefgh\"", "password:\n*** \"***\""},
		{"quoted value over two lines", "password=\"abcdefgh\nijklmnop\" x", "password=\"***\" x"},
		{"value on the next line", "password:\n  abcdefgh", "password:\n  ***"},
		{"basic at the end of the line above", "x Basic\npassword: hunter2hunter2", "x Basic ***: ***"},
		{"bearer at the end of the line above", "x Bearer\nAPI_TOKEN: hunter2hunter2", "x Bearer ***: ***"},
		{"basic above a value on its own line", "x Basic\npassword:\n  hunter2hunter2", "x Basic ***:\n  ***"},
		{"basic before a pair", "x Basic password: hunter2hunter2", "x Basic ***: ***"},
		{"bearer value of a secret key", "auth: Bearer tok-12345678", "auth: Bearer ***"},
		{"bearer credential on the next line", "auth: Bearer\n  tok-12345678", "auth: Bearer ***"},
		{"bearer in a header dump", "map[X-Auth-Token:[Bearer hunter2hunter2]]", "map[X-Auth-Token:[Bearer ***]]"},
		{"basic behind a bracket", "auth:(Basic dXNlcjpodW50ZXIy)", "auth:(Basic ***)"},
		{"bracketed bearer at a line end", "auth: <Bearer\n tok-12345678>", "auth: <Bearer ***>"},
		{"bearer behind other text", "auth:v1/Bearer hunter2hunter2", "auth:*** ***"},
		{"secret ending in a scheme word", "password: hunter2-basic", "password: ***"},
		{"non-ASCII secret ending in a scheme word", "password: пароль-basic", "password: ***"},
		{"punctuation secret ending in a scheme word", "password: $%!?-basic", "password: ***"},
		{"cut pem block", "-----BEGIN PRIVATE KEY-----\nMIIEow", "-----BEGIN PRIVATE KEY-----\n***"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FreeText(tt.in); got != tt.want {
				t.Errorf("FreeText(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestFreeText_KeepsOrdinaryText(t *testing.T) {
	for _, in := range []string{
		"KEYCLOAK_URL=https://kc.example",
		"tokens: 5",
		"passed: true",
		"SMTP_AUTH=enabled",
		"IMAGE_TAG=1.2.3-alpine",
		"-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----",
		"error: container app is unhealthy",
		"password=abc", // shorter than minSecretLen
	} {
		if got := FreeText(in); got != in {
			t.Errorf("FreeText(%q) = %q, want unchanged", in, got)
		}
	}
}

func TestFreeText_PlantedSecretNeverSurvives(t *testing.T) {
	const secret = "Zq8-planted-Secret-42"
	for _, in := range []string{
		"PASSWORD=" + secret,
		`{"password":"` + secret + `"}`,
		"token: " + secret,
		"https://u:" + secret + "@h/x",
		"error: DB_PASSWORD=" + secret,
		"a: b: c: token=" + secret,
	} {
		if got := FreeText(in); strings.Contains(got, secret) {
			t.Errorf("FreeText(%q) = %q still contains the secret", in, got)
		}
	}
}

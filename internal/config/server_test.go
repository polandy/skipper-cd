package config_test

import "testing"

func TestLoad_UIURL(t *testing.T) {
	notAbsolute := func(v string) string {
		return `ui_url: "` + v + `" is not an absolute http(s) URL; set it to the address the web UI is opened under, for example https://skipper.example.org`
	}
	const credentials = "ui_url: must not contain credentials"
	for _, tc := range []struct {
		name, value, want, wantErr string
	}{
		{name: "empty", value: ""},
		{name: "http", value: "http://skipper.example.org:8080", want: "http://skipper.example.org:8080"},
		{name: "trailing slashes", value: "https://skipper.example.org//", want: "https://skipper.example.org"},
		{name: "path", value: "https://host/skipper/", want: "https://host/skipper"},
		{name: "relative path", value: "/skipper", wantErr: notAbsolute("/skipper")},
		{name: "only a slash", value: "/", wantErr: notAbsolute("/")},
		{name: "ftp", value: "ftp://skipper.example.org", wantErr: notAbsolute("ftp://skipper.example.org")},
		{name: "no host", value: "https://:8080", wantErr: notAbsolute("https://:8080")},
		{name: "scheme only", value: "https://", wantErr: notAbsolute("https://")},
		{name: "query", value: "https://host?a=1", wantErr: notAbsolute("https://host?a=1")},
		{name: "empty query", value: "https://host?", wantErr: notAbsolute("https://host?")},
		{name: "fragment", value: "https://host/#x", wantErr: notAbsolute("https://host/#x")},
		{name: "comma", value: "https://host/a,b", wantErr: notAbsolute("https://host/a,b")},
		{name: "semicolon", value: "https://host/a;b", wantErr: notAbsolute("https://host/a;b")},
		{name: "space", value: "https://host/a b", wantErr: notAbsolute("https://host/a b")},
		{name: "credentials", value: "https://user:pass@host", wantErr: credentials},
		{name: "credentials in an unparsable value", value: "https://user:pa ss@host", wantErr: credentials},
		{name: "credentials without a scheme", value: "user:pass@host", wantErr: credentials},
		{name: "at sign in the path", value: "https://host/@skipper", want: "https://host/@skipper"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadStringToConfig(t, minimalConfig+"ui_url: \""+tc.value+"\"\n")
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.UIURL != tc.want {
				t.Errorf("UIURL = %q, want %q", cfg.UIURL, tc.want)
			}
		})
	}
}

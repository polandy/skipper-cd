package registry

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// dockerHubIndexKey is where docker login stores Hub credentials, not the API host.
const dockerHubIndexKey = "https://index.docker.io/v1/"

// DockerConfigPath returns $DOCKER_CONFIG/config.json, else ~/.docker/config.json.
func DockerConfigPath() string {
	if dir := os.Getenv("DOCKER_CONFIG"); dir != "" {
		return filepath.Join(dir, "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".docker", "config.json")
}

// dockerAuth is a base64 "user:pass" blob or explicit fields.
type dockerAuth struct {
	Auth     string `json:"auth"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// DockerConfigCredentials reads the docker config per lookup; missing means anonymous, credential helpers are not consulted.
func DockerConfigCredentials(path string) Credentials {
	return func(host string) (string, string, bool) {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", "", false
		}
		var cfg struct {
			Auths map[string]dockerAuth `json:"auths"`
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			return "", "", false
		}
		for _, key := range credentialKeys(host) {
			if a, ok := cfg.Auths[key]; ok {
				return decodeAuth(a)
			}
		}
		return "", "", false
	}
}

// credentialKeys lists auths keys in precedence: host, https:// form, and Hub's legacy index key.
func credentialKeys(host string) []string {
	keys := []string{host, "https://" + host}
	if host == dockerHubAPIHost {
		keys = append(keys, dockerHubIndexKey, "docker.io", "index.docker.io")
	}
	return keys
}

// decodeAuth extracts user/pass from one auths entry.
func decodeAuth(a dockerAuth) (string, string, bool) {
	if a.Auth != "" {
		decoded, err := base64.StdEncoding.DecodeString(a.Auth)
		if err != nil {
			return "", "", false
		}
		if user, pass, ok := strings.Cut(string(decoded), ":"); ok {
			return user, pass, true
		}
		return "", "", false
	}
	if a.Username != "" {
		return a.Username, a.Password, true
	}
	return "", "", false
}

// basicAuth renders the base64 payload of a Basic Authorization header.
func basicAuth(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}

package updatenotes

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/imageref"
)

// Facts are names a stack uses; they never hold a value.
type Facts struct {
	EnvNames []string
	Volumes  []string
	Images   []string // repositories of the stack's other services
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

const maxVolumeChars = 128

// FactsOf collects the names one service of a stack uses; envFileKeys are the keys of its env files.
func FactsOf(f *compose.File, service string, envFileKeys []string) Facts {
	var services map[string]compose.Service
	if f != nil {
		services = f.Services
	}
	env := append(services[service].EnvNames(), envFileKeys...)
	var images []string
	for name, other := range services {
		if repo := repository(other.Image); name != service && repo != "" {
			images = append(images, repo)
		}
	}
	volumes := services[service].VolumeTargets()
	for i := range volumes {
		volumes[i] = strings.TrimRight(volumes[i], "/")
	}
	return Facts{
		EnvNames: unique(slices.DeleteFunc(env, func(n string) bool { return !envName.MatchString(n) })),
		Volumes:  slices.DeleteFunc(unique(volumes), func(v string) bool { return !isVolumePath(v) }),
		Images:   unique(images),
	}
}

// Names lists every name a release note is searched for, each once.
func (f Facts) Names() []string {
	var names []string
	for _, name := range slices.Concat(f.EnvNames, f.Volumes, f.imageNames()) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// imageNames is what a note calls an image: the last part of its repository.
func (f Facts) imageNames() []string {
	var names []string
	for _, repo := range f.Images {
		names = append(names, path.Base(repo))
	}
	return unique(names)
}

func unique(names []string) []string {
	slices.Sort(names)
	return slices.Compact(names)
}

func isVolumePath(v string) bool {
	return strings.HasPrefix(v, "/") && utf8.RuneCountInString(v) <= maxVolumeChars && !strings.ContainsFunc(v, unicode.IsSpace)
}

var interpolation = regexp.MustCompile(`\$\{[^}]*\}|\$\w+`)

// repository is an image's name without tag and digest; "" when an interpolation hides it.
func repository(image string) string {
	name, _, _ := imageref.Split(interpolation.ReplaceAllString(image, "$$"))
	// An interpolated registry host is left out.
	for {
		head, rest, ok := strings.Cut(name, "/")
		if !ok || !strings.Contains(head, "$") {
			break
		}
		name = rest
	}
	if strings.Contains(name, "$") {
		return ""
	}
	return name
}

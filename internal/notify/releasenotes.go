package notify

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
)

// ImageSource returns the source-repository URL a local image declares, "" when it declares none.
type ImageSource func(ctx context.Context, ref string) (string, error)

// Outputter runs a command and returns its stdout.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// imageSourceTimeout keeps a slow docker from using up the request timeout the message itself needs.
const imageSourceTimeout = 3 * time.Second

const imageSourceFormat = `{{index .Config.Labels "org.opencontainers.image.source"}}`

// forgeReleaseFmts maps a known forge host to its release page, by owner/repo and tag.
var forgeReleaseFmts = map[string]string{
	"github.com":   githubReleasesFmt,
	"codeberg.org": "https://codeberg.org/%s/releases/tag/%s",
	"gitlab.com":   "https://gitlab.com/%s/-/releases/%s",
}

var (
	repoPathRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	imageTagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// DockerImageSource reads the org.opencontainers.image.source label of an image on this host.
func DockerImageSource(out Outputter) ImageSource {
	return func(ctx context.Context, ref string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, imageSourceTimeout)
		defer cancel()
		b, err := out.Output(ctx, "", "docker", "image", "inspect", "--format", imageSourceFormat, inspectRef(ref))
		return strings.TrimSpace(string(b)), err
	}
}

// inspectRef turns an event's image reference into one docker resolves: repo@sha256:… when pinned, else repo:tag without the short id.
func inspectRef(ref string) string {
	name, digest, _ := strings.Cut(ref, "@")
	if strings.HasPrefix(digest, "sha256:") {
		return imageRepository(name) + "@" + digest
	}
	return name
}

// labelReleaseURL builds the release page of tag from a source label; "" unless it is https://<known forge>/<owner>/<repo>.
func labelReleaseURL(source, tag string) string {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	format, known := forgeReleaseFmts[strings.ToLower(u.Host)]
	path := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if !known || !repoPathRe.MatchString(path) || !imageTagRe.MatchString(tag) {
		return ""
	}
	return fmt.Sprintf(format, path, tag)
}

// ReleaseNotesURL builds the release page of tag for the image ref: from the source label src reads, else by the ghcr.io rule; "" when neither applies.
// A lookup error counts as no label. A suffix the tag shares with ref's own ("-alpine") is no part of the release name.
func ReleaseNotesURL(ctx context.Context, src ImageSource, ref, tag string) string {
	if _, bare, _ := splitTagSuffix(imageTag(ref), tag); bare != "" {
		tag = bare
	}
	if src != nil {
		if source, err := src(ctx, ref); err == nil {
			if link := labelReleaseURL(source, tag); link != "" {
				return link
			}
		}
	}
	if !imageTagRe.MatchString(tag) {
		return ""
	}
	return releaseURL(serviceChange{newRepo: imageRepository(ref), newTag: tag})
}

// releaseNotes links the release of a single version change; anything else keeps what m has.
func (f ntfyFormatter) releaseNotes(ctx context.Context, ev events.DeployEvent, m compactMessage) string {
	if f.source == nil || m.releaseTag == "" {
		return m.ReleaseNotes
	}
	return ReleaseNotesURL(ctx, f.source, ev.ImageChanges[0].New, m.releaseTag)
}

package relnotes

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

const (
	giteaPageSize = 50
	giteaMaxPages = 6
)

// giteaRelease is the part of a Gitea or Forgejo answer that is read; its html_url is not trusted.
type giteaRelease struct {
	Tag        string    `json:"tag_name"`
	Published  time.Time `json:"published_at"`
	Body       string    `json:"body"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
}

func (c *Client) giteaReleases(ctx context.Context, src Source) ([]Release, error) {
	repo := url.PathEscape(src.Owner) + "/" + url.PathEscape(src.Repo)
	base := "https://" + src.Host
	list := base + "/api/v1/repos/" + repo + "/releases?limit=" + strconv.Itoa(giteaPageSize) + "&page="
	var releases []Release
	for page := 1; page <= giteaMaxPages; page++ {
		var answered []giteaRelease
		if _, _, err := c.getList(ctx, list+strconv.Itoa(page), &answered); err != nil {
			return nil, err
		}
		for _, r := range answered {
			text, cut, linkOnly := noteText(r.Body)
			releases = append(releases, Release{
				Tag: r.Tag, URL: base + "/" + repo + "/releases/tag/" + url.PathEscape(r.Tag), Published: r.Published,
				Text: text, Draft: r.Draft, Prerelease: r.Prerelease, Cut: cut, LinkOnly: linkOnly,
			})
		}
		if len(answered) < giteaPageSize {
			break
		}
	}
	return releases, nil
}

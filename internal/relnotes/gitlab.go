package relnotes

import (
	"context"
	"net/url"
	"time"
)

const gitlabAPI = "https://gitlab.com/api/v4"

// gitlabRelease is the part of the API's answer that is read; its links are not trusted.
type gitlabRelease struct {
	Tag         string    `json:"tag_name"`
	Released    time.Time `json:"released_at"`
	Description string    `json:"description"`
	Upcoming    bool      `json:"upcoming_release"`
}

func (c *Client) gitlabReleases(ctx context.Context, src Source) ([]Release, error) {
	owner, repo := url.PathEscape(src.Owner), url.PathEscape(src.Repo)
	web := "https://" + hostGitLab + "/" + owner + "/" + repo + "/-/releases/"
	next := gitlabAPI + "/projects/" + owner + "%2F" + repo + "/releases?per_page=100"
	var releases []Release
	for page := 0; page < maxPages && next != ""; page++ {
		var list []gitlabRelease
		link, asked, err := c.getList(ctx, next, &list)
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			if r.Upcoming {
				continue
			}
			text, cut, linkOnly := noteText(r.Description)
			releases = append(releases, Release{
				Tag: r.Tag, URL: web + url.PathEscape(r.Tag), Published: r.Released,
				Text: text, Cut: cut, LinkOnly: linkOnly,
			})
		}
		next, err = nextPage(link, asked)
		if err != nil {
			return nil, err
		}
	}
	return releases, nil
}

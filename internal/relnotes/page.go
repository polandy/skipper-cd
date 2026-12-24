package relnotes

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var (
	documentRe = regexp.MustCompile(`(?i)^\s*(?:<!--(?s:.*?)-->\s*)*<(?:!doctype\s+html|html)\b`)
	headRe     = regexp.MustCompile(`(?is)<head\b[^>]*>.*?</head\s*>`)
	// The elements around the content of a document, which a release body never has.
	frameRe = regexp.MustCompile(`(?i)<!doctype[^>]*>|</?(?:html|body|main|article|section|nav|header|footer|aside)` + attributes)
)

// Page fetches the page of one version of a "page" source and returns it as a Release.
func (c *Client) Page(ctx context.Context, src Source, version string) (Release, error) {
	if src.Kind != KindPage {
		return Release{}, fmt.Errorf("relnotes: a %q source has no page per version", src.Kind)
	}
	// Escaping keeps "/" inside one segment, but "." and ".." stay path steps.
	if version == "" || version == "." || version == ".." {
		return Release{}, fmt.Errorf("relnotes: %q is no version", version)
	}
	address := strings.ReplaceAll(src.Page, versionPlaceholder, url.PathEscape(version))
	resp, err := c.send(ctx, address, "", "")
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	host := resp.Request.URL.Host
	if resp.StatusCode != http.StatusOK {
		drain(resp.Body)
		return Release{}, c.refusal(host, resp)
	}
	data, err := readAnswer(host, resp.Body)
	if err != nil {
		return Release{}, err
	}
	body := strings.TrimPrefix(string(data), "\ufeff")
	if documentRe.MatchString(body) {
		body = frameRe.ReplaceAllString(headRe.ReplaceAllString(body, ""), "\n")
	}
	text, cut, linkOnly := noteText(body)
	return Release{Tag: version, URL: resp.Request.URL.String(), Text: text, Cut: cut, LinkOnly: linkOnly}, nil
}

package mcpserver

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MIME types of the resources.
const (
	mimeMarkdown = "text/markdown"
	mimeJSON     = "application/json"
)

// URI prefixes of the resource templates; the rest of the URI is the stack name or deploy id.
const (
	stackURIPrefix  = "skipper://stack/"
	deployURIPrefix = "skipper://deploy/"
)

//go:embed glossary/*.md
var glossaryFS embed.FS

// glossary is the static reference text, one resource per file in glossary/.
var glossary = []struct{ name, description string }{
	{"statuses", "What each deploy event status means, and the system phases _nixos, _config and _project_dir."},
	{"hold", "Why a failed change is held, what releases it, and the backoff of failures before start."},
	{"health-gate", "When a deploy is health gated, the wait budget, and how the gate decides between success, rollback and hold."},
}

// addResources registers the glossary and the stack and deploy templates.
func addResources(s *mcp.Server, t *tools) {
	for _, g := range glossary {
		uri := "skipper://glossary/" + g.name
		text, err := glossaryFS.ReadFile("glossary/" + g.name + ".md")
		if err != nil {
			panic(err) // embedded at build time; a missing file is a build bug
		}
		s.AddResource(&mcp.Resource{URI: uri, Name: "glossary-" + g.name, MIMEType: mimeMarkdown, Description: g.description},
			func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				t.opts.Audit.log(uri, nil, "", nil, len(text), 0)
				return contents(uri, mimeMarkdown, string(text)), nil
			})
	}
	s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: stackURIPrefix + "{name}", Name: "stack", MIMEType: mimeJSON,
		Description: "The skipper_stack answer for one stack."},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			name, err := url.PathUnescape(strings.TrimPrefix(req.Params.URI, stackURIPrefix))
			if err != nil {
				return nil, fmt.Errorf("%s: give a stack name from skipper_overview", ident(req.Params.URI))
			}
			return readAs(ctx, t.opts, req.Params.URI, stackURIPrefix+"{name}", stackIn{Stack: name}, t.stack)
		})
	s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: deployURIPrefix + "{id}", Name: "deploy", MIMEType: mimeJSON,
		Description: "The skipper_deploy answer for one deploy event."},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			id, err := strconv.ParseInt(strings.TrimPrefix(req.Params.URI, deployURIPrefix), 10, 64)
			if err != nil {
				return nil, errors.New("give a deploy event id from skipper_deploys, e.g. skipper://deploy/42")
			}
			return readAs(ctx, t.opts, req.Params.URI, deployURIPrefix+"{id}", deployIn{ID: id}, t.deploy)
		})
}

// readAs answers a template read with the JSON its tool would return, fitted and audited the same way.
func readAs[In any, Out sized](ctx context.Context, opts Options, uri, template string, in In, h handler[In, Out]) (*mcp.ReadResourceResult, error) {
	_, _, body, err := run(ctx, opts, template, in, h, bodySize)
	if err != nil {
		return nil, err
	}
	return contents(uri, mimeJSON, string(body)), nil
}

// bodySize is the size of a resource answer, which carries the body only.
func bodySize(_ string, body []byte) (int, error) { return len(body), nil }

func contents(uri, mime, text string) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: mime, Text: text}}}
}

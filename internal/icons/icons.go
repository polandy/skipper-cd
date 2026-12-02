// Package icons resolves and caches stack icons for the UI: repo file, slug override, then name auto-match.
package icons

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/polandy/skipper-cd/internal/regularfile"
)

// ErrNotFound means no icon could be resolved; callers answer 404.
var ErrNotFound = errors.New("icon not found")

// Fetcher fetches a slug's icon; found=false is a cached definitive miss, a non-nil err a transient failure.
type Fetcher interface {
	Fetch(ctx context.Context, slug string) (data []byte, contentType string, found bool, err error)
}

// Request identifies a stack whose icon to resolve.
type Request struct {
	Name string // stack name; drives auto-match and the monogram fallback
	Slug string // optional config icon: override; empty derives the slug from Name
	Dir  string // stack directory in the clone, holding an optional icon.svg/png
}

// Result is a resolved icon ready to serve.
type Result struct {
	Data        []byte
	ContentType string
}

// Service resolves stack icons against a local cache and a Fetcher.
type Service struct {
	cacheDir string
	fetcher  Fetcher
}

// New returns a Service caching icons under cacheDir and fetching misses through fetcher.
func New(cacheDir string, fetcher Fetcher) *Service {
	return &Service{cacheDir: cacheDir, fetcher: fetcher}
}

// Resolve tries repo override, configured slug, then name auto-match; ErrNotFound when nothing matches.
func (s *Service) Resolve(ctx context.Context, req Request) (Result, error) {
	if res, ok := repoOverride(req.Dir); ok {
		return res, nil
	}

	slug := slugify(req.Slug)
	if slug == "" {
		slug = slugify(req.Name)
	}
	if slug == "" {
		return Result{}, ErrNotFound
	}

	if res, state := s.cacheLookup(slug); state != cacheUnknown {
		if state == cacheMiss {
			return Result{}, ErrNotFound
		}
		return res, nil
	}

	data, contentType, found, err := s.fetcher.Fetch(ctx, slug)
	if err != nil {
		return Result{}, fmt.Errorf("fetch icon %q: %w", slug, err)
	}
	if !found {
		s.cacheNegative(slug)
		return Result{}, ErrNotFound
	}

	s.cachePositive(slug, contentType, data)
	return Result{Data: data, ContentType: contentType}, nil
}

// Lacks reports that req is known to have no icon: no repo override and a negative cache marker for its slug.
// An unfetched slug is not known to lack one, so the UI still asks once.
func (s *Service) Lacks(req Request) bool {
	if _, ok := repoOverride(req.Dir); ok {
		return false
	}
	slug := slugify(req.Slug)
	if slug == "" {
		slug = slugify(req.Name)
	}
	if slug == "" {
		return true
	}
	_, state := s.cacheLookup(slug)
	return state == cacheMiss
}

// ClearCache removes every cached icon, positive and negative.
func (s *Service) ClearCache() error {
	entries, err := os.ReadDir(s.cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read icon cache: %w", err)
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(s.cacheDir, e.Name())); err != nil {
			return fmt.Errorf("clear icon cache: %w", err)
		}
	}
	return nil
}

// maxRepoIconBytes caps a repo override read; nothing larger is a plausible icon.
const maxRepoIconBytes = 256 << 10

// repoOverride serves a pushed icon file, ignoring symlinks, non-regular and oversized files.
func repoOverride(dir string) (Result, bool) {
	if dir == "" {
		return Result{}, false
	}
	for _, ext := range []string{".svg", ".png"} {
		path := filepath.Join(dir, "icon"+ext)
		data, err := regularfile.ReadFile(path, maxRepoIconBytes, regularfile.RejectLinks)
		if err == nil {
			return Result{Data: data, ContentType: contentTypeForExt(ext)}, true
		}
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("repo icon ignored", "path", path, "err", err)
		}
	}
	return Result{}, false
}

type cacheState int

const (
	cacheUnknown cacheState = iota // not cached; fetch needed
	cacheHit                       // positive entry present
	cacheMiss                      // negative marker present
)

const negativeExt = ".missing"

func (s *Service) cacheLookup(slug string) (Result, cacheState) {
	for _, ext := range []string{".svg", ".png", ".webp"} {
		data, err := os.ReadFile(filepath.Join(s.cacheDir, slug+ext))
		if err == nil {
			return Result{Data: data, ContentType: contentTypeForExt(ext)}, cacheHit
		}
	}
	if _, err := os.Stat(filepath.Join(s.cacheDir, slug+negativeExt)); err == nil {
		return Result{}, cacheMiss
	}
	return Result{}, cacheUnknown
}

// Logged: a broken cache dir would silently refetch on every request.
func (s *Service) cachePositive(slug, contentType string, data []byte) {
	s.cacheWrite(slug+extForContentType(contentType), data)
}

func (s *Service) cacheNegative(slug string) {
	s.cacheWrite(slug+negativeExt, nil)
}

func (s *Service) cacheWrite(name string, data []byte) {
	if err := os.MkdirAll(s.cacheDir, 0o755); err != nil {
		slog.Warn("icon cache dir creation failed; icons will be re-fetched", "dir", s.cacheDir, "err", err)
		return
	}
	if err := os.WriteFile(filepath.Join(s.cacheDir, name), data, 0o644); err != nil {
		slog.Warn("icon cache write failed; icon will be re-fetched", "file", name, "err", err)
	}
}

// slugify yields a lowercase dash-separated token that cannot carry path traversal.
func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func contentTypeForExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "image/svg+xml"
	}
}

func extForContentType(contentType string) string {
	switch contentType {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ".svg"
	}
}

// Package whatsnew reads the release text people see once after an update (docs/dev/whatsnew-spec.md).
package whatsnew

import (
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Text is the release text this build ships.
//
//go:embed whatsnew.md
var Text string

// ErrFormat marks a file the grammar does not allow.
var ErrFormat = errors.New("whatsnew.md format")

const (
	titleLine        = "# What's new"
	languagesKey     = "languages:"
	sinceKey         = "since:"
	nothingPrefix    = "nothing visible:"
	sectionPrefix    = "## "
	languagePrefix   = "### "
	pointPrefix      = "- "
	headerLineCount  = 3
	versionPartCount = 3
)

var (
	versionRE = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
	pointRE   = regexp.MustCompile("^- \\*\\*([^*`]+)\\*\\* ([^`]+) `([^`]+)`$")
	// Links, HTML, issue numbers and emphasis; an underscore inside a word (a config key) is fine.
	markupRE = regexp.MustCompile(`\*|\[|\]|~~|<[A-Za-z/!]|://|www\.|#\d|(^|\s)_[^_]+_($|[\s.,;:!?])`)
)

// Version is a released version, major.minor.patch.
type Version struct{ Major, Minor, Patch int }

// ParseVersion reads "1.2.3"; no prefix, no pre-release.
func ParseVersion(s string) (Version, error) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("%q is not a version like 1.2.3", s)
	}
	var n [versionPartCount]int
	for i := range n {
		v, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Version{}, fmt.Errorf("%q is not a version like 1.2.3: %w", s, err)
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2]}, nil
}

// Compare orders versions by their numbers.
func (v Version) Compare(o Version) int {
	return cmp.Or(cmp.Compare(v.Major, o.Major), cmp.Compare(v.Minor, o.Minor), cmp.Compare(v.Patch, o.Patch))
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Point is one thing a person can do now.
type Point struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Place string `json:"place"`
}

// Section is one version: either points per language, or why nothing is visible.
type Section struct {
	Version        Version
	NothingVisible string
	Points         map[string][]Point
}

// Doc is the parsed file, sections in file order.
type Doc struct {
	Languages []string
	Since     Version
	Sections  []Section
}

// Parse reads the file; it judges the grammar only, not counts, lengths or order.
func Parse(text string) (Doc, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	doc, err := parseHeader(lines)
	if err != nil {
		return Doc{}, err
	}
	p := parser{doc: doc}
	for i := headerLineCount; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t")
		if line == "" {
			continue
		}
		if err := p.read(line); err != nil {
			where := fmt.Sprintf("line %d", i+1)
			if n := len(p.doc.Sections); n > 0 {
				where += ", section " + p.doc.Sections[n-1].Version.String()
			}
			return Doc{}, fmt.Errorf("%w: %s: %w", ErrFormat, where, err)
		}
	}
	return p.doc, nil
}

func parseHeader(lines []string) (Doc, error) {
	at := func(i int) string {
		if i < len(lines) {
			return strings.TrimSpace(lines[i])
		}
		return ""
	}
	if at(0) != titleLine {
		return Doc{}, fmt.Errorf("%w: line 1: want %q", ErrFormat, titleLine)
	}
	list, ok := strings.CutPrefix(at(1), languagesKey)
	var doc Doc
	for _, l := range strings.Split(list, ",") {
		doc.Languages = append(doc.Languages, strings.TrimSpace(l))
	}
	if !ok || slices.Contains(doc.Languages, "") {
		return Doc{}, fmt.Errorf("%w: line 2: want %q with the app's languages", ErrFormat, languagesKey)
	}
	since, ok := strings.CutPrefix(at(2), sinceKey)
	v, err := ParseVersion(strings.TrimSpace(since))
	if !ok || err != nil {
		return Doc{}, fmt.Errorf("%w: line 3: want %q with the first version the rules apply to", ErrFormat, sinceKey)
	}
	doc.Since = v
	return doc, nil
}

type parser struct {
	doc  Doc
	lang string // the open "### " block of the last section
}

func (p *parser) read(line string) error {
	if rest, ok := strings.CutPrefix(line, sectionPrefix); ok {
		v, err := ParseVersion(rest)
		if err != nil {
			return err
		}
		p.doc.Sections = append(p.doc.Sections, Section{Version: v})
		p.lang = ""
		return nil
	}
	if len(p.doc.Sections) == 0 {
		return fmt.Errorf("want a %q<version> heading, not %q", sectionPrefix, line)
	}
	s := &p.doc.Sections[len(p.doc.Sections)-1]
	switch {
	case strings.HasPrefix(line, nothingPrefix):
		reason := strings.TrimSpace(strings.TrimPrefix(line, nothingPrefix))
		if reason == "" || s.Points != nil || s.NothingVisible != "" {
			return fmt.Errorf("%q needs a reason and is the only line of its section", nothingPrefix)
		}
		s.NothingVisible = reason
		return nil
	case s.NothingVisible != "":
		return fmt.Errorf("%q needs a reason and is the only line of its section", nothingPrefix)
	case strings.HasPrefix(line, languagePrefix):
		return p.open(s, strings.TrimPrefix(line, languagePrefix))
	case strings.HasPrefix(line, pointPrefix) && p.lang != "":
		return p.add(s, line)
	default:
		return fmt.Errorf("want %q<language> before a point, or %q <reason>; got %q", languagePrefix, nothingPrefix, line)
	}
}

func (p *parser) open(s *Section, lang string) error {
	if !slices.Contains(p.doc.Languages, lang) {
		return fmt.Errorf("language %q is not in %q %s", lang, languagesKey, strings.Join(p.doc.Languages, ", "))
	}
	if _, ok := s.Points[lang]; ok {
		return fmt.Errorf("a second %q block", languagePrefix+lang)
	}
	if s.Points == nil {
		s.Points = map[string][]Point{}
	}
	s.Points[lang] = []Point{}
	p.lang = lang
	return nil
}

func (p *parser) add(s *Section, line string) error {
	m := pointRE.FindStringSubmatch(line)
	if m == nil {
		return errors.New("a point is \"- **What you can do now.** One sentence. `Where`\"")
	}
	if markupRE.MatchString(m[1]) || markupRE.MatchString(m[2]) || markupRE.MatchString(m[3]) {
		return fmt.Errorf("no links, issue numbers or other Markdown in a point: %q", line)
	}
	s.Points[p.lang] = append(s.Points[p.lang], Point{Title: m[1], Text: m[2], Place: m[3]})
	return nil
}

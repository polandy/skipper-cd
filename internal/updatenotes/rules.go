package updatenotes

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/polandy/skipper-cd/internal/imageref"
)

// Update is one available update of one service.
type Update struct {
	Stack, Service string
	Image          string   // repository without tag or digest
	Running        string   // tag
	Target         string   // tag
	Siblings       []string // image references of the stack's other services
}

// Advice is what the rules say; the zero Rule means no rule fired.
type Advice struct {
	Level string // imageref level word: patch, minor, major, digest, unclassifiable
	Rule  string
	Line  string
	Stop  string
	Steps []Step
}

// The rule names.
const (
	ruleDowngrade      = "downgrade"
	ruleRebuilt        = "rebuilt"
	ruleDatabaseMajor  = "database major"
	ruleDatabaseSeries = "database series"
	ruleDatabasePatch  = "database patch"
	ruleOneMajor       = "one major at a time"
)

// family adds the advice for one kind of image; it adds nothing when its rule does not fire.
type family func(u Update, a *Advice)

// families is keyed by image name without registry host and "library/".
var families = map[string]family{
	// https://www.postgresql.org/docs/current/upgrading.html
	"postgres":               postgres,
	"postgis/postgis":        postgres,
	"pgvector/pgvector":      postgres,
	"timescale/timescaledb":  postgres,
	"tensorchord/pgvecto-rs": postgres,
	"immich-app/postgres":    postgres,
	// https://mariadb.com/kb/en/downgrading-between-major-versions-of-mariadb/ and https://hub.docker.com/_/mariadb
	"mariadb": mariaDB,
	// https://docs.linuxserver.io/images/docker-mariadb/
	"linuxserver/mariadb": mariaDB,
	// https://www.mongodb.com/docs/manual/release-notes/8.0-upgrade-standalone/
	"mongo": mongoDB,
	// https://docs.nextcloud.com/server/latest/admin_manual/maintenance/upgrade.html
	"nextcloud":             nextcloud,
	"linuxserver/nextcloud": nextcloud,
}

// ByRule says what the built-in rules know about an update.
func ByRule(u Update) Advice {
	a := Advice{Level: imageref.TagLevel(u.Running, u.Target).String()}
	switch {
	case u.Running == u.Target:
		a.Level = imageref.LevelDigest.String()
		a.Rule, a.Line = ruleRebuilt, "Same version, new image. A rebuild has no release notes."
	case newer(u.Target, u.Running):
		a.Rule = ruleDowngrade
		a.Line = fmt.Sprintf("This is a downgrade: %s is older than %s. Most software cannot open data written by a newer version.",
			u.Target, u.Running)
	default:
		if f := families[shortName(u.Image)]; f != nil {
			f(u, &a)
		}
	}
	return a
}

// newer reports whether tag is a newer version of the same shape as than.
func newer(than, tag string) bool { return imageref.NewerTag(than, []string{tag}) != "" }

// shortName drops tag, digest, registry host and "library/" from an image reference.
func shortName(image string) string {
	name, _, _ := imageref.Split(image)
	if host, rest, ok := strings.Cut(name, "/"); ok && (strings.ContainsAny(host, ".:") || host == "localhost") {
		name = rest
	}
	return strings.TrimPrefix(name, "library/")
}

var (
	leadingVersion = regexp.MustCompile(`^(?:version-)?v?(\d+(?:\.\d+)*)`)
	postgresMarker = regexp.MustCompile(`(?:^|-)pg(\d+(?:\.\d+)?)`)
)

// From this major on, PostgreSQL names a major by one number.
const postgresSingleMajor = 10

// versionLimit rejects dates and build numbers, which also bounds the chain of majors.
const versionLimit = 1000

// numbers reads the dotted version a tag starts with; nil when it starts with none.
func numbers(tag string) []int {
	m := leadingVersion.FindStringSubmatch(tag)
	if m == nil {
		return nil
	}
	var nums []int
	for _, part := range strings.Split(m[1], ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			break
		}
		nums = append(nums, n)
	}
	if len(nums) == 0 || nums[0] >= versionLimit {
		return nil
	}
	return nums
}

// postgresVersion reads the numbers naming the PostgreSQL major: two before 10, else one.
// marked is true when a "pg<N>" part names it; nil when the tag has none.
func postgresVersion(tag string) (major []int, marked bool) {
	var nums []int
	if m := postgresMarker.FindStringSubmatch(tag); m != nil {
		nums, marked = numbers(m[1]), true
	} else {
		nums = numbers(tag)
	}
	switch {
	case nums == nil:
		return nil, marked
	case nums[0] < postgresSingleMajor && len(nums) > 1:
		return nums[:2], marked
	default:
		return nums[:1], marked
	}
}

func postgres(u Update, a *Advice) {
	from, marked := postgresVersion(u.Running)
	to, _ := postgresVersion(u.Target)
	// Before 10, a lone first number does not say which major it is.
	if from == nil || to == nil || (from[0] == to[0] && len(from) != len(to)) {
		return
	}
	switch order := slices.Compare(to, from); {
	case order > 0:
		databaseMajor(u, a, dotted(from), dotted(to))
	// A marked tag versions an extension in front, whose release may need work.
	case order == 0 && !marked && newer(u.Running, u.Target):
		databasePatch(a)
	}
}

func dotted(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range nums {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ".")
}

func databaseMajor(u Update, a *Advice, from, to string) {
	a.Rule = ruleDatabaseMajor
	a.Line = fmt.Sprintf("A database major: the data of %s does not start under %s. It needs a dump and a restore.", from, to)
	steps := []Step{
		{
			When: WhenBefore,
			Text: fmt.Sprintf("Check that %s supports PostgreSQL %s.", strings.Join(repositories(u.Siblings), ", "), to),
			Why:  "The other services of this stack use this database.",
		},
		{
			When: WhenBefore, Backup: true,
			Text: fmt.Sprintf("Dump the database while %s still runs, and keep the file outside the data volume.", u.Running),
			Why:  fmt.Sprintf("A copy of the data folder is not enough: %s cannot read it.", to),
		},
		{
			When: WhenChange,
			Text: fmt.Sprintf("In Git: set the tag of %s to %s and give it a new, empty data volume.", u.Service, u.Target),
			Why:  fmt.Sprintf("%s refuses to start on a data folder written by %s.", u.Target, from),
		},
		{When: WhenAfter, Text: fmt.Sprintf("Restore the dump into %s, then let the other services start.", u.Target)},
	}
	a.Steps = ruleSteps(a.Rule, steps)
	if len(repositories(u.Siblings)) == 0 {
		a.Steps = a.Steps[1:]
	}
}

func databasePatch(a *Advice) {
	a.Rule = ruleDatabasePatch
	a.Line = "A database patch keeps the data format. By skipper's rules nothing is needed."
}

func mariaDB(u Update, a *Advice) {
	from, to := numbers(u.Running), numbers(u.Target)
	if len(from) < 2 || len(to) < 2 {
		return
	}
	switch slices.Compare(to[:2], from[:2]) {
	case 1:
		databaseSeries(u, a)
	case 0:
		if newer(u.Running, u.Target) {
			databasePatch(a)
		}
	}
}

func databaseSeries(u Update, a *Advice) {
	a.Rule = ruleDatabaseSeries
	a.Line = "A new MariaDB series upgrades the data in place and cannot go back."
	a.Steps = ruleSteps(a.Rule, []Step{
		{
			When: WhenBefore, Backup: true,
			Text: fmt.Sprintf("Take a backup or a dump while %s still runs.", u.Running),
			Why:  fmt.Sprintf("After the first start of %s the data cannot be used by %s any more.", u.Target, u.Running),
		},
		{
			When: WhenChange,
			Text: fmt.Sprintf("In Git: set the tag of %s to %s and set MARIADB_AUTO_UPGRADE=1 on it, or run mariadb-upgrade in the container after the start.",
				u.Service, u.Target),
		},
		{When: WhenAfter, Text: "Check the container log for the end of the upgrade before you rely on the service."},
	})
}

func mongoDB(u Update, a *Advice) {
	from := numbers(u.Running)
	// Before 4.4 the next stop is another 4.x series, not the next major.
	if from == nil || slices.Compare(from, []int{4, 4}) < 0 {
		return
	}
	stop := fmt.Sprintf("%d.0", from[0]+1)
	oneMajor(u, a, "MongoDB", stop, []Step{
		{When: WhenFirst, Text: fmt.Sprintf("Go to the newest %s release first and let it start once.", stop)},
		{When: WhenBefore, Text: "Before each step, set the feature compatibility version to the version that runs."},
	})
}

func nextcloud(u Update, a *Advice) {
	from := numbers(u.Running)
	if from == nil {
		return
	}
	stop := strconv.Itoa(from[0] + 1)
	oneMajor(u, a, "Nextcloud", stop, []Step{
		{When: WhenFirst, Text: fmt.Sprintf("Go to the newest %s release first and let its upgrade finish.", stop)},
	})
}

// oneMajor fires when an update skips a major.
func oneMajor(u Update, a *Advice, product, stop string, steps []Step) {
	from, to := numbers(u.Running), numbers(u.Target)
	if to == nil || to[0] <= from[0]+1 {
		return
	}
	var chain []string
	for major := from[0]; major <= to[0]; major++ {
		chain = append(chain, strconv.Itoa(major))
	}
	a.Rule, a.Stop = ruleOneMajor, stop
	a.Line = fmt.Sprintf("%s upgrades one major at a time: %s.", product, strings.Join(chain, " → "))
	a.Steps = ruleSteps(a.Rule, steps)
}

// ruleSteps marks steps as rule steps; the ID counts every step of a rule, also one left out later.
func ruleSteps(rule string, steps []Step) []Step {
	for i := range steps {
		steps[i].Origin = OriginRule
		steps[i].ID = StepID(OriginRule, fmt.Sprintf("%s/%d", rule, i+1))
	}
	return steps
}

// repositories lists each image's name once, without tag and digest.
func repositories(images []string) []string {
	var names []string
	for _, image := range images {
		if name, _, _ := imageref.Split(image); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

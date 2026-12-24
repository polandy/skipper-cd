package updatenotes

import (
	"reflect"
	"testing"
)

func update(image, running, target string) Update {
	return Update{Stack: "wiki", Service: "db", Image: image, Running: running, Target: target}
}

func ruleStep(key string, when When, backup bool, text, why string) Step {
	return Step{ID: StepID(OriginRule, key), When: when, Text: text, Why: why, Origin: OriginRule, Backup: backup}
}

func wantAdvice(t *testing.T, u Update, want Advice) {
	t.Helper()
	if got := ByRule(u); !reflect.DeepEqual(got, want) {
		t.Errorf("ByRule(%s %s -> %s)\n got %#v\nwant %#v", u.Image, u.Running, u.Target, got, want)
	}
}

func postgresMajor(siblingStep bool) Advice {
	steps := []Step{
		ruleStep("database major/1", WhenBefore, false,
			"Check that ghcr.io/acme/wiki, redis supports PostgreSQL 17.",
			"The other services of this stack use this database."),
		ruleStep("database major/2", WhenBefore, true,
			"Dump the database while 16.6 still runs, and keep the file outside the data volume.",
			"A copy of the data folder is not enough: 17 cannot read it."),
		ruleStep("database major/3", WhenChange, false,
			"In Git: set the tag of db to 17.2 and give it a new, empty data volume.",
			"17.2 refuses to start on a data folder written by 16."),
		ruleStep("database major/4", WhenAfter, false,
			"Restore the dump into 17.2, then let the other services start.", ""),
	}
	if !siblingStep {
		steps = steps[1:]
	}
	return Advice{
		Level: "major", Rule: "database major",
		Line:  "A database major: the data of 16 does not start under 17. It needs a dump and a restore.",
		Steps: steps,
	}
}

func TestByRule_PostgresMajorNeedsDumpAndRestore(t *testing.T) {
	u := update("postgres", "16.6", "17.2")
	u.Siblings = []string{"ghcr.io/acme/wiki:2.0.0", "", "redis:7@sha256:abc", "redis:7"}
	wantAdvice(t, u, postgresMajor(true))
}

func TestByRule_PostgresMajorWithoutSiblingsHasNoAppCheck(t *testing.T) {
	wantAdvice(t, update("postgres", "16.6", "17.2"), postgresMajor(false))
}

func TestByRule_PostgresPatchKeepsDataFormat(t *testing.T) {
	wantAdvice(t, update("postgres", "16.6", "16.8"), Advice{
		Level: "minor", Rule: "database patch",
		Line: "A database patch keeps the data format. By skipper's rules nothing is needed.",
	})
}

func TestByRule_PostgresFamilyImages(t *testing.T) {
	cases := []struct{ image, running, target, level string }{
		{"postgres", "16.6", "17.2", "major"},
		{"postgis/postgis", "16-3.4", "17-3.5", "unclassifiable"},
		{"pgvector/pgvector", "pg16", "pg17", "unclassifiable"},
		{"pgvector/pgvector", "0.8.0-pg16", "0.8.0-pg17", "unclassifiable"},
		{"timescale/timescaledb", "2.17.2-pg16", "2.17.2-pg17", "unclassifiable"},
		{"tensorchord/pgvecto-rs", "pg16-v0.2.0", "pg17-v0.4.0", "unclassifiable"},
		{"ghcr.io/immich-app/postgres", "14-vectorchord0.3.0-pgvectors0.2.0", "15-vectorchord0.3.0-pgvectors0.2.0", "major"},
	}
	for _, c := range cases {
		t.Run(c.image+" "+c.running, func(t *testing.T) {
			got := ByRule(update(c.image, c.running, c.target))
			if got.Rule != "database major" || got.Level != c.level || len(got.Steps) != 3 {
				t.Errorf("Rule, Level, steps = %q, %q, %d, want database major, %q, 3", got.Rule, got.Level, len(got.Steps), c.level)
			}
		})
	}
}

// An extension release can need work of its own, so it is not a "database patch".
func TestByRule_PostgresExtensionUpdateHasNoRule(t *testing.T) {
	wantAdvice(t, update("timescale/timescaledb", "2.17.2-pg16", "2.18.0-pg16"), Advice{Level: "minor"})
	wantAdvice(t, update("postgis/postgis", "16-3.4", "16-3.5"), Advice{Level: "unclassifiable"})
}

// Before PostgreSQL 10 the major is the first two numbers.
func TestByRule_PostgresBefore10MajorIsTwoNumbers(t *testing.T) {
	for _, c := range []struct{ image, running, target, from, to string }{
		{"postgres", "9.5", "9.6", "9.5", "9.6"},
		{"postgres", "9.5.25", "9.6.24", "9.5", "9.6"},
		{"postgis/postgis", "9.5-2.5", "9.6-2.5", "9.5", "9.6"},
		{"timescale/timescaledb", "1.7.5-pg9.5", "1.7.5-pg9.6", "9.5", "9.6"},
		{"postgres", "9.6.24", "10.23", "9.6", "10"},
		{"postgres", "9", "10", "9", "10"},
	} {
		got := ByRule(update(c.image, c.running, c.target))
		line := "A database major: the data of " + c.from + " does not start under " + c.to + ". It needs a dump and a restore."
		if got.Rule != "database major" || got.Line != line {
			t.Errorf("%s %s -> %s: Rule, Line = %q, %q, want database major, %q", c.image, c.running, c.target, got.Rule, got.Line, line)
		}
	}
	wantAdvice(t, update("postgres", "9.6.1", "9.6.24"), Advice{
		Level: "patch", Rule: "database patch",
		Line: "A database patch keeps the data format. By skipper's rules nothing is needed.",
	})
	// "9" does not say which series runs, so nothing is claimed.
	wantAdvice(t, update("postgres", "9", "9.6"), Advice{Level: "unclassifiable"})
}

func TestByRule_VersionPrefixIsSkipped(t *testing.T) {
	for _, c := range []struct{ image, running, target, rule string }{
		{"postgres", "v16.6", "v17.2", "database major"},
		{"linuxserver/mariadb", "version-10.11.10", "version-11.4.4", "database series"},
		{"linuxserver/nextcloud", "version-28.0.14", "version-30.0.4", "one major at a time"},
	} {
		if got := ByRule(update(c.image, c.running, c.target)); got.Rule != c.rule {
			t.Errorf("%s %s -> %s: Rule = %q, want %q", c.image, c.running, c.target, got.Rule, c.rule)
		}
	}
}

func TestByRule_MariaDBSeriesChange(t *testing.T) {
	series := Advice{
		Level: "major", Rule: "database series",
		Line: "A new MariaDB series upgrades the data in place and cannot go back.",
		Steps: []Step{
			ruleStep("database series/1", WhenBefore, true,
				"Take a backup or a dump while 10.11.10 still runs.",
				"After the first start of 11.4.4 the data cannot be used by 10.11.10 any more."),
			ruleStep("database series/2", WhenChange, false,
				"In Git: set the tag of db to 11.4.4 and set MARIADB_AUTO_UPGRADE=1 on it, or run mariadb-upgrade in the container after the start.", ""),
			ruleStep("database series/3", WhenAfter, false,
				"Check the container log for the end of the upgrade before you rely on the service.", ""),
		},
	}
	for _, image := range []string{"mariadb", "lscr.io/linuxserver/mariadb"} {
		wantAdvice(t, update(image, "10.11.10", "11.4.4"), series)
	}
	if got := ByRule(update("mariadb", "11.4.4", "11.8.1")); got.Rule != "database series" || got.Level != "minor" {
		t.Errorf("Rule, Level = %q, %q, want database series, minor", got.Rule, got.Level)
	}
	wantAdvice(t, update("mariadb", "11.4.3", "11.4.4"), Advice{
		Level: "patch", Rule: "database patch",
		Line: "A database patch keeps the data format. By skipper's rules nothing is needed.",
	})
	wantAdvice(t, update("mariadb", "11", "12"), Advice{Level: "major"})
}

func skipped(line, stop string, steps ...Step) Advice {
	return Advice{Level: "major", Rule: "one major at a time", Line: line, Stop: stop, Steps: steps}
}

func mongoSteps(stop string) []Step {
	return []Step{
		ruleStep("one major at a time/1", WhenFirst, false,
			"Go to the newest "+stop+" release first and let it start once.", ""),
		ruleStep("one major at a time/2", WhenBefore, false,
			"Before each step, set the feature compatibility version to the version that runs.", ""),
	}
}

func TestByRule_MongoSkippedMajorNamesTheStop(t *testing.T) {
	wantAdvice(t, update("mongo", "6.0.19", "8.0.4"),
		skipped("MongoDB upgrades one major at a time: 6 → 7 → 8.", "7.0", mongoSteps("7.0")...))
	wantAdvice(t, update("mongo", "5.0.2", "8.0.4"),
		skipped("MongoDB upgrades one major at a time: 5 → 6 → 7 → 8.", "6.0", mongoSteps("6.0")...))
	wantAdvice(t, update("mongo", "4.4.29", "6.0.19"),
		skipped("MongoDB upgrades one major at a time: 4 → 5 → 6.", "5.0", mongoSteps("5.0")...))
	wantAdvice(t, update("mongo", "7.0.16", "8.0.4"), Advice{Level: "major"})
	// Before 4.4 the next stop is another 4.x series, which the rule does not know.
	wantAdvice(t, update("mongo", "4.2.24", "6.0.19"), Advice{Level: "major"})
}

func TestByRule_NextcloudSkippedMajorNamesTheStop(t *testing.T) {
	step := ruleStep("one major at a time/1", WhenFirst, false,
		"Go to the newest 29 release first and let its upgrade finish.", "")
	for _, image := range []string{"nextcloud", "linuxserver/nextcloud"} {
		wantAdvice(t, update(image, "28.0.14", "30.0.4"),
			skipped("Nextcloud upgrades one major at a time: 28 → 29 → 30.", "29", step))
	}
}

func TestByRule_NextcloudNextMajorHasNoRule(t *testing.T) {
	wantAdvice(t, update("nextcloud", "29.0.9", "30.0.4"), Advice{Level: "major"})
}

func TestByRule_UnknownImageHasLevelOnly(t *testing.T) {
	wantAdvice(t, update("ghcr.io/acme/wiki", "1.9.0", "3.0.0"), Advice{Level: "major"})
	wantAdvice(t, update("bitnami/postgresql", "16.6.0", "17.2.0"), Advice{Level: "major"})
}

func TestByRule_Downgrade(t *testing.T) {
	wantAdvice(t, update("postgres", "17.2", "16.6"), Advice{
		Level: "major", Rule: "downgrade",
		Line: "This is a downgrade: 16.6 is older than 17.2. Most software cannot open data written by a newer version.",
	})
	if got := ByRule(update("ghcr.io/acme/wiki", "2.10.0", "2.2.0")); got.Rule != "downgrade" {
		t.Errorf("Rule = %q, want downgrade", got.Rule)
	}
}

func TestByRule_RebuiltHasNoNotes(t *testing.T) {
	for _, tag := range []string{"16.6", "latest", ""} {
		wantAdvice(t, update("postgres", tag, tag), Advice{
			Level: "digest", Rule: "rebuilt",
			Line: "Same version, new image. A rebuild has no release notes.",
		})
	}
}

func TestByRule_UnparseableTagHasNoRule(t *testing.T) {
	cases := []struct{ image, running, target, level string }{
		{"postgres", "latest", "17.2", "unclassifiable"},
		{"postgres", "16.6", "latest", "unclassifiable"},
		{"postgres", "", "17.2", "unclassifiable"},
		{"postgres", "alpine3.20", "17.2", "unclassifiable"},
		{"nextcloud", "stable", "30.0.4", "unclassifiable"},
		{"nextcloud", "28", "20240101", "major"}, // a date is no version
	}
	for _, c := range cases {
		wantAdvice(t, update(c.image, c.running, c.target), Advice{Level: c.level})
	}
}

func TestByRule_RegistryPrefixIsIgnored(t *testing.T) {
	for _, image := range []string{
		"docker.io/library/postgres", "library/postgres", "localhost/postgres", "registry:5000/postgres",
	} {
		wantAdvice(t, update(image, "16.6", "17.2"), postgresMajor(false))
	}
}

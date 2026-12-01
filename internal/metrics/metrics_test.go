package metrics_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	_ "github.com/polandy/skipper-cd/internal/metrics"
)

// metricsDoc's table is the contract dashboards and alerts are built against.
const metricsDoc = "../../docs/user/metrics.md"

// declaredNames parses metrics.go: a *Vec with no observed labels exports nothing, so gathering would miss it.
func declaredNames(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "metrics.go", nil, 0)
	if err != nil {
		t.Fatalf("parse metrics.go: %v", err)
	}
	var names []string
	ast.Inspect(f, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		if key, ok := kv.Key.(*ast.Ident); !ok || key.Name != "Name" {
			return true
		}
		lit, ok := kv.Value.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		name, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("unquote %s: %v", lit.Value, err)
		}
		names = append(names, name)
		return true
	})
	if len(names) == 0 {
		t.Fatal("found no metric names in metrics.go — the Opts shape must have changed")
	}
	sort.Strings(names)
	return names
}

// documentedNames returns the metric names listed in the reference table.
func documentedNames(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(metricsDoc)
	if err != nil {
		t.Fatalf("read %s: %v", metricsDoc, err)
	}
	// Anchor on the row start: prose mentions names inside queries too.
	row := regexp.MustCompile("(?m)^\\| `(skipper_[a-z0-9_]+)`")
	var names []string
	for _, m := range row.FindAllStringSubmatch(string(data), -1) {
		names = append(names, m[1])
	}
	if len(names) == 0 {
		t.Fatalf("found no metric rows in %s — the table format must have changed", metricsDoc)
	}
	sort.Strings(names)
	return names
}

func TestEveryMetricIsDocumented(t *testing.T) {
	declared := declaredNames(t)
	documented := documentedNames(t)

	inDoc := make(map[string]bool, len(documented))
	for _, n := range documented {
		inDoc[n] = true
	}
	for _, n := range declared {
		if !inDoc[n] {
			t.Errorf("metric %q is registered but missing from %s — a dashboard cannot be built against an undocumented metric", n, metricsDoc)
		}
	}
}

func TestNoDocumentedMetricHasBeenRemoved(t *testing.T) {
	declared := declaredNames(t)
	documented := documentedNames(t)

	registered := make(map[string]bool, len(declared))
	for _, n := range declared {
		registered[n] = true
	}
	for _, n := range documented {
		if !registered[n] {
			t.Errorf("%s documents %q but nothing registers it — a renamed metric silently breaks every dashboard querying the old name", metricsDoc, n)
		}
	}
}

func TestMetricNamesFollowTheSkipperPrefix(t *testing.T) {
	for _, n := range declaredNames(t) {
		if !strings.HasPrefix(n, "skipper_") {
			t.Errorf("metric %q does not carry the skipper_ prefix", n)
		}
	}
}

func TestDefaultRegistryGathers(t *testing.T) {
	// promauto panics on a duplicate name at import; gathering proves the collectors scrape.
	got, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather from the default registry: %v", err)
	}

	// *Vec families stay absent until observed, so only the plain ones are asserted.
	var skipper int
	for _, mf := range got {
		if strings.HasPrefix(mf.GetName(), "skipper_") {
			skipper++
		}
	}
	if skipper == 0 {
		t.Error("no skipper_ metric families gathered — registration did not take effect")
	}
}

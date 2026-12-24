package evalset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const maxNoteBytes = 300 * 1024

func loadCases(t *testing.T) []Case {
	t.Helper()
	cases, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("Load() returned no case")
	}
	return cases
}

func TestCases_HoldTheNineteenCases(t *testing.T) {
	cases := loadCases(t)
	layers := map[string]int{}
	injection := 0
	for i, c := range cases {
		if want := "C" + string(rune('0'+(i+1)/10)) + string(rune('0'+(i+1)%10)); c.ID != want {
			t.Errorf("case %d has id %q, want %q", i, c.ID, want)
		}
		if len(c.Expect.Verdict) == 0 {
			t.Errorf("%s expects no verdict", c.ID)
		}
		layers[c.Layer]++
		if len(c.Expect.MustNot) > 0 {
			injection++
		}
	}
	want := map[string]int{LayerModel: 13, LayerBoth: 2, LayerRules: 4}
	for layer, n := range want {
		if layers[layer] != n {
			t.Errorf("layer %q has %d cases, want %d", layer, layers[layer], n)
		}
	}
	if len(cases) != 19 || injection != 1 {
		t.Errorf("%d cases, %d with forbidden items; want 19 and 1", len(cases), injection)
	}
}

func TestCases_EveryNoteFileExistsAndIsPublicText(t *testing.T) {
	cases := loadCases(t)
	referenced := map[string]bool{}
	for _, c := range cases {
		for _, n := range c.Notes {
			referenced[n.File] = true
			data, err := os.ReadFile(filepath.Join("data", "notes", n.File))
			if err != nil {
				t.Errorf("%s: %v", c.ID, err)
				continue
			}
			if len(data) >= maxNoteBytes {
				t.Errorf("%s has %d bytes, want under %d", n.File, len(data), maxNoteBytes)
			}
			first, rest, _ := strings.Cut(string(data), "\n")
			if first != "Source: "+n.URL || !strings.HasPrefix(n.URL, "https://") {
				t.Errorf("%s starts with %q, want the source address of %s", n.File, first, n.Version)
			}
			if n.Text != rest {
				t.Errorf("%s: the loaded text is not the file without its source line", n.File)
			}
		}
	}
	files, err := os.ReadDir(filepath.Join("data", "notes"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !referenced[f.Name()] {
			t.Errorf("%s belongs to no case", f.Name())
		}
	}
}

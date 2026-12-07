package pdiggeroutdoors_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/goldens"
)

func TestTheFixturesAreTheOnesListed(t *testing.T) {
	type file struct {
		Bytes  int
		SHA256 string
	}
	listed := load[struct{ Files map[string]file }](t, "MANIFEST.json").Files
	there := map[string]file{}
	err := filepath.WalkDir("fixtures", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		sum := sha256.Sum256(b)
		there[strings.TrimPrefix(filepath.ToSlash(path), "fixtures/")] = file{len(b), hex.EncodeToString(sum[:])}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	delete(there, "MANIFEST.json")
	same(t, "files", there, listed)
}

// recordings are the names of all recordings.
func recordings(t testing.TB) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join("fixtures", "recordings"))
	if err != nil || len(entries) == 0 {
		t.Fatal("no recordings", err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestRecordings(t *testing.T) {
	for _, name := range recordings(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			folder := "golden/" + strings.TrimSuffix(strings.TrimSuffix(name, ".gz"), ".ndjson")
			files, err := goldens.Of(ctx, filepath.Join("fixtures", "recordings", name))
			var made []string
			for _, f := range must(t, files, err) {
				made = append(made, f.Name)
				want := readFile(t, folder+"/"+f.Name)
				if strings.HasSuffix(f.Name, ".json") {
					var wanted any
					if err := json.Unmarshal(want, &wanted); err != nil {
						t.Fatal(err)
					}
					same(t, f.Name, json.RawMessage(f.Text), wanted)
				} else if f.Text != string(want) {
					got := lines(f.Text)
					for i, line := range lines(string(want)) {
						if i >= len(got) || got[i] != line {
							t.Errorf("%s, line %d:\n got %q\nwant %q", f.Name, i+1, got[min(i, len(got)-1)], line)
							break
						}
					}
				}
			}
			entries, err := os.ReadDir(filepath.Join("fixtures", filepath.FromSlash(folder)))
			var wanted []string
			for _, e := range must(t, entries, err) {
				wanted = append(wanted, e.Name())
			}
			slices.Sort(made)
			if !slices.Equal(made, wanted) {
				t.Errorf("made %v, there are %v", made, wanted)
			}
		})
	}
}

func TestThePageThatComparesTheLanguages(t *testing.T) {
	var want strings.Builder
	for _, name := range []string{"yard", "messages", "versions", "reports", "follow", "events", "now", "counts",
		"alignment", "summary"} {
		want.WriteString("== " + name + ".txt\n" + string(readFile(t, "golden/yard-synthetic/"+name+".txt")))
	}
	page, err := goldens.Page(ctx, yard)
	equal(t, "page", must(t, page, err), want.String())
	_, err = goldens.Page(ctx, filepath.Join("fixtures", "damaged", "text.txt"))
	fails(t, err, outdoors.CodeDecode)
}

func TestDamagedFiles(t *testing.T) {
	for name, want := range load[map[string]any](t, "vectors/recordings.json") {
		if wanted, ok := want.(map[string]any); ok && wanted["raw"] != nil { // messages as JSON texts: compared as
			parsed := []any{} // what they say, not byte for byte
			for _, text := range wanted["raw"].([]any) {
				var v any
				if err := json.Unmarshal([]byte(text.(string)), &v); err != nil {
					t.Fatal(err)
				}
				parsed = append(parsed, v)
			}
			wanted["raw"] = parsed
		}
		t.Run(name, func(t *testing.T) { same(t, name, whatIsRead(t, name), want) })
	}
}

// whatIsRead is what reading a file gives, as plain data.
func whatIsRead(t *testing.T, name string) any {
	path := filepath.Join("fixtures", filepath.FromSlash(name))
	r, err := outdoors.ReadRecording(ctx, path, nil)
	if err != nil {
		if e := outdoors.AsError(err); e != nil {
			return map[string]any{"error": e.Code, "text": strings.Replace(e.Error(), path, "{path}", 1)}
		}
		t.Fatal(err)
	}
	var header any
	if h := r.Header; h != nil {
		ids := func(n int, id func(int) string) []string {
			out := make([]string, n)
			for i := range out {
				out[i] = id(i)
			}
			return out
		}
		its := map[string]any{
			"unit_id":    h.UnitID,
			"boot":       h.Boot,
			"time":       nil,
			"kinds":      append([]string{}, h.Kinds...),
			"places":     ids(len(h.Places), func(i int) string { return h.Places[i].ID }),
			"streams":    ids(len(h.Streams), func(i int) string { return h.Streams[i].ID }),
			"alignments": ids(len(h.Alignments), func(i int) string { return h.Alignments[i].Place }),
		}
		if h.Time != nil {
			its["time"] = h.Time.Format("2006-01-02T15:04:05.000Z")
		}
		header = its
	}
	kinds, numbers, said := []string{}, []*int64{}, []string{}
	for _, m := range r.Messages[:min(12, len(r.Messages))] {
		kinds, numbers, said = append(kinds, m.Kind()), append(numbers, m.ID()), append(said, m.Describe())
	}
	out := map[string]any{"header": header, "messages": len(r.Messages), "skipped": r.Skipped, "kinds": kinds,
		"ids": numbers, "texts": said}
	if strings.HasSuffix(name, "huge-numbers.ndjson") {
		var raw []any
		for _, m := range r.Messages[:min(2, len(r.Messages))] {
			raw = append(raw, m.ToMap())
		}
		out["raw"] = raw
	}
	return out
}

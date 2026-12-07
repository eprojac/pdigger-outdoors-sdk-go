// Package pages_test checks the documents: that the Go files made of them are current (the packages below run them), and
// that links, commands and lines are as they should be.
//
//	UPDATE_DOCS=1 go test ./pages        makes the Go files of the pages
//	UPDATE_DOCS=1 go test ./pages/...    writes what they print into the pages
package pages_test

import (
	"bytes"
	"go/format"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
)

func TestTheCodeOfThePagesIsCurrent(t *testing.T) {
	for _, page := range pages.All {
		files, err := pages.Files(page, string(extest.Read(t, page.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if pages.Update() {
			write(t, page.Package, files)
		}
		entries, err := os.ReadDir(page.Package)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			there, err := os.ReadFile(filepath.Join(page.Package, e.Name()))
			if err != nil || string(there) != files[e.Name()] {
				t.Errorf("%s/%s is not what %s says (UPDATE_DOCS=1 go test ./pages) %v", page.Package, e.Name(), page.Path, err)
			}
			delete(files, e.Name())
		}
		for name := range files {
			t.Errorf("%s/%s is missing (UPDATE_DOCS=1 go test ./pages)", page.Package, name)
		}
	}
}

func write(t *testing.T, folder string, files map[string]string) {
	t.Helper()
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEveryTutorialIsAPage(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(extest.Root(), "docs", "tutorials"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"README.md"}
	for _, e := range entries {
		want = append(want, "docs/tutorials/"+e.Name())
	}
	var got []string
	for _, page := range pages.All {
		got = append(got, page.Path)
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// commands are what the pages ask to type.
var commands = []string{
	"go get github.com/eprojac/pdigger-outdoors-sdk-go@v0.1.0",
	"export PDIGGER_OUTDOORS_URL=http://outdoors-orin.local:8130",
}

func TestBlocks(t *testing.T) {
	seen := map[string]bool{}
	for _, page := range pages.All {
		for _, b := range pages.Blocks(string(extest.Read(t, page.Path))) {
			switch b.Kind {
			case "go":
				formatted, err := format.Source([]byte(b.Code))
				if err != nil || !bytes.Equal(formatted, []byte(b.Code)) {
					t.Errorf("%s: gofmt changes this code (%v):\n%s", page.Path, err, b.Code)
				}
			case "sh":
				for _, line := range strings.Split(strings.TrimSpace(b.Code), "\n") {
					seen[line] = true
				}
			case "text":
			default:
				t.Errorf("%s: a block of %q", page.Path, b.Kind)
			}
		}
	}
	want := map[string]bool{}
	for _, c := range commands {
		want[c] = true
	}
	if !maps.Equal(seen, want) {
		t.Errorf("commands: got %v, want %v", seen, want)
	}
}

func documents() []string {
	out := []string{"CHANGELOG.md", "CONTRIBUTING.md", "TESTING.md", "examples/README.md", "spec/SDK-DESIGN.md"}
	for _, page := range pages.All {
		out = append(out, page.Path)
	}
	return out
}

func TestLinks(t *testing.T) {
	code, link := regexp.MustCompile("(?s)```.*?```|`[^`\n]*`"), regexp.MustCompile(`\]\(([^)#]+)(?:#[^)]*)?\)`)
	links := 0
	for _, name := range documents() {
		for _, m := range link.FindAllSubmatch(code.ReplaceAll(extest.Read(t, name), nil), -1) {
			target := string(m[1])
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
				continue
			}
			links++
			if _, err := os.Stat(filepath.Join(extest.Root(), filepath.Dir(name), target)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if links < 20 {
		t.Errorf("only %d links", links)
	}
}

func TestLinesAreNotTooLong(t *testing.T) {
	for _, name := range documents() {
		within := false
		for number, line := range strings.Split(string(extest.Read(t, name)), "\n") {
			fence := strings.HasPrefix(line, "```")
			within = within != fence
			fine := within || fence || strings.HasPrefix(line, "|") || strings.HasPrefix(line, "#") ||
				strings.Contains(line, "http")
			if !fine && len([]rune(line)) > 128 {
				t.Errorf("%s:%d is longer than 128 characters", name, number+1)
			}
		}
	}
}

func TestEveryExampleIsInTheList(t *testing.T) {
	entries, err := os.ReadDir("..")
	if err != nil {
		t.Fatal(err)
	}
	list := string(extest.Read(t, "examples/README.md"))
	for _, e := range entries {
		if e.IsDir() && e.Name() != "internal" && e.Name() != "pages" && !strings.Contains(list, "]("+e.Name()+"/") {
			t.Errorf("examples/README.md does not name %s", e.Name())
		}
	}
}

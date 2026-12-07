// Package pages turns the Go code of a page (the README, a tutorial) into Go files, runs them against the fake unit, and
// compares what they print with what the page says. The pages come first: nobody edits the Go files.
package pages

import (
	"fmt"
	"go/format"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// Page is a page, and the package that is made of it.
type Page struct{ Path, Package string }

// All are the pages.
var All = []Page{
	{"README.md", "readme"},
	{"docs/tutorials/00-start-here.md", "starthere"},
	{"docs/tutorials/01-simple-mode.md", "simplemode"},
	{"docs/tutorials/02-advanced-mode.md", "advancedmode"},
	{"docs/tutorials/03-live-and-history.md", "liveandhistory"},
	{"docs/tutorials/04-several-cameras.md", "severalcameras"},
}

// Update says whether the pages and the Go files are written, not checked.
func Update() bool { return os.Getenv("UPDATE_DOCS") != "" }

// Block is a piece of code of a page.
type Block struct {
	// Kind is go, sh or text.
	Kind string
	Code string
	// Stored is how many messages the unit has before this runs; the others come live. Below 0 it has all.
	Stored int
	// Said is what it prints.
	Said string
}

// A line above a block can say how many messages are stored: <!-- stored=50 -->. What a block prints is the text block
// below it.
var block = regexp.MustCompile("(?s)(?:<!-- stored=(\\d+) -->\n)?```(\\w+)\n(.*?)```\n(?:\n```text\n(.*?)```\n)?")

// Blocks are the blocks of a page.
func Blocks(text string) []Block {
	var out []Block
	for _, m := range block.FindAllStringSubmatch(text, -1) {
		stored := -1
		if m[1] != "" {
			stored, _ = strconv.Atoi(m[1])
		}
		out = append(out, Block{Kind: m[2], Code: m[3], Stored: stored, Said: m[4]})
	}
	return out
}

func goBlocks(text string) []Block {
	var out []Block
	for _, b := range Blocks(text) {
		if b.Kind == "go" {
			out = append(out, b)
		}
	}
	return out
}

// imports are the packages that the code of a page may use, by their names.
var imports = map[string]string{
	"context": "context", "errors": "errors", "fmt": "fmt", "json": "encoding/json", "log": "log", "os": "os",
	"strings": "strings", "sync": "sync", "testing": "testing", "time": "time",
	"pages":        "github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages",
	"outdoorstest": "github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest",
}

// given is what the code of a page may use without making it: what it made in a page before.
var given = []struct{ name, code string }{
	{"ctx", "ctx := context.Background()\n"},
	{"yard", "yard := must(pdiggeroutdoors.NewYard(\"\", nil))\ndefer yard.Close()\n"},
	{"unit", "unit := must(pdiggeroutdoors.NewClient(\"\", nil))\ndefer unit.Close()\n"},
}

const must = `
func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
`

// Files are the Go files of a page, by name. A block is a whole program (a file of its own), declarations, or statements
// that run one after the other, as if they were one program.
func Files(page Page, text string) (map[string]string, error) {
	files := map[string]string{}
	head := "// Code generated from " + page.Path + ". DO NOT EDIT.\n\npackage " + page.Package + "\n"
	var statements, declarations, all string
	for i, b := range goBlocks(text) {
		all += b.Code
		statements += fmt.Sprintf("step(%d)\n", i)
		if code, ok := strings.CutPrefix(b.Code, "package main\n"); ok {
			name := fmt.Sprintf("main%d()", i)
			files[fmt.Sprintf("block%d_test.go", i)] = head + strings.Replace(code, "func main()", "func "+name, 1)
			statements += name + "\n"
		} else if strings.HasPrefix(b.Code, "func ") {
			declarations += "\n" + b.Code
		} else {
			statements += b.Code
		}
	}
	first := ""
	for _, g := range given {
		if uses(statements, g.name) && !regexp.MustCompile(`(?m)^`+g.name+`(, \w+)? :=`).MatchString(statements) {
			first += g.code
		}
	}
	body := "\nfunc TestPage(t *testing.T) { pages.Run(t, \"" + page.Path + "\", page) }\n" +
		"\nfunc page(step func(int)) {\n" + first + statements + "}\n" + declarations
	if uses(body, "must") && !strings.Contains(all, "func must[") {
		body += must
	}
	files["page_test.go"] = head + "\nimport (\n" + importsOf(body) + ")\n" + body
	for name, code := range files {
		formatted, err := format.Source([]byte(code))
		if err != nil {
			return nil, fmt.Errorf("%s: %w\n%s", page.Path, err, code)
		}
		files[name] = string(formatted)
	}
	return files, nil
}

// uses says whether code uses a name, outside its texts.
func uses(code, name string) bool {
	return regexp.MustCompile(`\b` + name + `\b`).MatchString(quoted.ReplaceAllString(code, `""`))
}

var quoted = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`)

// importsOf are the imports of some code: those of the standard library, then the others.
func importsOf(code string) string {
	var standard, others []string
	for name, path := range imports {
		if !regexp.MustCompile(`\b` + name + `\.`).MatchString(code) {
			continue
		}
		if line := fmt.Sprintf("%q\n", path); strings.Contains(path, ".com/") {
			others = append(others, line)
		} else {
			standard = append(standard, line)
		}
	}
	slices.Sort(standard)
	slices.Sort(others)
	others = slices.Insert(others, 0, "pdiggeroutdoors \"github.com/eprojac/pdigger-outdoors-sdk-go\"\n")
	return strings.Join(standard, "") + "\n" + strings.Join(others, "")
}

// current is the fake unit of the block that runs now.
type current struct {
	fake atomic.Pointer[outdoorstest.FakeUnit]
}

func (c *current) RoundTrip(r *http.Request) (*http.Response, error) {
	return c.fake.Load().RoundTrip(r)
}

// Run runs the code of a page. Every block has a unit of its own.
func Run(t *testing.T, path string, page func(step func(block int))) {
	text := string(extest.Read(t, path))
	blocks := goBlocks(text)
	extest.InYard(t)
	var unit current
	extest.Use(t, &unit)
	said := make([]string, len(blocks))
	end := func() {}
	step := func(i int) {
		end()
		frames := 25
		if blocks[i].Stored >= 0 {
			frames = 20
		}
		unit.fake.Store(extest.Unit(t, blocks[i].Stored, frames))
		printed := extest.Capture(t)
		end = func() { said[i] = printed() }
	}
	page(step)
	end()
	if Update() {
		file := filepath.Join(extest.Root(), filepath.FromSlash(path))
		if err := os.WriteFile(file, []byte(updated(text, said)), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	for i, b := range blocks {
		if said[i] != b.Said {
			t.Errorf("%s: this code\n%s\nprints\n%s\nand the page says\n%s", path, b.Code, said[i], b.Said)
		}
	}
}

// updated is a page with what its code prints.
func updated(text string, said []string) string {
	next := 0
	return block.ReplaceAllStringFunc(text, func(whole string) string {
		m := block.FindStringSubmatch(whole)
		if m[2] != "go" {
			return whole
		}
		if at := strings.LastIndex(whole, "\n```text\n"); at >= 0 {
			whole = whole[:at]
		}
		prints := said[next]
		next++
		if prints != "" {
			whole += "\n```text\n" + prints + "```\n"
		}
		return whole
	})
}

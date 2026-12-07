package pdiggeroutdoors_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

var (
	ctx  = context.Background()
	yard = filepath.Join("fixtures", "recordings", "yard-synthetic.ndjson")
)

const visit17 = "weighbridge-V000017"

// TestMain runs the tests as if no unit's address were set.
func TestMain(m *testing.M) {
	os.Unsetenv(outdoors.EnvURL)
	os.Exit(m.Run())
}

// readFile reads a file of the fixtures.
func readFile(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("fixtures", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// load reads a JSON file of the fixtures.
func load[T any](t testing.TB, name string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(readFile(t, name), &v); err != nil {
		t.Fatalf("%s: %s", name, err)
	}
	return v
}

// asJSON is a value as JSON has it, so that values can be compared.
func asJSON(t testing.TB, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// same compares two values as JSON has them.
func same(t testing.TB, what string, got, want any) {
	t.Helper()
	if g, w := asJSON(t, got), asJSON(t, want); !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n got %s\nwant %s", what, short(g), short(w))
	}
}

// short is a value as text, not too long.
func short(v any) string {
	b, _ := json.Marshal(v)
	if len(b) > 3000 {
		return string(b[:3000]) + " ..."
	}
	return string(b)
}

// equal compares two values.
func equal[T comparable](t testing.TB, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

// must gives what must work.
func must[T any](t testing.TB, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// fails checks that a call failed with a code, and gives the error.
func fails(t testing.TB, err error, code outdoors.ErrorCode) *outdoors.Error {
	t.Helper()
	e := outdoors.AsError(err)
	if e == nil {
		t.Fatalf("expected a %s error, got %v", code, err)
	}
	if e.Code != code {
		t.Fatalf("expected a %s error, got %s", code, e)
	}
	return e
}

// yardUnit is a fake unit that knows the synthetic recording of a yard.
func yardUnit(t testing.TB, o *outdoorstest.Options) *outdoorstest.FakeUnit {
	t.Helper()
	fake, err := outdoorstest.Open(yard, o)
	return must(t, fake, err)
}

// yardOf is a yard on a fake unit.
func yardOf(t testing.TB, fake *outdoorstest.FakeUnit) *outdoors.Yard {
	t.Helper()
	y, err := outdoors.NewYard("http://fake", fake.Options())
	must(t, y, err)
	t.Cleanup(y.Close)
	return y
}

// clientOf is a client on a fake unit.
func clientOf(t testing.TB, fake *outdoorstest.FakeUnit) *outdoors.OutdoorsClient {
	t.Helper()
	c, err := outdoors.NewClient("http://fake", fake.Options())
	must(t, c, err)
	t.Cleanup(c.Close)
	return c
}

// camFrames are the frames of cam-a.
func camFrames(t testing.TB) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(readFile(t, "frames/cam-a.ndjson")), []byte("\n")) {
		var f map[string]any
		if err := json.Unmarshal(line, &f); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// lines are the lines of a text.
func lines(text string) []string { return strings.Split(text, "\n") }

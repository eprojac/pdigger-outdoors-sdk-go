package pdiggeroutdoors

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// What the tests inside the package share (those that use the fake unit are outside of it: helpers_test.go).

// loadInner reads a JSON file of the fixtures.
func loadInner[T any](t testing.TB, name string) T {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("fixtures", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: %s", name, err)
	}
	return v
}

// asData is a value as JSON has it.
func asData(t testing.TB, v any) any {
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

// sameData compares two values as JSON has them.
func sameData(t testing.TB, what any, got, want any) {
	t.Helper()
	if g, w := asData(t, got), asData(t, want); !reflect.DeepEqual(g, w) {
		said, _ := json.Marshal(g)
		wanted, _ := json.Marshal(w)
		t.Errorf("%v:\n got %s\nwant %s", what, said, wanted)
	}
}

// is compares two values.
func is[T comparable](t testing.TB, what any, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%v:\n got %#v\nwant %#v", what, got, want)
	}
}

// object reads a JSON object as the SDK does.
func object(t testing.TB, text string) map[string]any {
	t.Helper()
	data, err := parseJSON(text)
	if err != nil {
		t.Fatal(err)
	}
	return data.(map[string]any)
}

// failed is an error as the vectors write it.
func failed(err error) any {
	e := AsError(err)
	var field any
	if e.Field != "" {
		field = e.Field
	}
	return map[string]any{"error": e.Code, "field": field}
}

// Package extest runs the examples, and the code of the documents, against the SDK's fake unit, for their tests.
package extest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/defaults"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// Root is the folder of the SDK.
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// Read is a file of the SDK.
func Read(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Root(), filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// InYard makes the test run in an empty folder with the file yard.ndjson.
func InYard(t testing.TB) {
	t.Helper()
	recording := Read(t, "fixtures/recordings/yard-synthetic.ndjson")
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := os.Chdir(folder); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(before); err != nil {
			t.Error(err)
		}
	})
	if err := os.WriteFile("yard.ndjson", recording, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Unit is a fake unit that knows the yard of the fixtures. The first so many of its messages are stored, the others come
// live; below 0 all are stored. Of the frames of cam-a the first so many are stored.
func Unit(t testing.TB, stored, frames int) *outdoorstest.FakeUnit {
	t.Helper()
	o := &outdoorstest.Options{Frames: map[string][]map[string]any{"cam-a": nil}, StoredFrames: &frames}
	if stored >= 0 {
		o.Stored = &stored
	}
	for _, line := range bytes.Split(bytes.TrimSpace(Read(t, "fixtures/frames/cam-a.ndjson")), []byte("\n")) {
		var frame map[string]any
		if err := json.Unmarshal(line, &frame); err != nil {
			t.Fatal(err)
		}
		o.Frames["cam-a"] = append(o.Frames["cam-a"], frame)
	}
	fake, err := outdoorstest.Open(filepath.Join(Root(), "fixtures", "recordings", "yard-synthetic.ndjson"), o)
	if err != nil {
		t.Fatal(err)
	}
	return fake
}

// Use makes every Yard, client and Replay use a transport until the test ends; Stop ends their loops.
func Use(t testing.TB, transport http.RoundTripper) {
	t.Helper()
	t.Setenv(pdiggeroutdoors.EnvURL, "")
	before := defaults.Use(&defaults.Set{Transport: transport, Sleep: new(outdoorstest.FakeTime).Sleep, Seed: 1})
	t.Cleanup(func() { defaults.Use(before) })
}

// Run runs a program and gives what it printed. Its loop may end because the fake unit has nothing left to send.
func Run(t testing.TB, program func() error) string {
	t.Helper()
	said, err := Output(t, program)
	if err != nil && !errors.Is(err, outdoorstest.ErrExhausted) {
		t.Fatal(err)
	}
	return said
}

// Output is what a program prints, and its error.
func Output(t testing.TB, program func() error) (string, error) {
	t.Helper()
	end := Capture(t)
	err := program()
	return end(), err
}

// Capture keeps what is printed from now on, until the function that it gives is called.
func Capture(t testing.TB) (end func() string) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	before := os.Stdout
	os.Stdout = file
	return func() string {
		os.Stdout = before
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		file.Close()
		return string(b)
	}
}

// Says checks that a text has some words.
func Says(t testing.TB, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(text, w) {
			t.Errorf("it does not say %q:\n%s", w, text)
		}
	}
}

// Transport is a transport made of a function.
type Transport func(*http.Request) (*http.Response, error)

// RoundTrip answers a request.
func (f Transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Quiet is a fake unit whose live streams stay open, without a word, when it has nothing left to send.
func Quiet(fake *outdoorstest.FakeUnit) Transport {
	return func(r *http.Request) (*http.Response, error) {
		reply, err := fake.RoundTrip(r)
		if err == nil && strings.HasSuffix(r.URL.Path, "/live") {
			reply.Body = &quiet{reply.Body, r}
		}
		return reply, err
	}
}

type quiet struct {
	io.ReadCloser
	request *http.Request
}

func (q *quiet) Read(p []byte) (int, error) {
	n, err := q.ReadCloser.Read(p)
	if n == 0 && errors.Is(err, outdoorstest.ErrExhausted) {
		<-q.request.Context().Done()
		err = q.request.Context().Err()
	}
	return n, err
}

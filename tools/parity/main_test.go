package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtures = "../../fixtures/"

func said(args ...string) (status int, out, problems string) {
	var o, p strings.Builder
	status = run(args, &o, &p)
	return status, o.String(), p.String()
}

// golden is what a recording of the fixtures says.
func golden(t *testing.T, name string) string {
	t.Helper()
	var out strings.Builder
	for _, file := range []string{"yard", "messages", "versions", "reports", "follow", "events", "now", "counts",
		"alignment", "summary"} {
		b, err := os.ReadFile(filepath.Join(fixtures, "golden", name, file+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		out.WriteString("== " + file + ".txt\n" + string(b))
	}
	return out.String()
}

func TestRecordings(t *testing.T) {
	recordings, err := os.ReadDir(fixtures + "recordings")
	if err != nil || len(recordings) < 4 {
		t.Fatal(recordings, err)
	}
	for _, r := range recordings {
		status, out, problems := said("describe", fixtures+"recordings/"+r.Name())
		name := strings.TrimSuffix(strings.TrimSuffix(r.Name(), ".gz"), ".ndjson")
		if status != 0 || out != golden(t, name) || problems != "" {
			t.Errorf("%s: %d %s\n%s", r.Name(), status, problems, out)
		}
	}
}

func TestWhatCannotBeRead(t *testing.T) {
	status, out, problems := said("describe", fixtures+"damaged/text.txt")
	if status != 1 || out != "error decode\n" || problems != "" {
		t.Error(status, out, problems)
	}
	status, out, problems = said("describe", "none.ndjson")
	if status != 1 || out != "" || !strings.Contains(problems, "none.ndjson") {
		t.Error(status, out, problems)
	}
}

func TestWrongUse(t *testing.T) {
	for _, args := range [][]string{nil, {"describe"}, {"describe", "a", "b"}, {"print", "a"}} {
		status, out, problems := said(args...)
		if status != 2 || out != "" || problems != "usage: parity describe <recording>\n" {
			t.Error(args, status, out, problems)
		}
	}
}

type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestNowhereToWrite(t *testing.T) {
	var problems strings.Builder
	status := run([]string{"describe", fixtures + "recordings/yard-synthetic.ndjson"}, full{}, &problems)
	if status != 1 || problems.String() != "no space left\n" {
		t.Error(status, problems.String())
	}
}

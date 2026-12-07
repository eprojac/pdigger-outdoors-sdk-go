package goldens_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/goldens"
)

// The golden files themselves are compared in the tests of the package; here is what no fixture has. What is wanted is
// what the Python SDK's tools/parity.py prints.

const header = `{"schema": "om3-record-1", "places": [{"id": "gate"}]}`

func visit(id, start, end string) string {
	return `{"id": 1, "time": "` + start + `", "kind": "visit", "data": {"change": "closed", "visit": {"id": "` + id +
		`", "state": "closed", "start": "` + start + `", "end": "` + end + `", "place": "gate", "type": "car"}}}`
}

// page is the page of a recording with these lines.
func page(t *testing.T, ctx context.Context, lines ...string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.ndjson")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	return goldens.Page(ctx, path)
}

func check(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestARecordingWithNothing(t *testing.T) {
	got, err := page(t, context.Background(), `{"schema": "om3-record-1"}`)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "page", got, `== yard.txt
recording: 0 places, 0 streams, 0 messages, 0 visits
nothing
nothing
skipped lines: 0
== messages.txt
== versions.txt
== reports.txt
no visits
== follow.txt
no visits
== events.txt
nothing
== now.txt
no places
== counts.txt
all places, vehicle, hour: no_data
all places, vehicle, day: no_data
all places, person, hour: no_data
all places, person, day: no_data
all places, all, hour: no_data
all places, all, day: no_data
== alignment.txt
no places
== summary.txt
vehicle
no visits
person
no visits
all
no visits
`)
}

// part is a golden file of a page.
func part(t *testing.T, page, name string) string {
	t.Helper()
	_, text, ok := strings.Cut(page, "== "+name+"\n")
	if !ok {
		t.Fatal("no " + name)
	}
	text, _, _ = strings.Cut(text, "== ")
	return text
}

func TestPlacesWithoutData(t *testing.T) {
	got, err := page(t, context.Background(), header)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "now", part(t, got, "now.txt"), "gate: no_data\n")
	check(t, "alignment", part(t, got, "alignment.txt"), "gate: no_data\n")
	check(t, "counts", part(t, got, "counts.txt"), `all places, vehicle, hour: no_data
all places, vehicle, day: no_data
all places, person, hour: no_data
all places, person, day: no_data
all places, all, hour: no_data
all places, all, day: no_data
gate, vehicle, hour: no_data
gate, vehicle, day: no_data
gate, person, hour: no_data
gate, person, day: no_data
gate, all, hour: no_data
gate, all, day: no_data
`)
}

func TestMoreThanAYear(t *testing.T) {
	got, err := page(t, context.Background(), header, visit("v1", "2026-12-03T05:00:00Z", "2026-12-03T05:01:00Z"),
		visit("v2", "2027-12-03T05:00:00Z", "2027-12-03T05:01:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	_, gate, _ := strings.Cut(part(t, got, "counts.txt"), "\ngate, all, ")
	check(t, "counts", gate, `hour: invalid_param
gate, vehicles and people, 2026-12-03 05:00:00Z to 2027-12-03 05:01:00Z: 2 came, 2 left, stay 1 min on average, 1 min at most
  types: 2 cars
  2026-12-03 05:00:00Z to 2026-12-04 00:00:00Z: 1 came, 1 left
  2027-12-03 00:00:00Z to 05:01:00Z: 1 came, 1 left
`)
}

func TestWhatARecordingRefuses(t *testing.T) {
	_, err := page(t, context.Background(), header, visit("v1", "9999-12-31T23:59:00Z", "9999-12-31T23:59:59.999Z"))
	if e := outdoors.AsError(err); e == nil || e.Code != outdoors.CodeInvalidParam {
		t.Error(err)
	}
	_, err = page(t, context.Background(), "no recording")
	if e := outdoors.AsError(err); e == nil || e.Code != outdoors.CodeDecode {
		t.Error(err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = page(t, ended, header, visit("v1", "2026-12-03T05:00:00Z", "2026-12-03T05:01:00Z"))
	if !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

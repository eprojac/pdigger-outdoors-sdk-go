package pdiggeroutdoors_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// recorded are the lines of a recording in a file.
func recorded(t testing.TB, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, data, err)
	if strings.HasSuffix(path, ".gz") {
		zipped, err := gzip.NewReader(bytes.NewReader(data))
		must(t, zipped, err)
		data, err = io.ReadAll(zipped)
		must(t, data, err)
	}
	var out []map[string]any
	for _, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		var o map[string]any
		must(t, 0, json.Unmarshal(line, &o))
		out = append(out, o)
	}
	return out
}

// filesIn are the names of the files in a folder.
func filesIn(t testing.TB, folder string) string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	var out []string
	for _, e := range must(t, entries, err) {
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

// values are what a key has in all lines.
func values(rows []map[string]any, key string) string {
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprint(r[key]))
	}
	return strings.Join(out, " ")
}

// opened is a replay of a recording.
func opened(t testing.TB, path string) *outdoors.Replay {
	t.Helper()
	r, err := outdoors.OpenReplay(ctx, path, nil)
	return must(t, r, err)
}

// sameAnswers checks that two sources say the same.
func sameAnswers(t *testing.T, what string, a, b any, errs ...error) {
	t.Helper()
	for _, err := range errs {
		must(t, 0, err)
	}
	same(t, what, a, b)
}

func TestASavedUnitSaysTheSame(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	folder := t.TempDir()
	path := filepath.Join(folder, "all.ndjson")
	saved, err := y.Save(ctx, path, nil)
	equal(t, "words", must(t, saved, err).Describe(),
		"saved 67 messages to "+path+" (visit 39, event 21, alignment 5, stream 2)")
	same(t, "data", saved.ToMap(), map[string]any{"path": path, "messages": 67,
		"kinds": map[string]int{"visit": 39, "event": 21, "alignment": 5, "stream": 2}})
	equal(t, "files", filesIn(t, folder), "all.ndjson")
	replay := opened(t, path)
	all := &outdoors.VisitsOptions{Kind: "all"}
	here, err1 := replay.Visits(ctx, all)
	there, err2 := y.Visits(ctx, all)
	sameAnswers(t, "visits", here, there, err1, err2)
	events1, err1 := replay.Events(ctx, nil)
	events2, err2 := y.Events(ctx, nil)
	sameAnswers(t, "events", events1.ToMap(), events2.ToMap(), err1, err2)
	places1, err1 := replay.Places(ctx)
	places2, err2 := y.Places(ctx)
	sameAnswers(t, "places", places1.ToMap(), places2.ToMap(), err1, err2)
	counts1, err1 := replay.Counts(ctx, nil)
	counts2, err2 := y.Counts(ctx, nil)
	sameAnswers(t, "counts", counts1.Describe(), counts2.Describe(), err1, err2)
}

func TestAPartOfIt(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	folder := t.TempDir()
	path := filepath.Join(folder, "x.ndjson.gz")
	_, err := y.Stream("cam-a").Save(ctx, path, &outdoors.SaveOptions{Since: "2026-12-03T06:00:00Z",
		Until: "2026-12-03T07:00:00Z", Kinds: []string{"visit"}})
	rows := must(t, recorded(t, path), err)
	header, rows := rows[0], rows[1:]
	ids := func(key, id string) string {
		var out []string
		for _, o := range header[key].([]any) {
			out = append(out, o.(map[string]any)[id].(string))
		}
		return strings.Join(out, " ")
	}
	equal(t, "header", fmt.Sprint(header["place"], header["kinds"]), "weighbridge[visit]")
	equal(t, "places", ids("places", "id"), "weighbridge")
	equal(t, "streams", ids("streams", "id"), "cam-a cam-b cam-c")
	equal(t, "alignments", ids("alignments", "place"), "weighbridge")
	equal(t, "kinds", strings.Trim(values(rows, "kind"), "visit "), "")
	kept, err := opened(t, path).Visits(ctx, &outdoors.VisitsOptions{Kind: "all"})
	equal(t, "visits", len(must(t, kept, err)) > 3, true)
	for _, v := range kept {
		equal(t, v.ID(), *v.Place(), "weighbridge")
	}
	saved, err := y.Save(ctx, filepath.Join(folder, "y.ndjson"), &outdoors.SaveOptions{Day: "2026-10-27",
		Kinds: []string{"event"}})
	equal(t, "no events", must(t, saved, err).Messages, 0)
	saved, err = y.Save(ctx, filepath.Join(folder, "z.ndjson"), &outdoors.SaveOptions{Day: "2026-10-27",
		Kinds: []string{"visit", "event"}})
	same(t, "kinds", must(t, saved, err).Kinds, map[string]int{"visit": 8})
	equal(t, "words", saved.Describe(), "saved 8 messages to "+filepath.Join(folder, "z.ndjson")+" (visit 8)")
}

func TestALineBeginsWithWhatItIs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.ndjson")
	fake := outdoorstest.New(nil)
	fake.Publish("event", outdoorstest.MakeEvent("stopped", outdoorstest.With{"id": "e1", "text": "<&> ä"}))
	_, err := yardOf(t, fake).Save(ctx, path, nil)
	text, err := os.ReadFile(must(t, path, err))
	equal(t, "header", strings.HasPrefix(string(must(t, text, err)),
		`{"schema":"om3-record-1","unit":{"id":"yard-unit","name":"Yard unit"},"boot":"fake-boot-1","time":"`), true)
	equal(t, "line", lines(string(text))[1], `{"id":1,"time":"2026-12-03T05:32:00.000Z","kind":"event","data":`+
		`{"data":{},"gate":null,"id":"e1","kind":"stopped","object":"weighbridge-V000001","place":"weighbridge",`+
		`"stream":null,"text":"<&> ä","time":"2026-12-03T05:32:00.000Z","visit":"weighbridge-V000001","zone":null}}`)
}

func TestWhatIsNotInTheLogIsAdded(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.AddVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"type": "car"}))
	fake.AddVisit(outdoorstest.MakeVisit("weighbridge-V000002", outdoorstest.With{"end": nil}))
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000003", nil))
	fake.Publish("event", outdoorstest.MakeEvent("stopped", outdoorstest.With{"id": "e1"}))
	fake.Fail("getAlignment", outdoorstest.Failure{Status: 404, Code: "no_data"})
	path := filepath.Join(t.TempDir(), "x.ndjson")
	_, err := yardOf(t, fake).Save(ctx, path, nil)
	rows := must(t, recorded(t, path), err)
	same(t, "alignments", rows[0]["alignments"], []any{})
	var said []any
	for _, r := range rows[1:] {
		said = append(said, []any{r["id"], r["kind"], r["data"].(map[string]any)["change"], r["time"]})
	}
	same(t, "lines", said, [][]any{
		{1, "visit", "closed", "2026-12-03T05:34:02.000Z"},
		{2, "event", nil, "2026-12-03T05:34:02.000Z"},
		{nil, "visit", "closed", "2026-12-03T05:34:02.000Z"},
		{nil, "visit", "opened", "2026-12-03T05:31:20.000Z"},
	})
	v, err := opened(t, path).Visits(ctx, nil)
	equal(t, "visits", len(must(t, v, err)), 3)
}

func TestWhatWentOnAfterThatTimeIsSavedAsItIsNow(t *testing.T) {
	visit := func(n, rev int, with outdoorstest.With) map[string]any {
		v := outdoorstest.MakeVisit(fmt.Sprintf("weighbridge-V%06d", n), with)
		v["rev"] = rev
		return v
	}
	open := outdoorstest.With{"end": nil}
	fake := outdoorstest.New(nil)
	for n := 1; n <= 5; n++ {
		fake.Publish("visit", map[string]any{"change": "opened", "visit": visit(n, 1, open)})
	}
	fake.CloseVisit(visit(4, 2, nil))
	fake.AddVisit(visit(1, 3, nil)) // closed since
	// part of another since
	fake.AddVisit(visit(2, 2, outdoorstest.With{"state": "merged", "merged_into": "weighbridge-V000001"}))
	// still here, and now known to be a car
	fake.AddVisit(visit(3, 2, outdoorstest.With{"end": nil, "type": "car"}))
	path := filepath.Join(t.TempDir(), "x.ndjson")
	y := yardOf(t, fake)
	_, err := y.Save(ctx, path, nil)
	var added []string
	for _, r := range must(t, recorded(t, path), err)[1:] {
		if r["id"] == nil {
			data := r["data"].(map[string]any)
			added = append(added, data["change"].(string)+" "+data["visit"].(map[string]any)["id"].(string)[18:])
		}
	}
	same(t, "added", added, []string{"closed 1", "updated 3", "merged 2"})
	replay := opened(t, path)
	for state, want := range map[string]string{"": "closed open closed open", "open": "open open",
		"closed": "closed closed", "merged": "merged"} {
		ask := &outdoors.VisitsOptions{State: state}
		here, err1 := replay.Visits(ctx, ask)
		there, err2 := y.Visits(ctx, ask)
		sameAnswers(t, "visits", here, there, err1, err2)
		var states []string
		for _, v := range here {
			states = append(states, v.State())
		}
		equal(t, state, strings.Join(states, " "), want)
	}
	reports, err := collect(replay.Follow(ctx, nil))
	equal(t, "followed", reportIDs(t, list(t, reports, err)), "weighbridge-V000001 weighbridge-V000004")
}

func TestAVisitThatTurnsOutToHaveEndedBeforeThatTime(t *testing.T) {
	open := outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"start": "2026-12-03T05:00:00Z", "end": nil,
		"duration_s": 590})
	row, err := json.Marshal(map[string]any{"id": 1, "kind": "visit", "time": "2026-12-03T05:10:02Z",
		"data": map[string]any{"change": "updated", "visit": open}})
	r, err := outdoors.DecodeRecording(strings.NewReader(string(must(t, row, err))))
	fake := outdoorstest.New(&outdoorstest.Options{Recording: must(t, r, err)})
	fake.AddVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"start": "2026-12-03T05:00:00Z",
		"end": "2026-12-03T05:09:50Z", "rev": 2}))
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000002", outdoorstest.With{"start": "2026-12-03T05:20:00Z",
		"end": "2026-12-03T05:30:00Z"}))
	y, path := yardOf(t, fake), filepath.Join(t.TempDir(), "x.ndjson")
	_, err = y.Save(ctx, path, &outdoors.SaveOptions{Since: "2026-12-03T05:10:00Z"})
	replay := must(t, opened(t, path), err)
	ask := &outdoors.VisitsOptions{Since: "2026-12-03T05:10:00Z"}
	here, err1 := replay.Visits(ctx, ask)
	there, err2 := y.Visits(ctx, ask)
	sameAnswers(t, "visits", here, there, err1, err2)
	same(t, "visits", ids(here), []string{"weighbridge-V000002"})
	here, err = replay.Visits(ctx, &outdoors.VisitsOptions{State: "open"})
	equal(t, "open ones", len(must(t, here, err)), 0)
	// a visit that the unit does not know any more is no error, any other error is
	fake.Fail("getVisit", outdoorstest.Failure{Status: 404, Code: "not_found"})
	_, err = y.Save(ctx, path, &outdoors.SaveOptions{Since: "2026-12-03T05:10:00Z"})
	must(t, 0, err)
	fake.Fail("getVisit", outdoorstest.Failure{Status: 418, Code: "teapot"})
	_, err = y.Save(ctx, path, &outdoors.SaveOptions{Since: "2026-12-03T05:10:00Z"})
	fails(t, err, "teapot")
}

// TestAVisitWithoutAVersionThatTheLogLacks checks that the lowest version there can be is still newer than none.
func TestAVisitWithoutAVersionThatTheLogLacks(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.AddVisit(outdoorstest.MakeVisit("v", outdoorstest.With{"end": nil, "rev": nil}))
	path := filepath.Join(t.TempDir(), "x.ndjson")
	saved, err := yardOf(t, fake).Save(ctx, path, nil)
	same(t, "kinds", must(t, saved, err).Kinds, map[string]int{"visit": 1})
	row := recorded(t, path)[1]
	same(t, "line", []any{row["kind"], row["id"], row["time"], row["data"].(map[string]any)["change"]},
		[]any{"visit", nil, "2026-12-03T05:31:20.000Z", "opened"})
}

func TestEventsWithoutAnID(t *testing.T) {
	fake := outdoorstest.New(nil)
	event := outdoorstest.MakeEvent("stopped", nil)
	delete(event, "id")
	fake.Publish("event", event)
	fake.Publish("stream", map[string]any{"id": "cam-a", "place": "weighbridge"})
	path := filepath.Join(t.TempDir(), "x.ndjson")
	_, err := yardOf(t, fake).Save(ctx, path, nil)
	equal(t, "kinds", values(must(t, recorded(t, path), err)[1:], "kind"), "event stream")
}

// exported is a reply with the lines of an export.
func exported(t testing.TB, rows ...any) *http.Response {
	t.Helper()
	text := ""
	for _, r := range rows {
		line, ok := r.(string)
		if !ok {
			b, err := json.Marshal(r)
			line = string(must(t, b, err))
		}
		text += line + "\n"
	}
	return body(200, "application/x-ndjson", text)
}

func TestAnExportWithoutAHeader(t *testing.T) {
	fake := outdoorstest.New(nil)
	visit := outdoorstest.MakeVisit("weighbridge-V000001", nil)
	fake.AddVisit(visit)
	fake.Publish("event", outdoorstest.MakeEvent("stopped", outdoorstest.With{"id": "e1"}))
	type row = map[string]any
	fake.Reply("exportLog", exported(t,
		row{"id": 1, "kind": "visit", "data": row{"change": "closed", "visit": visit}},
		row{"id": 2, "kind": "odd", "data": 5},
		row{"id": 3, "kind": "visit", "data": row{"visit": 5}},
	))
	path := filepath.Join(t.TempDir(), "x.ndjson")
	saved, err := yardOf(t, fake).Save(ctx, path, nil)
	same(t, "kinds", must(t, saved, err).Kinds, map[string]int{"visit": 2, "odd": 1, "event": 1})
	rows := recorded(t, path)
	equal(t, "header", rows[0]["schema"], any("om3-record-1"))
	equal(t, "places", len(rows[0]["places"].([]any)), 1)
	equal(t, "lines", values(rows[1:], "kind"), "visit odd visit event")
}

func TestAnExportWithoutAnyLineIsStillARecording(t *testing.T) {
	for name, kinds := range map[string][]string{"x.ndjson": nil, "y.ndjson": {"stream"}} {
		fake := outdoorstest.New(nil)
		fake.Reply("exportLog", exported(t))
		path := filepath.Join(t.TempDir(), name)
		saved, err := yardOf(t, fake).Save(ctx, path, &outdoors.SaveOptions{Kinds: kinds})
		equal(t, "words", must(t, saved, err).Describe(), "saved 0 messages to "+path)
		places, err := opened(t, path).Places(ctx)
		equal(t, "places", placeIDs(list(t, places, err)), "weighbridge")
		equal(t, "lines", len(recorded(t, path)), 1)
	}
	fake := outdoorstest.New(nil)
	fake.Reply("exportLog", exported(t))
	fake.Fail("listPlaces", outdoorstest.Failure{Status: 418, Code: "teapot"})
	_, err := yardOf(t, fake).Save(ctx, filepath.Join(t.TempDir(), "x.ndjson"), nil)
	fails(t, err, "teapot")
}

func TestAnExportWithoutAHeaderWhenPlacesCannotBeRead(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Reply("exportLog", exported(t, With{"id": 2, "kind": "odd", "data": With{}}))
	fake.Fail("listStreams", outdoorstest.Failure{Status: 418, Code: "teapot"})
	folder := t.TempDir()
	_, err := yardOf(t, fake).Save(ctx, filepath.Join(folder, "x.ndjson"), nil)
	fails(t, err, "teapot")
	equal(t, "files", filesIn(t, folder), "")
}

func TestAnEmptyObjectInAnExport(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Reply("exportLog", exported(t, With{"schema": "om3-record-1"}, With{}))
	path := filepath.Join(t.TempDir(), "x.ndjson")
	_, err := yardOf(t, fake).Save(ctx, path, nil)
	text, err := os.ReadFile(must(t, path, err))
	equal(t, "the last line", strings.HasSuffix(string(must(t, text, err)), "}\n{}\n"), true)
}

func TestAnExportThatIsNone(t *testing.T) {
	for _, row := range []string{"no json", "[]"} {
		fake := outdoorstest.New(nil)
		fake.Reply("exportLog", exported(t, row))
		folder := t.TempDir()
		_, err := yardOf(t, fake).Save(ctx, filepath.Join(folder, "x.ndjson"), nil)
		fails(t, err, outdoors.CodeDecode)
		equal(t, "files", filesIn(t, folder), "")
	}
}

// TestAnExportOfAnotherSchema: an export whose first line has another schema is a decode error, and leaves no file.
func TestAnExportOfAnotherSchema(t *testing.T) {
	for schema, said := range map[any]string{"om3-record-2": `"om3-record-2"`, 2: "a number", nil: "null"} {
		fake := outdoorstest.New(nil)
		fake.Reply("exportLog", exported(t, With{"schema": schema}, With{"id": 1, "kind": "odd", "data": With{}}))
		folder := t.TempDir()
		_, err := yardOf(t, fake).Save(ctx, filepath.Join(folder, "x.ndjson"), nil)
		e := fails(t, err, outdoors.CodeDecode)
		equal(t, "message", e.Message, "exportLog: not an om3-record-1 recording (its schema is "+said+")")
		equal(t, "files", filesIn(t, folder), "")
	}
}

// TestAnExportIsReadAsAFile: line ends of CR LF, byte order marks, blanks, blank lines and a last line without a line
// feed are read as in a recording's file, by Save and by Export.
func TestAnExportIsReadAsAFile(t *testing.T) {
	text := "\ufeff" + `{"schema": "om3-record-1"}` + "\r\n\r\n \t\r\n" +
		` {"id": 1, "kind": "odd", "data": {}}` + "\r\n" + `{"id": 2, "kind": "odd", "data": {}}` + "\ufeff"
	fake := outdoorstest.New(nil)
	fake.Reply("exportLog", body(200, "application/x-ndjson", text))
	path := filepath.Join(t.TempDir(), "x.ndjson")
	saved, err := yardOf(t, fake).Save(ctx, path, &outdoors.SaveOptions{Kinds: []string{"stream"}})
	equal(t, "words", must(t, saved, err).Describe(), "saved 2 messages to "+path+" (odd 2)")
	equal(t, "lines", values(recorded(t, path)[1:], "id"), "1 2")
	fake.Reply("exportLog", body(200, "application/x-ndjson", text))
	lines, err := collect(clientOf(t, fake).Export(ctx, nil))
	want := `{"schema": "om3-record-1"}|{"id": 1, "kind": "odd", "data": {}}|{"id": 2, "kind": "odd", "data": {}}`
	equal(t, "lines", strings.Join(list(t, lines, err), "|"), want)
}

func TestSavingWithTheClient(t *testing.T) {
	fake := yardUnit(t, nil)
	c, folder := clientOf(t, fake), t.TempDir()
	saved, err := c.Save(ctx, filepath.Join(folder, "x.ndjson"), &outdoors.ExportOptions{Place: "weighbridge",
		Since: "2026-12-03", Until: "now"})
	equal(t, "messages", must(t, saved, err).Messages > 40, true)
	v, err := opened(t, saved.Path).Visits(ctx, nil)
	equal(t, "visits", len(must(t, v, err)), 10)
	fake.Fail("exportLog", outdoorstest.Failure{Status: 500, Code: "internal"})
	_, err = c.Save(ctx, filepath.Join(folder, "y.ndjson"), &outdoors.ExportOptions{Kinds: []string{"visit"}})
	fails(t, err, outdoors.CodeInternal)
	equal(t, "files", filesIn(t, folder), "x.ndjson")
}

func TestRecording(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(5)})
	c, folder := clientOf(t, fake), t.TempDir()
	path := filepath.Join(folder, "x.ndjson.gz")
	saved, err := c.Record(ctx, path, &outdoors.RecordOptions{Messages: outdoors.Ptr(40), Since: "2026-10-27"})
	equal(t, "messages", must(t, saved, err).Messages, 40)
	rows := recorded(t, path)
	same(t, "kinds", rows[0]["kinds"], []string{"visit", "event", "alignment", "stream", "now"})
	equal(t, "made", rows[0]["recorded_from"], any("recorded from the live stream by "+outdoors.UserAgent))
	same(t, "unit", rows[0]["unit"], map[string]any{"id": "yard-unit", "name": "Yard unit"})
	kinds := strings.Fields(values(rows[1:], "kind"))
	slices.Sort(kinds)
	equal(t, "kinds", strings.Join(slices.Compact(kinds), " "), "alignment event now stream visit")
	equal(t, "times", strings.Contains(values(rows[1:], "time"), "nil"), false)
	v, err := opened(t, path).Visits(ctx, nil)
	equal(t, "a visit", slices.Contains(ids(must(t, v, err)), visit17), true)
	path = filepath.Join(folder, "y.ndjson")
	saved, err = c.Record(ctx, path, &outdoors.RecordOptions{Messages: outdoors.Ptr(1), Place: "weighbridge",
		Stream: "cam-a", Kinds: []string{"now"}})
	same(t, "kinds", must(t, saved, err).Kinds, map[string]int{"now": 1})
	equal(t, "place", recorded(t, path)[0]["place"], any("weighbridge"))
	seen, err := collect(opened(t, path).Watch(ctx, &outdoors.NowOptions{Place: "weighbridge"}))
	equal(t, "pictures", len(list(t, seen, err)), 1)
}

// TestEveryLineIsHandedOnAtOnce checks that what was recorded so far can be read while the recording goes on.
func TestEveryLineIsHandedOnAtOnce(t *testing.T) {
	for _, name := range []string{"x.ndjson", "x.ndjson.gz"} {
		fake := outdoorstest.New(nil)
		path := filepath.Join(t.TempDir(), name)
		var there []int
		fake.OnIdle(func() error {
			f, err := os.Open(path)
			must(t, f, err)
			defer f.Close()
			var in io.Reader = f
			if strings.HasSuffix(name, ".gz") {
				zipped, err := gzip.NewReader(f)
				in = must(t, zipped, err)
			}
			text, _ := io.ReadAll(in) // what is packed has no end yet
			there = append(there, strings.Count(string(text), "\n"))
			fake.Publish("event", outdoorstest.MakeEvent("stopped", outdoorstest.With{"id": fmt.Sprint("e", len(there))}))
			return nil
		})
		saved, err := clientOf(t, fake).Record(ctx, path, &outdoors.RecordOptions{Messages: outdoors.Ptr(3)})
		equal(t, name, must(t, saved, err).Messages, 3)
		same(t, name, there, []int{1, 2, 3})
	}
}

func TestNoMessageIsWanted(t *testing.T) {
	fake := yardUnit(t, nil)
	path := filepath.Join(t.TempDir(), "x.ndjson")
	saved, err := clientOf(t, fake).Record(ctx, path, &outdoors.RecordOptions{Messages: outdoors.Ptr(0)})
	equal(t, "messages", must(t, saved, err).Messages, 0)
	equal(t, "header", opened(t, path).Header() != nil, true)
	equal(t, "asked", len(requests(fake, "live")), 0)
}

func TestRecordingMessagesOfKindsNotKnown(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Inject("event: odd_kind\ndata: {}\n\n", 0, "")
	path := filepath.Join(t.TempDir(), "x.ndjson")
	saved, err := clientOf(t, fake).Record(ctx, path, &outdoors.RecordOptions{Messages: outdoors.Ptr(1)})
	same(t, "kinds", must(t, saved, err).Kinds, map[string]int{"odd_kind": 1})
	same(t, "line", recorded(t, path)[1], map[string]any{"id": nil, "time": nil, "kind": "odd_kind", "data": map[string]any{}})
}

// quiet is a live stream that says nothing more; waiting gets its context once it is read.
func quiet(r *http.Request, waiting chan<- struct{}) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(strings.NewReader(": hb\n\n"),
		readerOf(func([]byte) (int, error) {
			close(waiting)
			<-r.Context().Done()
			return 0, r.Context().Err()
		})))}
}

func TestRecordingForSomeTime(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	o := fake.Options()
	var waiting chan struct{}
	o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/live") {
			return quiet(r, waiting), nil
		}
		return fake.RoundTrip(r)
	})
	c, err := outdoors.NewClient("http://fake", o)
	must(t, c, err)
	folder := t.TempDir()
	waiting = make(chan struct{})
	saved, err := c.Record(ctx, filepath.Join(folder, "x.ndjson"), &outdoors.RecordOptions{Duration: time.Second / 2})
	equal(t, "messages", must(t, saved, err).Messages, 0)
	// the caller ends it: what is written is kept, and said
	waiting = make(chan struct{})
	ended, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { <-waiting; cancel() }()
	saved, err = c.Record(ended, filepath.Join(folder, "y.ndjson"), &outdoors.RecordOptions{Duration: time.Hour})
	equal(t, "error", errors.Is(fails(t, err, outdoors.CodeTransport), context.Canceled), true)
	equal(t, "what is written", saved.Describe(), "saved 0 messages to "+filepath.Join(folder, "y.ndjson"))
	equal(t, "lines", len(recorded(t, filepath.Join(folder, "y.ndjson"))), 1)
}

func TestWhatGoesWrongWithARecording(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "x.ndjson")
	for _, operation := range []string{"getRoot", "listPlaces", "listStreams"} {
		fake := outdoorstest.New(nil)
		fake.Fail(operation, outdoorstest.Failure{Status: 418, Code: "teapot"})
		_, err := clientOf(t, fake).Record(ctx, path, nil)
		fails(t, err, "teapot")
		equal(t, "files", filesIn(t, folder), "")
	}
	fake := outdoorstest.New(nil)
	fake.Fail("live", outdoorstest.Failure{Status: 418, Code: "teapot"})
	saved, err := clientOf(t, fake).Record(ctx, path, nil)
	fails(t, err, "teapot")
	equal(t, "what is written", saved.Messages, 0)
	equal(t, "files", filesIn(t, folder), "x.ndjson")
	ended, cancel := context.WithCancel(ctx)
	fake = outdoorstest.New(nil)
	o := fake.Options()
	o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/alignment") {
			cancel()
			return nil, r.Context().Err()
		}
		return fake.RoundTrip(r)
	})
	c, err := outdoors.NewClient("http://fake", o)
	_, err = must(t, c, err).Record(ended, filepath.Join(folder, "y.ndjson"), nil)
	fails(t, err, outdoors.CodeTransport)
	equal(t, "files", filesIn(t, folder), "x.ndjson")
}

func TestAFolderCannotBeWrittenTo(t *testing.T) {
	for _, name := range []string{"folder", "folder.gz"} {
		folder := t.TempDir()
		path := filepath.Join(folder, name)
		must(t, 0, os.Mkdir(path, 0o755))
		_, err := yardOf(t, yardUnit(t, nil)).Save(ctx, path, nil)
		equal(t, "error", err != nil && strings.Contains(err.Error(), path), true)
		_, err = clientOf(t, yardUnit(t, nil)).Save(ctx, path, nil)
		equal(t, "error", err != nil && strings.Contains(err.Error(), path), true)
		_, err = clientOf(t, yardUnit(t, nil)).Record(ctx, path, nil)
		equal(t, "error", err != nil && strings.Contains(err.Error(), path), true)
		equal(t, "files", filesIn(t, folder), name)
		_, err = yardOf(t, yardUnit(t, nil)).Save(ctx, filepath.Join(folder, "nothing", "x.ndjson"), nil)
		equal(t, "error", errors.Is(err, os.ErrNotExist), true)
	}
}

// TestAWindowOfWordsKeepsTheTimesTheUnitWorkedOut: the lists after the export ask for the export's own times; "-1h" and
// "now" sent again would mean later ones.
func TestAWindowOfWordsKeepsTheTimesTheUnitWorkedOut(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Publish("event", outdoorstest.MakeEvent("stopped", With{"id": "e0", "time": "2026-12-03T11:01:00.000Z"}))
	fake.Forget(1) // only in the history now
	fake.Publish("event", outdoorstest.MakeEvent("stopped", With{"id": "e1", "time": "2026-12-03T12:00:00.000Z"}))
	moved := false
	o := fake.Options()
	o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
		if !moved && strings.HasSuffix(r.URL.Path, "/visits") { // the unit's clock goes on while it is saved
			moved = true
			fake.Publish("event", outdoorstest.MakeEvent("stopped", With{"id": "e2", "time": "2026-12-03T12:02:00.000Z"}))
		}
		return fake.RoundTrip(r)
	})
	y, err := outdoors.NewYard("http://fake", o)
	must(t, y, err)
	t.Cleanup(y.Close)
	path := filepath.Join(t.TempDir(), "x.ndjson")
	_, err = y.Save(ctx, path, &outdoors.SaveOptions{Since: "-1h", Until: "now"})
	must(t, 0, err)
	var asked []string
	for _, r := range fake.Requests() {
		if r.Operation == "listVisits" || r.Operation == "listEvents" {
			asked = append(asked, r.Params["from"]+" "+r.Params["to"])
		}
	}
	times := "2026-12-03T11:00:00.000Z 2026-12-03T12:00:00.000Z"
	same(t, "times", asked, []string{times, times, times})
	r, err := outdoors.ReadRecording(ctx, path, nil)
	var events []string
	for _, m := range must(t, r, err).Messages {
		events = append(events, m.Data()["id"].(string))
	}
	same(t, "events", events, []string{"e1", "e0"})
}

// TestTwoSavesToOneFileDoNotShareItsWorkingFile: a save whose working file is there already fails at once, and leaves
// that file alone.
func TestTwoSavesToOneFileDoNotShareItsWorkingFile(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "y.ndjson")
	must(t, 0, os.WriteFile(path+".part", []byte("left by a save that was killed"), 0o644))
	_, err := yardOf(t, yardUnit(t, nil)).Save(ctx, path, nil)
	equal(t, "error", errors.Is(err, os.ErrExist), true)
	data, err := os.ReadFile(path + ".part")
	equal(t, "left alone", string(must(t, data, err)), "left by a save that was killed")
	equal(t, "files", filesIn(t, folder), "y.ndjson.part")
}

// TestAFullDiskLeavesNothingBehind writes to the device of Linux that is always full.
func TestAFullDiskLeavesNothingBehind(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("there is no /dev/full here")
	}
	for _, name := range []string{"x.ndjson", "x.ndjson.gz"} {
		folder := t.TempDir()
		path := filepath.Join(folder, name)
		outdoors.WritingTo(t, "/dev/full")
		_, err := yardOf(t, yardUnit(t, nil)).Save(ctx, path, nil)
		equal(t, "error", err != nil && strings.HasSuffix(err.Error(), "no space left on device"), true)
		equal(t, "files", filesIn(t, folder), "")
		// a recording is written directly: what does not fit is an error, the file stays
		must(t, 0, os.Symlink("/dev/full", path))
		saved, err := clientOf(t, yardUnit(t, nil)).Record(ctx, path, nil)
		equal(t, "error", err != nil && strings.HasSuffix(err.Error(), "no space left on device"), true)
		equal(t, "file", saved == nil || saved.Messages == 0, true)
		equal(t, "files", filesIn(t, folder), name)
	}
}

package outdoorstest_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// With is short for what a message has.
type With = map[string]any

var (
	ctx  = context.Background()
	yard = filepath.Join("..", "fixtures", "recordings", "yard-synthetic.ndjson")
)

const visit17 = "weighbridge-V000017"

// equal compares two values.
func equal[T comparable](t testing.TB, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

// same compares two values as JSON has them.
func same(t testing.TB, what string, got, want any) {
	t.Helper()
	data := func(v any) any {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out any
		must(t, 0, json.Unmarshal(b, &out))
		return out
	}
	if g, w := data(got), data(want); !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n got %v\nwant %v", what, g, w)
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

// unit is a fake unit that knows the synthetic recording of a yard.
func unit(t testing.TB, o *outdoorstest.Options) *outdoorstest.FakeUnit {
	t.Helper()
	fake, err := outdoorstest.Open(yard, o)
	return must(t, fake, err)
}

// send sends a request to a fake.
func send(t testing.TB, fake *outdoorstest.FakeUnit, method, path, last string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, "http://fake"+path, nil)
	if last != "" {
		must(t, req, err).Header.Set("Last-Event-ID", last)
	}
	reply, err := fake.RoundTrip(must(t, req, err))
	return must(t, reply, err)
}

// get asks a fake for something of its API, and gives the status and the JSON.
func get(t testing.TB, fake *outdoorstest.FakeUnit, path string) (int, With) {
	t.Helper()
	reply := send(t, fake, "GET", "/api/v3"+path, "")
	defer reply.Body.Close()
	var out With
	must(t, 0, json.NewDecoder(reply.Body).Decode(&out))
	return reply.StatusCode, out
}

// problem is the code and the field of an error reply.
func problem(t testing.TB, fake *outdoorstest.FakeUnit, path string) string {
	t.Helper()
	status, reply := get(t, fake, path)
	e, ok := reply["error"].(With)
	if !ok {
		t.Fatalf("%s: no error", path)
	}
	return fmt.Sprintln(status, e["code"], e["field"])
}

// event is an event of a stream.
type event struct {
	name string
	data With
}

// events are the events of a stream until the fake has nothing left, or the stream breaks.
func events(t testing.TB, fake *outdoorstest.FakeUnit, path, last string) ([]event, error) {
	t.Helper()
	reply := send(t, fake, "GET", "/api/v3"+path, last)
	defer reply.Body.Close()
	equal(t, "type", reply.Header.Get("Content-Type"), "text/event-stream")
	text, err := io.ReadAll(reply.Body)
	var out []event
	name := ""
	for _, line := range strings.Split(string(text), "\n") {
		if said, ok := strings.CutPrefix(line, "event: "); ok {
			name = said
		} else if said, ok := strings.CutPrefix(line, "data: "); ok {
			var data With
			must(t, 0, json.Unmarshal([]byte(said), &data))
			out = append(out, event{name, data})
		}
	}
	return out, err
}

// names are the names of a stream's events.
func names(t testing.TB, fake *outdoorstest.FakeUnit, path, last string) string {
	t.Helper()
	got, err := events(t, fake, path, last)
	equal(t, "the end", errors.Is(err, outdoorstest.ErrExhausted), true)
	var out []string
	for _, e := range got {
		out = append(out, e.name)
	}
	return strings.Join(out, " ")
}

// camFrames are the frames of cam-a.
func camFrames(t testing.TB) []With {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "fixtures", "frames", "cam-a.ndjson"))
	var out []With
	for _, line := range strings.Split(strings.TrimSpace(string(must(t, text, err))), "\n") {
		var f With
		must(t, 0, json.Unmarshal([]byte(line), &f))
		out = append(out, f)
	}
	return out
}

func TestParametersAreChecked(t *testing.T) {
	fake := unit(t, nil)
	for path, want := range map[string][2]string{
		"/visits?color=red":                            {"color", "unknown parameter 'color'"},
		"/visits?place=weighbridge&place=loading-yard": {"place", "place is given more than once"},
		"/visits?place=":                               {"place", "place is empty"},
		"/visits?place=nowhere":                        {"place", "place is weighbridge, loading-yard, north-gate, not 'nowhere'"},
		"/visits?stream=nothing":                       {"stream", "stream is cam-a, cam-b, cam-c, yard-a, gate-a, gate-b, not 'nothing'"},
		"/visits?kind=boat":                            {"kind", "kind is vehicle, person, not 'boat'"},
		"/visits?type=boat": {"type", "type is semi_trailer, straight_truck, pickup, car, utv, skid_steer, " +
			"wheel_loader, tractor, forklift, other_machinery, freight_rail_wagon, locomotive, human, none, not 'boat'"},
		"/visits?load=full":                     {"load", "load is loaded, empty, covered, hidden, none, not 'full'"},
		"/visits?state=gone":                    {"state", "state is open, closed, merged, not 'gone'"},
		"/visits?complete=yes":                  {"complete", "complete is true, false, not 'yes'"},
		"/visits?min_s=-1":                      {"min_s", "min_s is a number of seconds from 0 to 1e+08, not '-1'"},
		"/visits?min_s=1e3":                     {"min_s", "min_s is a number of seconds from 0 to 1e+08, not '1e3'"},
		"/visits?zone=nowhere":                  {"zone", "zone is apron, queue, scale, not 'nowhere'"},
		"/visits?place=loading-yard&zone=scale": {"zone", "zone is , not 'scale'"},
		"/visits?from=soon":                     {"from", "not a time: 'soon'"},
		"/visits?to=soon":                       {"to", "not a time: 'soon'"},
		"/visits?from=2026-12-03&to=2026-12-01": {"from", "from (2026-12-03T00:00:00.000Z) is after to (2026-12-02T00:00:00.000Z)"},
		"/visits?order=up":                      {"order", "order is asc, desc, not 'up'"},
		"/visits?limit=0":                       {"limit", "limit is a whole number from 1 to 200, not '0'"},
		"/visits?limit=201":                     {"limit", "limit is a whole number from 1 to 200, not '201'"},
		"/visits?limit=x":                       {"limit", "limit is a whole number from 1 to 200, not 'x'"},
		"/visits?cursor=abc":                    {"cursor", "this is not a cursor of this unit"},
		"/visits?cursor=W10=":                   {"cursor", "this is not a cursor of this unit"},
		"/visits?%zz=1":                         {"%zz", "unknown parameter '%zz'"},
		"/events?place=nowhere":                 {"place", "place is weighbridge, loading-yard, north-gate, not 'nowhere'"},
		"/events?kind=odd": {"kind", "kind is arrived, left, moving, stopped, reversing, entered, exited, " +
			"crossed, load, type, cargo, stream_up, stream_down, aligned, alignment_weak, not 'odd'"},
		"/events?from=soon":                          {"from", "not a time: 'soon'"},
		"/events?order=up":                           {"order", "order is asc, desc, not 'up'"},
		"/counts?place=nowhere":                      {"place", "place is weighbridge, loading-yard, north-gate, not 'nowhere'"},
		"/counts?kind=boat":                          {"kind", "kind is vehicle, person, not 'boat'"},
		"/counts?zone=nowhere":                       {"zone", "zone is apron, queue, scale, not 'nowhere'"},
		"/counts?min_s=-1":                           {"min_s", "min_s is a number of seconds from 0 to 1e+08, not '-1'"},
		"/counts?bucket=week":                        {"bucket", "bucket is hour, day, not 'week'"},
		"/counts?from=soon":                          {"from", "not a time: 'soon'"},
		"/streams?place=nowhere":                     {"place", "place is weighbridge, loading-yard, north-gate, not 'nowhere'"},
		"/streams?kind=x":                            {"kind", "kind is camera, recording, not 'x'"},
		"/streams/cam-a/frames?layers=all":           {"layers", "layers takes clean, raw, not 'all'"},
		"/streams/cam-a/frames?layers=raw,raw":       {"layers", "layers takes clean, raw, not 'raw,raw'"},
		"/streams/cam-a/frames?every=x":              {"every", "every is a number of seconds from 0 to 86400, not 'x'"},
		"/streams/cam-a/frames?limit=x":              {"limit", "limit is a whole number from 1 to 200, not 'x'"},
		"/streams/cam-a/frames?from=soon":            {"from", "not a time: 'soon'"},
		"/streams/cam-a/frames/x":                    {"g", "g is a frame number or latest"},
		"/streams/cam-a/frames/1?layers=all":         {"layers", "layers takes clean, raw, not 'all'"},
		"/streams/cam-a/live?max_s=3601":             {"max_s", "max_s is a whole number from 1 to 3600, not '3601'"},
		"/streams/cam-a/live?layers=all":             {"layers", "layers takes clean, raw, not 'all'"},
		"/streams/cam-a/picture?at=soon":             {"at", "not a time: 'soon'"},
		"/events?from=soon&limit=0":                  {"limit", "limit is a whole number from 1 to 200, not '0'"},
		"/visits?cursor=abc&limit=x":                 {"limit", "limit is a whole number from 1 to 200, not 'x'"},
		"/streams/cam-a/frames?cursor=abc&limit=x":   {"limit", "limit is a whole number from 1 to 200, not 'x'"},
		"/live?place=nowhere":                        {"place", "place is weighbridge, loading-yard, north-gate, not 'nowhere'"},
		"/live?stream=nothing":                       {"stream", "stream is cam-a, cam-b, cam-c, yard-a, gate-a, gate-b, not 'nothing'"},
		"/live?kinds=visit,odd":                      {"kinds", "kinds takes visit, event, alignment, stream, now, not 'visit,odd'"},
		"/live?max_s=0":                              {"max_s", "max_s is a whole number from 1 to 3600, not '0'"},
		"/live?max_s=3601":                           {"max_s", "max_s is a whole number from 1 to 3600, not '3601'"},
		"/live?since=soon":                           {"since", "not a time: 'soon'"},
		"/export?place=nowhere":                      {"place", "place is weighbridge, loading-yard, north-gate, not 'nowhere'"},
		"/export?kinds=now":                          {"kinds", "kinds takes visit, event, alignment, stream, not 'now'"},
		"/export?to=soon":                            {"to", "not a time: 'soon'"},
		"/visits/" + visit17 + "/picture?when=later": {"when", "when is best, arrived, left, not 'later'"},
		"/visits/" + visit17 + "/path?step=x":        {"step", "step is a number of seconds from 0 to 3600, not 'x'"},
		"/visits/nothing/path?step=x":                {"step", "step is a number of seconds from 0 to 3600, not 'x'"},
		"/places/weighbridge/now?kind=x":             {"kind", "kind is vehicle, person, not 'x'"},
		"/places/weighbridge/now?at=soon":            {"at", "not a time: 'soon'"},
		"/visits?place=loading-yard&stream=cam-a":    {"stream", "stream 'cam-a' is not at place 'loading-yard'"},
		"/events?place=weighbridge&stream=yard-a":    {"stream", "stream 'yard-a' is not at place 'weighbridge'"},
		"/live?place=loading-yard&stream=cam-a":      {"stream", "stream 'cam-a' is not at place 'loading-yard'"},
		"/visits?min_s=100000000.5":                  {"min_s", "min_s is a number of seconds from 0 to 1e+08, not '100000000.5'"},
		"/counts?min_s=100000000.5":                  {"min_s", "min_s is a number of seconds from 0 to 1e+08, not '100000000.5'"},
		"/streams/cam-a/frames?every=86400.5":        {"every", "every is a number of seconds from 0 to 86400, not '86400.5'"},
		"/visits/" + visit17 + "/path?step=3600.5":   {"step", "step is a number of seconds from 0 to 3600, not '3600.5'"},
		"/events?visit=a%20b":                        {"visit", "'a b' is not a visit's id"},
		"/events?visit=" + strings.Repeat("x", 97):   {"visit", "'" + strings.Repeat("x", 97) + "' is not a visit's id"},
		"/events?visit=.x":                           {"visit", "'.x' is not a visit's id"},
	} {
		status, reply := get(t, fake, path)
		equal(t, path, status, 400)
		same(t, path, reply["error"], With{"code": "invalid_param", "field": want[0], "message": want[1], "retry_ms": nil})
	}
	equal(t, "boot", send(t, fake, "GET", "/api/v3/visits?kind=x", "").Header.Get("X-OM3-Boot"), fake.Boot())
	reply := send(t, fake, "GET", "/api/v3/live", "x")
	var out struct{ Error struct{ Field string } }
	must(t, 0, json.NewDecoder(reply.Body).Decode(&out))
	equal(t, "Last-Event-ID", out.Error.Field, "Last-Event-ID")
	for what, path := range map[string]string{
		"empty parts":            "/visits?&limit=1&",
		"a stream of the place":  "/visits?place=weighbridge&stream=cam-a",
		"a stream of its place":  "/events?place=loading-yard&stream=yard-a",
		"an id of every letter":  "/events?visit=nothing.1:2-3_4@5",
		"the longest id":         "/events?visit=" + strings.Repeat("x", 96),
		"the longest stay":       "/visits?min_s=100000000",
		"the longest stay there": "/counts?min_s=100000000",
		"one frame a day":        "/streams/cam-a/frames?every=86400",
		"one point an hour":      "/visits/" + visit17 + "/path?step=3600",
	} {
		status, _ := get(t, fake, path)
		equal(t, what, status, 200)
	}
}

// blocks are the events of a stream's text, as data.
func blocks(t testing.TB, text string) []With {
	t.Helper()
	var out []With
	for _, block := range strings.Split(strings.TrimSuffix(text, "\n\n"), "\n\n") {
		event := With{}
		for _, line := range strings.Split(block, "\n") {
			name, value, _ := strings.Cut(line, ": ")
			event[name] = value
		}
		if sent, ok := event["data"]; ok {
			var data any
			must(t, 0, json.Unmarshal([]byte(sent.(string)), &data))
			event["data"] = data
		}
		out = append(out, event)
	}
	return out
}

// TestTheRepliesOfTheFixtures checks that the fake gives the replies in fixtures/api. Those named here are not of a unit
// that works.
func TestTheRepliesOfTheFixtures(t *testing.T) {
	broken := strings.Fields(`error-busy error-starting error-internal error-forbidden error-login error-method error-proxy
		error-gateway-timeout error-own-code error-odd-status error-not-json error-no-items error-wrong-shape error-nan
		error-empty-picture visits-pieces visits-odd metrics-odd`)
	kept := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join("..", "fixtures", "api", name))
		return must(t, data, err)
	}
	var index struct {
		Replies []struct {
			Name, Operation, Path, File string
			Query, Headers              map[string]string
			Status                      int
			ReplyHeaders                map[string]string `json:"reply_headers"`
		}
	}
	must(t, 0, json.Unmarshal(kept("INDEX.json"), &index))
	path := []With{}
	for n := range 6 {
		cameras := []string{"cam-a", "cam-b"}
		path = append(path, With{"time": fmt.Sprintf("2026-12-03T05:31:%d.250Z", 20+n), "x": float64(20*n-62) / 10, "y": 0.4,
			"heading_deg": 1.2, "speed_mps": 2.0, "cameras": cameras[:1+n/3], "mode": "observed"})
	}
	path[4]["mode"] = "held"
	checked := 0
	for _, want := range index.Replies {
		if slices.Contains(broken, want.Name) {
			continue
		}
		checked++
		o := &outdoorstest.Options{Frames: map[string][]With{"cam-a": camFrames(t)}, Paths: map[string][]With{visit17: path}}
		if want.Operation == "streamFrames" {
			o.StoredFrames = outdoors.Ptr(20)
		}
		fake := unit(t, o)
		if want.Name == "live-gap" {
			fake.Forget(20)
		}
		query := url.Values{}
		for k, v := range want.Query {
			query.Set(k, v)
		}
		reply := send(t, fake, "GET", want.Path+"?"+query.Encode(), want.Headers["Last-Event-ID"])
		equal(t, want.Name, reply.StatusCode, want.Status)
		equal(t, want.Name, reply.Status, fmt.Sprint(want.Status, " ", http.StatusText(want.Status)))
		if want.Name != "error-unknown-parameter" { // such a request is of no operation
			equal(t, want.Name, fake.Requests()[0].Operation, want.Operation)
		}
		for k, v := range want.ReplyHeaders {
			equal(t, want.Name+" "+k, reply.Header.Get(k), v)
		}
		body, _ := io.ReadAll(reply.Body) // a live stream ends with an error: there is nothing left
		file := kept(want.File)
		switch filepath.Ext(want.File) {
		case ".json":
			var got, all any
			must(t, 0, json.Unmarshal(body, &got))
			must(t, 0, json.Unmarshal(file, &all))
			for _, page := range []any{got, all} { // what a cursor says is up to the unit
				if page, ok := page.(With); ok && page["next"] != nil {
					page["next"] = len(page["next"].(string)) > 0
				}
			}
			same(t, want.Name, got, all)
		case ".ndjson":
			list := func(text []byte) json.RawMessage {
				return json.RawMessage("[" + strings.ReplaceAll(strings.TrimSpace(string(text)), "\n", ",") + "]")
			}
			same(t, want.Name, list(body), list(file))
		case ".sse":
			got, events := blocks(t, string(body)), blocks(t, string(file))
			events = events[:len(events)-2] // the sign of life and the goodbye were added
			same(t, want.Name, got[:min(len(got), len(events))], events)
		default:
			equal(t, want.Name, string(body), string(file))
		}
	}
	equal(t, "how many", checked, len(index.Replies)-len(broken))
	equal(t, "how many", checked, 50)
}

// answers checks what a fake answers to some requests, word for word.
func answers(t *testing.T, fake *outdoorstest.FakeUnit, want map[string]string) {
	t.Helper()
	for path, said := range want {
		status, got := get(t, fake, path)
		equal(t, path, status, 200)
		same(t, path, got, json.RawMessage(said))
	}
}

func TestWhatAnEmptyFakeAnswers(t *testing.T) {
	const cameras = `{"items": [{"id": "cam-a", "name": "Gatehouse", "place": "weighbridge", "kind": "camera",
		"state": "live", "fps": 5, "clock": {"source": "received", "verified": true}, "calibrated": true, "picture": true,
		"model": "fake-model"}, {"id": "cam-b", "name": "Scale house", "place": "weighbridge", "kind": "camera",
		"state": "live", "fps": 5, "clock": {"source": "received", "verified": true}, "calibrated": true, "picture": true,
		"model": "fake-model"}]}`
	const aligned = `{"state": "aligned", "text": "2 cameras agree within 0.6 m."}`
	const none = `{"items": [], "next": null, "from": null, "to": null}`
	fake := outdoorstest.New(nil)
	answers(t, fake, map[string]string{
		"/": `{"api": "pdigger-outdoors", "version": "3.0.0", "unit": {"id": "yard-unit", "name": "Yard unit"},
			"boot": "fake-boot-1", "time": "2026-12-03T05:30:00.000Z", "model": {"name": "fake-model", "version": "fake-model"},
			"links": {"self": "/api/v3", "visits": "/api/v3/visits", "live": "/api/v3/live"},
			"limits": {"page": 200, "page_default": 50, "live_s": 3600}}`,
		"/health": `{"status": "ok", "boot": "fake-boot-1", "time": "2026-12-03T05:30:00.000Z", "uptime_s": 60,
			"gather": {"connected": true, "model": null}, "streams": {"cam-a": {"state": "live", "reason": ""},
			"cam-b": {"state": "live", "reason": ""}}, "places": {"weighbridge": {"alignment": "aligned"}}}`,
		"/streams": cameras,
		"/places": `{"items": [{"id": "weighbridge", "name": "Weighbridge", "units": "m", "streams": ["cam-a", "cam-b"],
			"live": true, "zones": [{"id": "scale", "name": "Scale", "polygon": [[4, -1.5], [19, -1.5], [19, 1.5], [4, 1.5]]}],
			"gates": [{"id": "barrier", "name": "Barrier", "line": [[20, -3], [20, 3]]}], "cameras": [],
			"alignment": ` + aligned + `}]}`,
		"/places/weighbridge/now": `{"place": "weighbridge", "time": null, "objects": [], "vehicles": 0, "people": 0,
			"alignment": ` + aligned + `, "live": false, "age_s": null}`,
		"/places/weighbridge/alignment": `{"place": "weighbridge", "state": "aligned", "reference": null, "units": "m",
			"updated": null, "text": "2 cameras agree within 0.6 m.", "streams": [], "pairs": []}`,
		"/visits":               none,
		"/events":               none,
		"/streams/cam-a/frames": none,
	})
	metrics, err := io.ReadAll(send(t, fake, "GET", "/api/v3/metrics", "").Body)
	equal(t, "metrics", string(must(t, metrics, err)), "# TYPE outdoors_visits gauge\noutdoors_visits 0\n"+
		"outdoors_stream_live{stream=\"cam-a\"} 1\noutdoors_stream_live{stream=\"cam-b\"} 1\n")

	fake.CloseVisit(outdoorstest.MakeVisit("v", nil))
	fake.CloseVisit(outdoorstest.MakeVisit("w", With{"end": nil, "cameras": []string{"cam-a", "cam-b"},
		"start": "2026-12-03T06:00:00.000Z", "duration_s": 30.0}))
	object := func(seen string) string {
		return `{"id": "w", "visit": "w", "kind": "vehicle", "type": "semi_trailer", "label": "Semi-trailer",
			"type_sure": 0.95, "description": null, "position": null, "heading_deg": null, "size_m": null, "speed_mps": null,
			"state": "unknown", "since": null, "seen": "` + seen + `", "cameras": ["cam-a", "cam-b"],
			"tracks": {"cam-a": "v1", "cam-b": "v1"}, "boxes": {}, "zones": [], "load": null, "cargo": null}`
	}
	answers(t, fake, map[string]string{
		"/visits/v/path": `{"visit": "v", "units": "m", "points": [{"time": "2026-12-03T05:31:20.000Z", "x": 0, "y": 0,
			"heading_deg": 0, "speed_mps": null, "cameras": ["cam-a"], "mode": "observed"}, {"time": "2026-12-03T05:34:02.000Z",
			"x": 1, "y": 0, "heading_deg": 0, "speed_mps": null, "cameras": ["cam-a"], "mode": "observed"}]}`,
		"/visits/w/path": `{"visit": "w", "units": "m", "points": [{"time": "2026-12-03T06:00:00.000Z", "x": 0, "y": 0,
			"heading_deg": 0, "speed_mps": null, "cameras": ["cam-a", "cam-b"], "mode": "observed"},
			{"time": "2026-12-03T06:00:00.000Z", "x": 1, "y": 0, "heading_deg": 0, "speed_mps": null,
			"cameras": ["cam-a", "cam-b"], "mode": "observed"}]}`,
		"/places/weighbridge/now": `{"place": "weighbridge", "time": "2026-12-03T06:00:30.000Z", "vehicles": 1, "people": 0,
			"objects": [` + object("2026-12-03T06:00:30.000Z") + `], "alignment": ` + aligned + `, "live": true, "age_s": 0.5}`,
		"/places/weighbridge/now?at=2026-12-03T06:00:10Z": `{"place": "weighbridge", "time": "2026-12-03T06:00:10.000Z",
			"vehicles": 1, "people": 0, "objects": [` + object("2026-12-03T06:00:10.000Z") + `], "alignment": null,
			"live": false, "age_s": null}`,
		"/streams": cameras,
	})
	for n := range 60 {
		fake.AddVisit(outdoorstest.MakeVisit(fmt.Sprint("x", n), nil))
	}
	_, page := get(t, fake, "/visits")
	equal(t, "a page", len(page["items"].([]any)), 50)
}

func TestWhatIsNotThere(t *testing.T) {
	fake := unit(t, nil)
	for path, code := range map[string]string{
		"/nothing":                              "not_found <nil>",
		"/visits/x/y/z":                         "not_found <nil>",
		"/visits/":                              "not_found <nil>",
		"/visits/nothing":                       "not_found visit",
		"/visits/nothing/path":                  "not_found visit",
		"/visits/nothing/picture":               "not_found visit",
		"/streams/x":                            "not_found stream",
		"/streams/x/live":                       "not_found stream",
		"/streams/x/frames":                     "not_found stream",
		"/streams/x/frames/1":                   "not_found stream",
		"/streams/x/frames/latest":              "not_found stream",
		"/streams/x/picture":                    "not_found stream",
		"/places/x":                             "not_found place",
		"/places/x/now":                         "not_found place",
		"/places/x/alignment":                   "not_found place",
		"/streams/cam-a/frames/7":               "no_data <nil>",
		"/streams/cam-a/frames/latest":          "no_data <nil>",
		"/streams/cam-a/picture?at=2020-01-01":  "no_data <nil>",
		"/streams/cam-a/picture?at=2030-01-01":  "no_data <nil>",
		"/places/weighbridge/now?at=2020-01-01": "no_data <nil>",
		"/visits/weighbridge-V000024/picture":   "no_data <nil>",
	} {
		equal(t, path, problem(t, fake, path), "404 "+code+"\n")
	}
	empty := outdoorstest.New(nil)
	equal(t, "no picture yet", problem(t, empty, "/streams/cam-a/picture"), "404 no_data <nil>\n")
	equal(t, "nothing counted yet", problem(t, empty, "/counts"), "404 no_data <nil>\n")
	equal(t, "no newest time", problem(t, empty, "/visits?from=-1h"), "404 no_data from\n")
	r, err := outdoors.DecodeRecording(strings.NewReader(`{"schema":"om3-record-1"}`))
	empty = outdoorstest.New(&outdoorstest.Options{Recording: must(t, r, err)})
	equal(t, "no time at all", problem(t, empty, "/visits?from=now"), "404 no_data from\n")
}

func TestPicturesNearTheData(t *testing.T) {
	fake := unit(t, nil)
	for at, want := range map[string]string{
		"2026-12-03T06:59:30.000Z": "2026-12-03T06:59:30.000Z",
		"2026-12-03T07:00:10.000Z": "2026-12-03T07:00:00.000Z",
		"2026-10-27T00:00:00.000Z": "",
	} {
		reply := send(t, fake, "GET", "/api/v3/streams/cam-a/picture?at="+at, "")
		equal(t, at, reply.Header.Get("X-OM3-Time"), want)
	}
	one := outdoorstest.New(nil)
	one.Publish("event", outdoorstest.MakeEvent("stopped", With{"stream": "cam-a", "time": "2026-12-03T05:00:00.000Z"}))
	reply := send(t, one, "GET", "/api/v3/streams/cam-a/picture?at=2026-12-03T04:59:50Z", "")
	equal(t, "before the first", reply.Header.Get("X-OM3-Time"), "2026-12-03T05:00:00.000Z")
}

func TestOnlyReading(t *testing.T) {
	fake := outdoorstest.New(nil)
	reply := send(t, fake, "POST", "/api/v3/visits", "")
	equal(t, "status", reply.StatusCode, 405)
	equal(t, "operation", fake.Requests()[0].Operation, "")
	equal(t, "path", fake.Requests()[0].Path, "/api/v3/visits")
	_, root := get(t, fake, "")
	equal(t, "api", root["api"], any("pdigger-outdoors"))
	equal(t, "HEAD", send(t, fake, "HEAD", "/api/v3/health", "").StatusCode, 200)
	for path, status := range map[string]int{"/places": 404, "/api/v4/places": 404, "/api/v34/places": 404,
		"/api/places": 404, "/": 404, "/api/v3places": 404, "/api/v3": 200, "/api/v3/": 200, "/api/v3/places": 200} {
		equal(t, path, send(t, fake, "GET", path, "").StatusCode, status)
	}
}

func TestCursorsBelongToTheirQuery(t *testing.T) {
	fake := unit(t, nil)
	page := func(path string) (string, string) {
		_, reply := get(t, fake, path)
		var ids []string
		for _, item := range reply["items"].([]any) {
			ids = append(ids, item.(With)["id"].(string))
		}
		next, _ := reply["next"].(string)
		return strings.Join(ids, " "), next
	}
	for _, query := range []string{"kind=vehicle", "order=desc", "from=2026-12-03&to=now"} {
		first, next := page("/visits?limit=3&" + query)
		second, _ := page("/visits?limit=2&" + query + "&cursor=" + next)
		all, _ := page("/visits?limit=5&" + query)
		equal(t, query, first+" "+second, all)
		_, reply := get(t, fake, "/visits?limit=3&kind=person&cursor="+next)
		equal(t, query, reply["error"].(With)["message"], any("this cursor belongs to another query"))
	}
	_, next := page("/events?from=2026-12-03&limit=200")
	equal(t, "the last page", next, "")
}

func TestAnIntervalTakesInBothItsEndsButNoMidnight(t *testing.T) {
	text := `{"schema":"om3-record-1","streams":[{"id":"cam-a","place":"weighbridge"}],"places":[{"id":"weighbridge"}]}`
	var stored []With
	for n, at := range []string{"2T23:00:00.000", "2T23:59:59.500", "3T00:00:00.000", "3T00:00:00.500"} {
		at = "2026-12-0" + at + "Z"
		line, err := json.Marshal(With{"id": n + 1, "time": at, "kind": "event",
			"data": outdoorstest.MakeEvent("stopped", With{"id": "abcd"[n : n+1], "time": at})})
		text += "\n" + string(must(t, line, err))
		stored = append(stored, With{"stream": "cam-a", "g": n, "time": at, "objects": []any{}})
	}
	recording, err := outdoors.DecodeRecording(strings.NewReader(text))
	fake := outdoorstest.New(&outdoorstest.Options{Recording: must(t, recording, err),
		Frames: map[string][]With{"cam-a": stored}})
	c, err := outdoors.NewClient("http://fake", fake.Options())
	must(t, c, err)
	for _, row := range []struct {
		from, to outdoors.When
		found    string
	}{
		{"", "", "abcd"},
		{"2026-12-02T23:59:59.500Z", "2026-12-03T00:00:00.500Z", "bcd"},
		{"2026-12-02T23:59:59.501Z", "2026-12-03T00:00:00.499Z", "c"},
		{"2026-12-03T00:00:00.500Z", "2026-12-03T00:00:00.500Z", "d"},
		{"", "2026-12-02", "ab"},
		{"2026-12-03", "", "cd"},
	} {
		what := fmt.Sprintf("from %q to %q", row.from, row.to)
		var log, kept, told string
		for line, err := range c.API.ExportLog(ctx, &outdoors.ExportLogParams{From: row.from, To: row.to}) {
			var m struct{ Data struct{ ID string } }
			must(t, 0, json.Unmarshal([]byte(must(t, line, err)), &m))
			log += m.Data.ID
		}
		equal(t, what+", the log", log, row.found)
		page, err := c.API.ListEvents(ctx, &outdoors.ListEventsParams{From: row.from, To: row.to})
		for _, e := range must(t, page, err).Items {
			told += *e.ID
		}
		equal(t, what+", the events", told, row.found)
		frames, err := c.API.ListStreamFrames(ctx, "cam-a", &outdoors.ListStreamFramesParams{From: row.from, To: row.to})
		for _, f := range must(t, frames, err).Items {
			kept += "abcd"[f.G : f.G+1]
		}
		equal(t, what+", the frames", kept, row.found)
	}
}

func TestPaths(t *testing.T) {
	fake := unit(t, &outdoorstest.Options{Paths: map[string][]With{visit17: {
		{"time": "2026-12-03T05:31:20Z", "x": 1}, {"time": "2026-12-03T05:31:21Z"}, {"time": "2026-12-03T05:31:22.5Z"}}}})
	points := func(path string) int {
		_, reply := get(t, fake, path)
		return len(reply["points"].([]any))
	}
	equal(t, "all", points("/visits/"+visit17+"/path"), 3)
	equal(t, "every 2 s", points("/visits/"+visit17+"/path?step=2"), 2)
	equal(t, "every second", points("/visits/"+visit17+"/path?step=1"), 3)
	equal(t, "the last one always", points("/visits/"+visit17+"/path?step=3"), 2)
	fake = unit(t, &outdoorstest.Options{Paths: map[string][]With{visit17: {
		{"time": "2026-12-03T05:31:20.000Z"}, {"time": "2026-12-03T05:31:20.001Z"},
		{"time": "2026-12-03T05:31:20.002Z"}, {"time": "2026-12-03T05:31:20.003Z"}}}})
	equal(t, "2.5 ms are 2, as the unit rounds them", points("/visits/"+visit17+"/path?step=0.0025"), 3)
	equal(t, "0.4 ms are none", points("/visits/"+visit17+"/path?step=0.0004"), 4)
	fake = unit(t, &outdoorstest.Options{Paths: map[string][]With{visit17: {
		{"time": "2026-12-03T05:31:20Z"}, {"time": "never"}, {"time": "2026-12-03T05:31:20.5Z"},
		{"time": "2026-12-03T05:31:21Z"}, {"time": "2026-12-03T05:31:25Z"}}}})
	equal(t, "after a point without a time, the next one", points("/visits/"+visit17+"/path?step=2"), 4)
	fake = outdoorstest.New(nil)
	fake.AddVisit(outdoorstest.MakeVisit("x", With{"place": "elsewhere", "end": nil}))
	_, reply := get(t, fake, "/visits/x/path")
	equal(t, "units", reply["units"], nil)
}

func TestWhatAFakeIsMadeFrom(t *testing.T) {
	items := func(stored int) int {
		_, reply := get(t, unit(t, &outdoorstest.Options{Stored: &stored}), "/visits?limit=200")
		return len(reply["items"].([]any))
	}
	equal(t, "some", items(3), 2)
	equal(t, "more than there are", items(1000), 19)
	_, err := outdoorstest.Open("nothing.ndjson", nil)
	equal(t, "no file", errors.Is(err, os.ErrNotExist), true)
	r, err := outdoors.DecodeRecording(strings.NewReader(`{"schema":"om3-record-1","time":"2026-12-03T05:00:00Z"}`))
	_, root := get(t, outdoorstest.New(&outdoorstest.Options{Recording: must(t, r, err)}), "/")
	equal(t, "time", root["time"], any("2026-12-03T05:00:00.000Z"))
	equal(t, "model", root["model"], nil)
	_, root = get(t, outdoorstest.New(&outdoorstest.Options{Recording: &outdoors.Recording{}}), "/")
	same(t, "unit", root["unit"], With{"id": "yard-unit", "name": "Yard unit"})
	_, root = get(t, outdoorstest.New(nil), "/")
	equal(t, "time", root["time"], any("2026-12-03T05:30:00.000Z"))
	same(t, "model", root["model"], With{"name": "fake-model", "version": "fake-model"})
}

func TestNumbersOfTheLog(t *testing.T) {
	fake := outdoorstest.New(nil)
	equal(t, "now", fake.Publish("now", With{"place": "weighbridge", "time": "2026-12-03T05:00:00Z", "objects": []any{}}), 0)
	equal(t, "odd", fake.Publish("odd", With{}), 0)
	equal(t, "visit", fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil)), 1)
	equal(t, "event", fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)), 2)
	equal(t, "nothing more", fake.Advance(), false)
	fake = unit(t, &outdoorstest.Options{Stored: outdoors.Ptr(71)})
	equal(t, "one more", fake.Advance(), true)
	equal(t, "nothing more", fake.Advance(), false)
}

func TestWhereALogGoesOn(t *testing.T) {
	fake := outdoorstest.New(nil)
	for n := 1; n <= 6; n++ {
		fake.Publish("event", outdoorstest.MakeEvent("stopped", With{"id": fmt.Sprint("e", n),
			"time": fmt.Sprintf("2026-12-03T05:0%d:00.000Z", n)}))
	}
	check := func(path, last, want string) {
		t.Helper()
		equal(t, path+" "+last, names(t, fake, "/live?kinds=event"+path, last), want)
	}
	check("", "", "hello")
	check("&since=2026-12-03T05:04:00Z", "", "hello event event event")
	check("&since=now", "", "hello event")
	check("&since=2026-12-04", "", "hello")
	check("", "4", "hello event event")
	check("&since=2026-12-03T05:01:00Z", "4", "hello event event")
	check("&since=2026-12-03T05:06:00Z", "4", "hello event event")
	check("", "99", "hello gap")
	check("", "0", "hello event event event event event event")
	fake.Forget(3)
	got, _ := events(t, fake, "/live?kinds=event", "2")
	same(t, "gap", []any{got[1].name, got[1].data}, []any{"gap", With{"missed": 1}})
	same(t, "hello", got[0].data, With{"boot": "fake-boot-1", "id": 6, "time": "2026-12-03T05:06:00.000Z",
		"replayed_from": "2026-12-03T05:06:00.000Z"})
	check("&since=2026-12-03T05:01:00Z", "", "hello gap event event event")
	check("&since=2026-12-03T05:04:00Z", "", "hello event event event")
	fake.Forget(99)
	check("&since=2026-12-03T05:04:00Z", "", "hello gap")
	fake.Forget(1)
	equal(t, "boot", fake.Boot(), "fake-boot-1")
	fake.Restart(false)
	equal(t, "boot", fake.Boot(), "fake-boot-2")
	equal(t, "numbers go on", fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)), 7)
	fake.Restart(true)
	equal(t, "boot", fake.Boot(), "fake-boot-3")
	equal(t, "numbers start over", fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)), 1)
	for boot, next := range map[string]string{"odd": "odd-2", "a-9": "a-10", "a-b-3": "a-b-4", "a-": "a--2", "-7": "-7-2", "7": "7-2"} {
		r, err := outdoors.DecodeRecording(strings.NewReader(`{"schema":"om3-record-1","boot":"` + boot + `"}`))
		fake = outdoorstest.New(&outdoorstest.Options{Recording: must(t, r, err)})
		fake.Restart(false)
		equal(t, boot, fake.Boot(), next)
	}
}

// TestHowAStreamIsWritten checks that only what the log keeps has a number.
func TestHowAStreamIsWritten(t *testing.T) {
	fake := outdoorstest.New(nil)
	n := 0
	fake.OnIdle(func() error {
		if n++; n == 1 {
			fake.Publish("now", With{"place": "weighbridge", "time": "2026-12-03T05:00:00Z", "objects": []any{}})
		} else {
			fake.Publish("event", outdoorstest.MakeEvent("stopped", nil))
		}
		return nil
	})
	fake.ByeAfter(3, "", "", 0)
	text, err := io.ReadAll(send(t, fake, "GET", "/api/v3/live", "").Body)
	var lines []string
	for _, line := range strings.Split(string(must(t, text, err)), "\n") {
		line, _, _ = strings.Cut(line, ": {")
		lines = append(lines, line)
	}
	equal(t, "lines", strings.Join(lines, "|"),
		"retry: 3000||event: hello|data||event: now|data||id: 1|event: event|data||event: bye|data||")
}

func TestAStreamInPieces(t *testing.T) {
	for chunk, most := range map[int]int{1: 1, 3: 3, 0: 13} {
		fake := outdoorstest.New(&outdoorstest.Options{Chunk: chunk})
		reply := send(t, fake, "GET", "/api/v3/live", "")
		piece := make([]byte, 1000)
		n, err := reply.Body.Read(piece)
		equal(t, fmt.Sprint(chunk), string(piece[:must(t, n, err)]), "retry: 3000\n\n"[:most])
		must(t, 0, reply.Body.Close())
	}
}

func TestWhatAStreamOfTheUnitIsAskedFor(t *testing.T) {
	none := &outdoorstest.Options{Stored: outdoors.Ptr(0)}
	kinds := map[string]bool{}
	for _, name := range strings.Fields(names(t, unit(t, none), "/live?stream=cam-c", "")) {
		kinds[name] = true
	}
	same(t, "kinds", kinds, With{"hello": true, "stream": true, "visit": true, "alignment": true, "event": true, "now": true})
	got, _ := events(t, unit(t, none), "/live?place=north-gate&kinds=event,alignment", "")
	equal(t, "how many", len(got) > 1, true)
	for _, e := range got[1:] {
		equal(t, e.name, e.data["place"], any("north-gate"))
	}
	got, _ = events(t, outdoorstest.New(nil), "/live?stream=cam-a&kinds=visit,alignment", "")
	same(t, "hello", got[0].data, With{"boot": "fake-boot-1", "id": 0, "time": "2026-12-03T05:30:00.000Z", "replayed_from": nil})
	equal(t, "nothing else", len(got), 1)

	fake := outdoorstest.New(nil)
	for _, stream := range []string{"cam-b", "cam-a"} {
		fake.Publish("event", outdoorstest.MakeEvent("crossed", With{"stream": stream, "time": "2026-12-03T05:32:00.000Z"}))
		fake.Publish("stream", With{"id": stream, "place": "weighbridge"})
	}
	got, _ = events(t, fake, "/live?stream=cam-a&since=2026-12-03", "")
	same(t, "hello", got[0].data["replayed_from"], "2026-12-03T00:00:00.000Z")
	var about []string
	for _, e := range got[1:] {
		about = append(about, e.name)
	}
	equal(t, "of one camera", strings.Join(about, " "), "now event stream")
	same(t, "of which", []any{got[2].data["stream"], got[3].data["id"]}, []string{"cam-a", "cam-a"})
}

func TestAStreamSinceAMomentStillToCome(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Publish("event", outdoorstest.MakeEvent("stopped", With{"id": "before"}))
	at, n := time.Date(2026, 12, 5, 2, 0, 0, 0, time.FixedZone("", 2*3600)), 0
	fake.OnIdle(func() error {
		if n++; n == 1 {
			equal(t, "number", fake.PublishAt(at, "event", outdoorstest.MakeEvent("stopped", With{"id": "after"})), 2)
		}
		return nil
	})
	got, _ := events(t, fake, "/live?kinds=event&since=2026-12-04", "")
	equal(t, "events", len(got), 2)
	same(t, "the one", got[1].data["id"], "after")
	log, err := io.ReadAll(send(t, fake, "GET", "/api/v3/export", "").Body)
	lines := strings.Split(strings.TrimSpace(string(must(t, log, err))), "\n")
	equal(t, "the log", strings.Contains(lines[len(lines)-1], `"time":"2026-12-05T00:00:00.000Z"`), true)
}

func TestMessagesThatComeWhenNothingIsLeft(t *testing.T) {
	fake := outdoorstest.New(nil)
	odd := outdoorstest.MakeVisit("weighbridge-V000001", nil)
	odd["cameras"] = nil
	toDo := []func(){
		func() {
			fake.Publish("now", With{"place": "weighbridge", "time": "2026-12-03T05:00:00Z", "objects": []any{}})
		},
		func() {
			fake.Publish("alignment", With{"place": "weighbridge", "state": "aligned",
				"streams": []any{With{"stream": "cam-a"}}})
		},
		func() { fake.Publish("stream", With{"id": "cam-b", "place": "weighbridge"}) },
		func() { fake.Publish("event", outdoorstest.MakeEvent("stopped", With{"stream": "cam-a"})) },
		func() { fake.Publish("visit", With{"visit": odd}) },
		func() { fake.CloseVisit(outdoorstest.MakeVisit("b", nil)) },
	}
	fake.OnIdle(func() error {
		if len(toDo) > 0 {
			toDo[0]()
			toDo = toDo[1:]
		}
		return nil
	})
	equal(t, "events", names(t, fake, "/live?stream=cam-a", ""), "hello now alignment event visit")
}

func TestLiveFramesWaitForMore(t *testing.T) {
	frames := camFrames(t)
	fake := unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": frames[:1]}})
	more := frames[1:3]
	fake.OnIdle(func() error {
		if len(more) > 0 {
			fake.AddFrame("cam-a", more[0])
			more = more[1:]
		}
		return nil
	})
	got, _ := events(t, fake, "/streams/cam-a/live", "")
	var numbers []any
	for _, e := range got[1:] {
		numbers = append(numbers, e.data["g"])
	}
	same(t, "frames", numbers, []int{26342, 26343})
	equal(t, "stored", func() int { status, _ := get(t, fake, "/streams/cam-a/frames/26343"); return status }(), 200)

	more = frames[1:3]
	fake.OnIdle(func() error {
		if len(more) > 0 {
			fake.AddFrame("cam-b", more[0])
			more = more[1:]
		}
		return nil
	})
	equal(t, "of a camera without any", names(t, fake, "/streams/cam-b/live", ""), "stream frame frame")
}

// numbersOf are the numbers of the frames of a page.
func numbersOf(t testing.TB, fake *outdoorstest.FakeUnit, path string) string {
	t.Helper()
	_, page := get(t, fake, path)
	var out []string
	for _, f := range page["items"].([]any) {
		out = append(out, fmt.Sprint(f.(With)["g"]))
	}
	return strings.Join(out, " ")
}

// numbered is a frame with another number, and another time when one is given.
func numbered(frame With, g int, at string) With {
	out := maps.Clone(frame)
	out["g"] = g
	if at != "" {
		out["time"] = at
	}
	return out
}

func TestOneFrame(t *testing.T) {
	frames := camFrames(t)
	fake := unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": frames[:3]}, StoredFrames: outdoors.Ptr(2)})
	number := func(g any) any {
		_, frame := get(t, fake, fmt.Sprint("/streams/cam-a/frames/", g))
		return frame["g"]
	}
	for n, want := range []any{frames[0]["g"], frames[1]["g"], nil} {
		equal(t, fmt.Sprint(n), number(int(frames[n]["g"].(float64))), want)
	}
	equal(t, "latest", number("latest"), frames[1]["g"])
	fake.AddFrame("cam-a", numbered(frames[0], 5, ""))
	fake.AddFrame("cam-a", numbered(frames[0], 6, ""))
	equal(t, "latest", number("latest"), any(6.0))
	equal(t, "all", numbersOf(t, fake, "/streams/cam-a/frames"), "26341 26342 5 6")
}

func TestFramesAsFarApartAsAsked(t *testing.T) {
	var frames []With
	for n := range 6 {
		frames = append(frames, numbered(camFrames(t)[0], n, fmt.Sprintf("2026-12-03T05:30:0%d.000Z", n)))
	}
	fake := unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": frames}})
	equal(t, "every 2 s", numbersOf(t, fake, "/streams/cam-a/frames?every=2"), "0 2 4")
	for len(frames) < 60 {
		frames = append(frames, numbered(frames[0], len(frames), ""))
	}
	fake = unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": frames}})
	equal(t, "a page", len(strings.Fields(numbersOf(t, fake, "/streams/cam-a/frames"))), 50)
}

func TestPagesStayWithinTheInterval(t *testing.T) {
	frames := camFrames(t)
	for g, f := range frames {
		frames[g] = numbered(f, g, "")
	}
	fake := unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": frames}})
	for _, path := range []string{"/events?from=2026-12-03T05:20:00Z&to=2026-12-03T05:40:00Z",
		fmt.Sprint("/streams/cam-a/frames?to=", frames[20]["time"])} {
		_, whole := get(t, fake, path+"&limit=200")
		_, page := get(t, fake, path+"&limit=2")
		items, n := page["items"].([]any), 0
		for page["next"] != nil {
			_, page = get(t, fake, fmt.Sprint(path, "&limit=2&cursor=", page["next"]))
			items = append(items, page["items"].([]any)...)
			n++
		}
		same(t, path, items, whole["items"])
		equal(t, "several pages", n > 2, true)
	}
}

func TestWhatAReplyIs(t *testing.T) {
	fake := unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": camFrames(t)[:3]}})
	for path, kind := range map[string]string{"/live": "text/event-stream", "/streams/cam-a/live": "text/event-stream",
		"/export": "application/x-ndjson", "/visits/" + visit17 + "/picture": "image/jpeg",
		"/streams/cam-a/picture": "image/jpeg", "/": "application/json", "/visits?color=red": "application/json"} {
		reply := send(t, fake, "GET", "/api/v3"+path, "")
		equal(t, path, reply.Header.Get("Content-Type"), kind)
		must(t, 0, reply.Body.Close())
	}
	text, err := io.ReadAll(send(t, fake, "GET", "/api/v3/export?from=2026-12-03T05:00:00Z&to=2026-12-03T06:00:00Z", "").Body)
	head, _, _ := strings.Cut(string(must(t, text, err)), "\n")
	var header With
	must(t, 0, json.Unmarshal([]byte(head), &header))
	same(t, "an export", []any{header["from"], header["to"]}, []string{"2026-12-03T05:00:00.000Z", "2026-12-03T06:00:00.000Z"})
}

func TestABusyUnitSaysWhenToComeBack(t *testing.T) {
	for want, retry := range map[string]*int64{"": nil, "1": outdoors.Ptr(int64(0)), "1 ": outdoors.Ptr(int64(1)),
		"1  ": outdoors.Ptr(int64(1000)), "2": outdoors.Ptr(int64(1001)), "12": outdoors.Ptr(int64(12_000))} {
		fake := outdoorstest.New(nil)
		fake.Fail("listVisits", outdoorstest.Failure{Status: 429, Code: "busy", RetryMS: retry})
		equal(t, "seconds", send(t, fake, "GET", "/api/v3/visits", "").Header.Get("Retry-After"), strings.TrimSpace(want))
		fake.Fail("listVisits", outdoorstest.Failure{Status: 429, Code: "busy", RetryMS: retry})
		status, reply := get(t, fake, "/visits")
		equal(t, "status", status, 429)
		same(t, "milliseconds", reply["error"].(With)["retry_ms"], retry)
	}
}

func TestLiveFrames(t *testing.T) {
	fake := unit(t, &outdoorstest.Options{Frames: map[string][]With{"cam-a": camFrames(t)[:3]},
		StoredFrames: outdoors.Ptr(1)})
	equal(t, "frames", names(t, fake, "/streams/cam-a/live?layers=raw", ""), "stream frame frame")
	equal(t, "none", names(t, fake, "/streams/cam-b/live", ""), "stream")
	_, frame := get(t, fake, "/streams/cam-a/frames/latest?layers=raw")
	equal(t, "raw", frame["raw"] != nil, true)
	_, frame = get(t, fake, "/streams/cam-a/frames/latest")
	_, has := frame["raw"]
	equal(t, "without raw", has, false)
}

func TestStreamsThatBreak(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.BreakAfter(1, "", 0)
	fake.ByeAfter(1, "", "shutdown", 0)
	got, err := events(t, fake, "/live", "")
	equal(t, "broken", fmt.Sprint(len(got), err), "1 the connection broke")
	got, err = events(t, fake, "/live", "")
	same(t, "the last", []any{got[1].name, got[1].data, err}, []any{"bye", With{"reason": "shutdown"}, nil})
	own := errors.New("my own")
	fake.OnIdle(func() error { return own })
	_, err = events(t, fake, "/live", "")
	equal(t, "what OnIdle says", errors.Is(err, own), true)
	fake.Inject("event: odd\ndata: {}\n\n", 1, "")
	got, _ = events(t, fake, "/live", "")
	equal(t, "injected", len(got) == 2 && got[1].name == "odd", true)
}

func TestWhatATestGivesMustBeRight(t *testing.T) {
	fake := outdoorstest.New(nil)
	for want, call := range map[string]func(){
		`outdoorstest: no operation "nothing"`:           func() { fake.Fail("nothing", outdoorstest.Failure{}) },
		`outdoorstest: no operation "nowhere"`:           func() { fake.BreakAfter(1, "nowhere", 0) },
		"outdoorstest: decode: Visit: no time 'start'":   func() { fake.CloseVisit(With{}) },
		"outdoorstest: decode: Event: no time 'time'":    func() { fake.Publish("event", With{"kind": "stopped"}) },
		"outdoorstest: decode: Frame: no 'stream'":       func() { fake.AddFrame("cam-a", With{}) },
		"outdoorstest: json: unsupported type: chan int": func() { fake.Publish("odd", With{"x": make(chan int)}) },
	} {
		func() {
			defer func() { equal(t, "panic", fmt.Sprint(recover()), want) }()
			call()
		}()
	}
}

func TestRepliesOfATest(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Fail("getRoot", outdoorstest.Failure{RetryMS: outdoors.Ptr(int64(1500)), Times: 2})
	for range 2 {
		reply := send(t, fake, "GET", "/api/v3/", "")
		equal(t, "refused", fmt.Sprint(reply.StatusCode, reply.Header.Get("Retry-After")), "5032")
		text, err := io.ReadAll(reply.Body)
		equal(t, "body", string(must(t, text, err)),
			`{"error":{"code":"not_ready","field":null,"message":"the unit is starting","retry_ms":1500}}`)
	}
	fake.Reply("getRoot", &http.Response{StatusCode: 418, Body: http.NoBody})
	reply := send(t, fake, "GET", "/api/v3/", "")
	equal(t, "own", fmt.Sprint(reply.StatusCode, reply.Header.Get("X-OM3-Boot")), "418fake-boot-1")
	fake.Disconnect("getRoot", 0)
	req, err := http.NewRequest("GET", "http://fake/api/v3/", nil)
	_, err = fake.RoundTrip(must(t, req, err))
	equal(t, "no unit", fmt.Sprint(err), "connection refused")
	reply, err = fake.RoundTrip(req)
	equal(t, "and then", must(t, reply, err).StatusCode, 200)
	ended, cancel := context.WithCancel(ctx)
	cancel()
	_, err = fake.RoundTrip(req.WithContext(ended))
	equal(t, "an ended request", errors.Is(err, context.Canceled), true)
}

func TestAStreamEndsWithItsRequest(t *testing.T) {
	for _, chunk := range []int{0, 1} {
		fake := unit(t, &outdoorstest.Options{Chunk: chunk})
		ended, cancel := context.WithCancel(ctx)
		req, err := http.NewRequestWithContext(ended, "GET", "http://fake/api/v3/live", nil)
		reply, err := fake.RoundTrip(must(t, req, err))
		must(t, reply, err)
		piece := make([]byte, 100)
		n, err := reply.Body.Read(piece)
		equal(t, "a piece", err == nil && n > 0, true)
		equal(t, "open", fake.OpenStreams(), 1)
		cancel()
		text, err := io.ReadAll(reply.Body)
		equal(t, "ended", errors.Is(err, context.Canceled), true)
		must(t, 0, reply.Body.Close())
		equal(t, "open", fake.OpenStreams(), 0)
		_, err = reply.Body.Read(piece)
		equal(t, fmt.Sprint("closed", len(text)), errors.Is(err, http.ErrBodyReadAfterClose), true)
	}
}

func TestTheFakeClock(t *testing.T) {
	clock := outdoorstest.New(nil).Time
	equal(t, "wait", clock.Sleep(ctx, time.Hour), nil)
	ended, cancel := context.WithCancel(ctx)
	cancel()
	equal(t, "ended", errors.Is(clock.Sleep(ended, time.Minute), context.Canceled), true)
	same(t, "waits", clock.Slept(), []time.Duration{time.Hour, time.Minute})
}

// TestTheUsualVisitAndEvent checks all of them, word for word.
func TestTheUsualVisitAndEvent(t *testing.T) {
	same(t, "a visit", outdoorstest.MakeVisit("v", nil), json.RawMessage(`{"id": "v", "place": "weighbridge",
		"kind": "vehicle", "state": "closed", "merged_into": null, "start": "2026-12-03T05:31:20.000Z",
		"end": "2026-12-03T05:34:02.000Z", "duration_s": 162, "type": "semi_trailer", "label": "Semi-trailer",
		"type_sure": 0.95, "description": null, "colors": {"cab": null, "body": null}, "trailers": null,
		"arrived": {"time": "2026-12-03T05:31:20.000Z", "seen": true, "edge": "left", "stream": "cam-a", "load": null},
		"left": {"time": "2026-12-03T05:34:02.000Z", "seen": true, "edge": "right", "stream": "cam-a", "load": null},
		"load": null, "load_change": null, "cargo": null, "stops": [], "zones": [], "gates": [], "cameras":
		[{"stream": "cam-a", "start": "2026-12-03T05:31:20.000Z", "end": "2026-12-03T05:34:02.000Z", "tracks": ["v1"],
		"share": 1}], "path_m": null, "top_speed_mps": null, "complete": true, "doubts": [], "person": null,
		"source": "unit", "model": null, "picture": false, "rev": 1}`))
	same(t, "a person", outdoorstest.MakeVisit("v", With{"end": nil, "doubts": []string{"gap", "early"},
		"cameras": []string{"a", "b"}, "kind": "person", "type": nil, "place": "p"}), json.RawMessage(`{"id": "v",
		"place": "p", "kind": "person", "state": "open", "merged_into": null, "start": "2026-12-03T05:31:20.000Z",
		"end": null, "duration_s": 0, "type": null, "label": "Vehicle", "type_sure": null, "description": null,
		"colors": {"cab": null, "body": null}, "trailers": null, "arrived": {"time": "2026-12-03T05:31:20.000Z",
		"seen": true, "edge": "left", "stream": "a", "load": null}, "left": null, "load": null, "load_change": null,
		"cargo": null, "stops": [], "zones": [], "gates": [], "cameras": [{"stream": "a",
		"start": "2026-12-03T05:31:20.000Z", "end": "2026-12-03T05:31:20.000Z", "tracks": ["v1"], "share": 1},
		{"stream": "b", "start": "2026-12-03T05:31:20.000Z", "end": "2026-12-03T05:31:20.000Z", "tracks": ["v1"],
		"share": 1}], "path_m": null, "top_speed_mps": null, "complete": false, "doubts":
		[{"code": "gap", "text": "it was out of sight for over 10 s"}, {"code": "early", "text": "early"},
		{"code": "still_here", "text": "it has not left yet"}], "person": null, "source": "unit", "model": null,
		"picture": false, "rev": 1}`))
	same(t, "an event", outdoorstest.MakeEvent("stopped", nil), json.RawMessage(`{"place": "weighbridge",
		"id": "weighbridge-V000001-stopped-2026-12-03T05:32:00.000Z", "time": "2026-12-03T05:32:00.000Z",
		"visit": "weighbridge-V000001", "object": "weighbridge-V000001", "kind": "stopped", "zone": null, "gate": null,
		"stream": null, "text": "stopped", "data": {}}`))
	same(t, "another", outdoorstest.MakeEvent("left", With{"visit": nil, "place": "p", "gate": "g", "text": nil}),
		json.RawMessage(`{"id": "p-left-2026-12-03T05:32:00.000Z", "time": "2026-12-03T05:32:00.000Z", "place": "p",
		"visit": null, "object": null, "kind": "left", "zone": null, "gate": "g", "stream": null, "text": null, "data": {}}`))
}

func TestAPersonIsOfTheTypeHuman(t *testing.T) {
	for want, with := range map[string]With{
		"human Person":  {"kind": "person"},
		"<nil> Vehicle": {"kind": "person", "type": nil},
		"car Car":       {"kind": "person", "type": "car"},
	} {
		v := outdoorstest.MakeVisit("p", with)
		equal(t, "type", fmt.Sprint(v["type"], " ", v["label"]), want)
	}
}

func TestVisitsAndEventsToTestWith(t *testing.T) {
	open := outdoorstest.MakeVisit("v", With{"end": nil, "cameras": []string{}, "type": nil})
	equal(t, "open", fmt.Sprintln(open["state"], open["label"], open["duration_s"], open["end"], open["left"]),
		"open Vehicle 0 <nil> <nil>\n")
	same(t, "doubts", open["doubts"], []any{With{"code": "still_here",
		"text": open["doubts"].([]any)[0].(With)["text"]}})
	same(t, "arrived", open["arrived"], With{"time": "2026-12-03T05:31:20.000Z", "seen": true, "edge": "left",
		"stream": nil, "load": nil})
	odd := outdoorstest.MakeVisit("v", With{"start": "soon", "doubts": []string{"gap", "odd"}, "type": "odd"})
	equal(t, "odd", fmt.Sprintln(odd["duration_s"], odd["complete"], odd["label"], odd["type_sure"]), "<nil> false Vehicle 0.95\n")
	same(t, "doubt", odd["doubts"].([]any)[1], With{"code": "odd", "text": "odd"})
	closed := outdoorstest.MakeVisit("v", With{"doubts": []string{"stitched"}, "cameras": []string{"a", "b"}, "rev": 3})
	equal(t, "a note leaves it complete", fmt.Sprintln(closed["complete"], closed["rev"], closed["duration_s"]), "true 3 162\n")
	same(t, "left", closed["left"], With{"time": "2026-12-03T05:34:02.000Z", "seen": true, "edge": "right",
		"stream": "b", "load": nil})
	own := outdoorstest.MakeVisit("v", With{"cameras": []any{With{"stream": "x"}}, "doubts": []any{With{"code": "c"}},
		"state": "merged"})
	same(t, "the API's own forms", []any{own["cameras"], own["doubts"], own["state"], own["complete"]},
		[]any{[]any{With{"stream": "x"}}, []any{With{"code": "c"}}, "merged", false})
	for given, want := range map[any]string{90.5: "2026-12-03T05:32:50.500Z", 60: "2026-12-03T05:32:20.000Z",
		"x": "2026-12-03T05:31:20.000Z"} {
		v := outdoorstest.MakeVisit("v", With{"end": nil, "duration_s": given})
		same(t, "seen until", v["cameras"].([]any)[0].(With)["end"], want)
		equal(t, "stay", v["duration_s"], given)
	}
	const start, end = "2026-12-03T05:00:00Z", "2026-12-03T05:10:00Z"
	whole := outdoorstest.MakeVisit("v", With{"start": start, "end": end, "cameras": []string{"a", "b"}})
	same(t, "both ends", []any{whole["arrived"], whole["left"], whole["duration_s"]}, []any{
		With{"time": start, "seen": true, "edge": "left", "stream": "a", "load": nil},
		With{"time": end, "seen": true, "edge": "right", "stream": "b", "load": nil}, 600})
	equal(t, "label", outdoorstest.MakeVisit("v", nil)["label"], any("Semi-trailer"))
	equal(t, "open and odd", outdoorstest.MakeVisit("v", With{"start": "soon", "end": nil})["duration_s"], nil)

	equal(t, "event", outdoorstest.MakeEvent("stopped", With{"visit": nil})["id"],
		any("weighbridge-stopped-2026-12-03T05:32:00.000Z"))
	equal(t, "event", outdoorstest.MakeEvent("stream_down", With{"id": "e", "zone": "scale"})["text"], any("stream down"))
	with := With{"type": "car"}
	outdoorstest.MakeVisit("v", with)
	outdoorstest.MakeEvent("stopped", with)
	same(t, "what is given is left as it is", with, With{"type": "car"})
}

func TestTheFakeWithAClient(t *testing.T) {
	fake := outdoorstest.New(&outdoorstest.Options{Chunk: 3})
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	fake.Disconnect("listVisits", 0)
	c, err := outdoors.NewClient("http://fake", fake.Options())
	must(t, c, err)
	n := 0
	for v, err := range c.Visits(ctx, nil) {
		n++
		equal(t, "visit", must(t, v, err).ID, "weighbridge-V000001")
	}
	equal(t, "how many", n, 1)
	fake.Reply("getRoot", outdoorstest.JSONReply(200, With{"api": "other"}))
	root, err := c.API.GetRoot(ctx)
	equal(t, "reply", *must(t, root, err).API, "other")
	_, err = c.API.GetFrame(ctx, "cam-a", &outdoors.GetFrameParams{G: outdoors.Ptr(int64(5))})
	equal(t, "frame", outdoors.AsError(err).Code, outdoors.CodeNoData)
	equal(t, "waits", len(fake.Time.Slept()), 1)
}

// TestGoroutinesUseTheFakeToo checks that UseFake is for all goroutines, and that what it gives ends it.
func TestGoroutinesUseTheFakeToo(t *testing.T) {
	fake, other := outdoorstest.New(nil), outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	seen := make(chan int)
	work := func() {
		y, err := outdoors.NewYard("", nil)
		if err != nil {
			seen <- -1
			return
		}
		visits, _ := y.Visits(ctx, nil)
		seen <- len(visits)
	}
	endOther := outdoorstest.UseFake(other)
	end := outdoorstest.UseFake(fake)
	go work()
	equal(t, "the last one", <-seen, 1)
	end()
	go work()
	equal(t, "the one before", <-seen, 0)
	endOther()
	equal(t, "requests", fmt.Sprint(len(fake.Requests()), len(other.Requests())), "3 3")
}

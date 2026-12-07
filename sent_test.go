package pdiggeroutdoors_test

import (
	"iter"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// Every call is given all it takes, and everything must arrive at the unit.

// filled checks that no field was forgotten.
func filled[T any](t *testing.T, o *T) *T {
	t.Helper()
	v := reflect.ValueOf(o).Elem()
	for i := range v.NumField() {
		if v.Field(i).IsZero() {
			t.Errorf("%s: %s is not given", v.Type(), v.Type().Field(i).Name)
		}
	}
	return o
}

func errOf[T any](_ T, err error) error { return err }

func endOf[T any](items iter.Seq2[T, error]) error {
	_, err := collect(items)
	return err
}

type params = map[string]string

// queryOf are the parameters of a request, each of them given once.
func queryOf(t *testing.T, u *url.URL) params {
	t.Helper()
	out := params{}
	for name, values := range u.Query() {
		equal(t, name, len(values), 1)
		out[name] = values[0]
	}
	return out
}

func with(a params, more ...params) params {
	out := params{}
	for _, part := range append([]params{a}, more...) {
		for k, v := range part {
			out[k] = v
		}
	}
	return out
}

func TestAnOperationSendsAllItIsGiven(t *testing.T) {
	var sent []*http.Request
	c, err := outdoors.NewClient("http://unit/prefix", &outdoors.Options{
		Transport: refusing(func(r *http.Request) (*http.Response, error) {
			sent = append(sent, r)
			return outdoorstest.JSONReply(404, With{"error": With{"code": "not_found"}}), nil
		})})
	api := must(t, c, err).API
	span := params{"from": "-1h", "to": "2026-12-03"}
	seen := params{"kind": "vehicle", "zone": "z 1", "min_s": "2.5"}
	paged := params{"order": "desc", "limit": "7", "cursor": "a+b="}
	of := params{"place": "p", "stream": "s"}
	half, two, seven, sixty := 0.4, 2.0, 7, 60
	calls := map[string]struct {
		err   error
		path  string
		query params
	}{
		"GetRoot":     {errOf(api.GetRoot(ctx)), "/", nil},
		"GetOpenAPI":  {errOf(api.GetOpenAPI(ctx)), "/openapi.json", nil},
		"GetHealth":   {errOf(api.GetHealth(ctx)), "/health", nil},
		"GetMetrics":  {errOf(api.GetMetrics(ctx)), "/metrics", nil},
		"ListStreams": {errOf(api.ListStreams(ctx, filled(t, &outdoors.ListStreamsParams{Place: "p", Kind: "camera"}))), "/streams", params{"place": "p", "kind": "camera"}},
		"GetStream":   {errOf(api.GetStream(ctx, "a/b c")), "/streams/a%2Fb%20c", nil},
		"ListStreamFrames": {errOf(api.ListStreamFrames(ctx, "a/b", filled(t, &outdoors.ListStreamFramesParams{
			From: "-1h", To: "2026-12-03", Limit: &seven, Cursor: "a+b=", Layers: []string{"clean", "raw"}, Every: &half}))),
			"/streams/a%2Fb/frames", with(span, params{"limit": "7", "cursor": "a+b=", "layers": "clean,raw", "every": "0.4"})},
		"GetFrame": {errOf(api.GetFrame(ctx, "a/b", filled(t, &outdoors.GetFrameParams{G: outdoors.Ptr(int64(5)),
			Layers: []string{"raw"}}))), "/streams/a%2Fb/frames/5", params{"layers": "raw"}},
		"StreamFrames": {endOf(api.StreamFrames(ctx, "a/b", filled(t, &outdoors.StreamFramesParams{
			Layers: []string{"raw"}, MaxS: &sixty}))), "/streams/a%2Fb/live", params{"layers": "raw", "max_s": "60"}},
		"GetStreamPicture": {errOf(api.GetStreamPicture(ctx, "a/b", filled(t, &outdoors.GetStreamPictureParams{At: "now"}))),
			"/streams/a%2Fb/picture", params{"at": "now"}},
		"ListPlaces": {errOf(api.ListPlaces(ctx)), "/places", nil},
		"GetPlace":   {errOf(api.GetPlace(ctx, "a/b")), "/places/a%2Fb", nil},
		"GetNow": {errOf(api.GetNow(ctx, "a/b", filled(t, &outdoors.GetNowParams{At: "-5m", Kind: "person"}))),
			"/places/a%2Fb/now", params{"at": "-5m", "kind": "person"}},
		"GetAlignment": {errOf(api.GetAlignment(ctx, "a/b")), "/places/a%2Fb/alignment", nil},
		"ListVisits": {errOf(api.ListVisits(ctx, filled(t, &outdoors.ListVisitsParams{Place: "p", Stream: "s",
			Kind: "vehicle", Type: "car", Load: "none", State: "open", Zone: "z 1", Complete: outdoors.Ptr(false),
			MinS: outdoors.Ptr(2.5), From: "-1h", To: "2026-12-03", Order: "desc", Limit: &seven, Cursor: "a+b="}))), "/visits",
			with(of, span, seen, paged, params{"type": "car", "load": "none", "state": "open", "complete": "false"})},
		"GetVisit": {errOf(api.GetVisit(ctx, "a/b")), "/visits/a%2Fb", nil},
		"GetVisitPath": {errOf(api.GetVisitPath(ctx, "a/b", filled(t, &outdoors.GetVisitPathParams{Step: &two}))),
			"/visits/a%2Fb/path", params{"step": "2"}},
		"GetVisitPicture": {errOf(api.GetVisitPicture(ctx, "a/b", filled(t, &outdoors.GetVisitPictureParams{When: "left"}))),
			"/visits/a%2Fb/picture", params{"when": "left"}},
		"ListEvents": {errOf(api.ListEvents(ctx, filled(t, &outdoors.ListEventsParams{Place: "p", Stream: "s", Visit: "v",
			Kind: "left", From: "-1h", To: "2026-12-03", Order: "desc", Limit: &seven, Cursor: "a+b="}))), "/events",
			with(of, span, paged, params{"visit": "v", "kind": "left"})},
		"GetCounts": {errOf(api.GetCounts(ctx, filled(t, &outdoors.GetCountsParams{Place: "p", Kind: "vehicle",
			Zone: "z 1", MinS: outdoors.Ptr(2.5), From: "-1h", To: "2026-12-03", Bucket: "day"}))), "/counts",
			with(span, seen, params{"place": "p", "bucket": "day"})},
		"Live": {endOf(api.Live(ctx, filled(t, &outdoors.LiveParams{Place: "p", Stream: "s", Kinds: []string{"visit", "now"},
			Since: "-1h", MaxS: &sixty, LastEventID: outdoors.Ptr(int64(5))}))), "/live",
			with(of, params{"kinds": "visit,now", "since": "-1h", "max_s": "60"})},
		"ExportLog": {endOf(api.ExportLog(ctx, filled(t, &outdoors.ExportLogParams{Place: "p", From: "-1h",
			To: "2026-12-03", Kinds: []string{"event"}}))), "/export", with(span, params{"place": "p", "kinds": "event"})},
	}
	equal(t, "operations", len(calls), reflect.TypeFor[*outdoors.API]().NumMethod())
	equal(t, "requests", len(sent), len(calls))
	byPath := map[string]*http.Request{}
	for _, r := range sent {
		byPath[r.URL.EscapedPath()] = r
	}
	for name, c := range calls {
		fails(t, c.err, outdoors.CodeNotFound)
		r := byPath["/prefix/api/v3"+c.path]
		if r == nil {
			t.Errorf("%s: no request for %s", name, c.path)
			continue
		}
		equal(t, name, r.Method, "GET")
		same(t, name, queryOf(t, r.URL), with(c.query))
		last := map[bool]string{true: "5", false: ""}[name == "Live"]
		equal(t, name, r.Header.Get("Last-Event-ID"), last)
	}
}

func TestACallPassesOnAllItIsGiven(t *testing.T) {
	span := params{"from": "-1h", "to": "2026-12-03"}
	seen := params{"kind": "vehicle", "zone": "z 1", "min_s": "2.5"}
	of := params{"place": "p", "stream": "s"}
	pages := params{"order": "desc", "limit": "200"}
	half, none := 0.5, 0
	type C = *outdoors.OutdoorsClient
	calls := map[string]struct {
		call  func(C) error
		path  string
		query params
	}{
		"Live": {func(c C) error {
			return endOf(c.Live(ctx, &outdoors.LiveOptions{Place: "p", Stream: "s", Kinds: []string{"now", "visit"}, Since: "-1h",
				MaxReconnects: &none}))
		}, "/live", with(of, params{"kinds": "now,visit", "since": "-1h"})},
		"Follow": {func(c C) error {
			return endOf(c.Follow(ctx, filled(t, &outdoors.FollowVisitsOptions{Place: "p", Stream: "s", Kind: "person", Zone: "z",
				Since: "-1h", MaxReconnects: &none})))
		}, "/visits", with(of, params{"kind": "person", "state": "closed", "zone": "z", "from": "-1h", "order": "asc",
			"limit": "200"})},
		"Watch": {func(c C) error {
			return endOf(c.Watch(ctx, "p", filled(t, &outdoors.WatchOptions{Kind: "person", Stream: "s"})))
		}, "/live", params{"place": "p", "kinds": "now"}},
		"WaitFor": {func(c C) error {
			return errOf(c.WaitFor(ctx, "left", filled(t, &outdoors.WaitOptions{Place: "p", Stream: "s",
				Kinds: []string{"event", "visit"}, Since: "-1h", Timeout: time.Hour})))
		}, "/live", with(of, params{"kinds": "event,visit", "since": "-1h"})},
		"WaitForFunc": {func(c C) error {
			return errOf(c.WaitForFunc(ctx, func(outdoors.Message) bool { return true }, &outdoors.WaitOptions{Stream: "s"}))
		}, "/live", params{"stream": "s"}},
		"Visits": {func(c C) error {
			return endOf(c.Visits(ctx, &outdoors.VisitFilter{Place: "p", Stream: "s", Kind: "vehicle", Type: "car", Load: "none",
				State: "open", Zone: "z 1", Complete: outdoors.Ptr(false), MinS: outdoors.Ptr(2.5), Since: "-1h",
				Until: "2026-12-03", Order: "desc"}))
		}, "/visits", with(of, span, seen, pages, params{"type": "car", "load": "none", "state": "open", "complete": "false"})},
		"Events": {func(c C) error {
			return endOf(c.Events(ctx, filled(t, &outdoors.EventFilter{Place: "p", Stream: "s", Visit: "v", Kind: "left",
				Since: "-1h", Until: "2026-12-03", Order: "desc", Limit: outdoors.Ptr(300)})))
		}, "/events", with(of, span, pages, params{"visit": "v", "kind": "left"})},
		"Path": {func(c C) error {
			return errOf(c.Path(ctx, "v", filled(t, &outdoors.GetVisitPathParams{Step: &half})))
		}, "/visits/v/path", params{"step": "0.5"}},
		"Export": {func(c C) error {
			return endOf(c.Export(ctx, filled(t, &outdoors.ExportOptions{Place: "p", Since: "-1h", Until: "2026-12-03",
				Kinds: []string{"event", "visit"}})))
		}, "/export", with(span, params{"place": "p", "kinds": "event,visit"})},
		"Save": {func(c C) error {
			return errOf(c.Save(ctx, filepath.Join(t.TempDir(), "x.ndjson"), filled(t, &outdoors.ExportOptions{Place: "p",
				Since: "-1h", Until: "2026-12-03", Kinds: []string{"event"}})))
		}, "/export", with(span, params{"place": "p", "kinds": "event"})},
		"Streams.List": {func(c C) error {
			return errOf(c.Streams.List(ctx, filled(t, &outdoors.ListStreamsParams{Place: "p", Kind: "camera"})))
		}, "/streams", params{"place": "p", "kind": "camera"}},
		"Streams.Frames": {func(c C) error {
			return endOf(c.Streams.Frames(ctx, "s", filled(t, &outdoors.FramesOptions{Since: "-1h", Layers: []string{"raw"},
				Every: &half, NoResume: true, MaxReconnects: &none})))
		}, "/streams/s/frames", params{"from": "-1h", "layers": "raw", "every": "0.5", "limit": "200"}},
		"Streams.History": {func(c C) error {
			return endOf(c.Streams.History(ctx, "s", filled(t, &outdoors.HistoryOptions{Since: "-1h", Until: "2026-12-03",
				Layers: []string{"raw"}, Every: &half, Limit: outdoors.Ptr(7)})))
		}, "/streams/s/frames", with(span, params{"layers": "raw", "every": "0.5", "limit": "7"})},
		"Streams.Packets": {func(c C) error {
			return endOf(c.Streams.Packets(ctx, "s", filled(t, &outdoors.PacketsOptions{Since: "-1h", NoResume: true,
				MaxReconnects: &none})))
		}, "/streams/s/frames", params{"from": "-1h", "layers": "clean,raw", "limit": "200"}},
		"Streams.Picture": {func(c C) error {
			return errOf(c.Streams.Picture(ctx, "s", filled(t, &outdoors.GetStreamPictureParams{At: "-5m"})))
		}, "/streams/s/picture", params{"at": "-5m"}},
	}
	methods := reflect.TypeFor[C]().NumMethod() + reflect.TypeFor[*outdoors.Streams]().NumMethod()
	equal(t, "calls (without Close, Names, Record and URL)", len(calls), methods-4)
	for name, call := range calls {
		var last *http.Request
		c, err := outdoors.NewClient("http://unit", &outdoors.Options{
			Transport: refusing(func(r *http.Request) (*http.Response, error) {
				last = r
				path := strings.TrimPrefix(r.URL.Path, "/api/v3")
				switch {
				case r.URL.RawQuery == "" && (path == "/places" || path == "/streams"):
					return outdoorstest.JSONReply(200, With{"items": []any{}}), nil
				case name == "Follow" && path == "/live":
					same(t, "the first connection", queryOf(t, r.URL), with(of, params{"kinds": "visit"}))
					return body(200, "text/event-stream",
						"event: hello\ndata: {\"id\": 1, \"time\": \"2026-12-03T05:00:00Z\"}\n\n"), nil
				}
				return outdoorstest.JSONReply(404, With{"error": With{"code": "x"}}), nil
			})})
		fails(t, call.call(must(t, c, err)), "x")
		equal(t, name, last.URL.Path, "/api/v3"+call.path)
		same(t, name, queryOf(t, last.URL), call.query)
	}
}

func TestARecordingIsOfWhatWasAskedFor(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("v", nil))
	o := &outdoors.RecordOptions{Duration: time.Hour, Messages: outdoors.Ptr(1), Place: "weighbridge", Stream: "cam-a",
		Kinds: []string{"visit", "now"}, Since: "-1h"}
	saved, err := clientOf(t, fake).Record(ctx, filepath.Join(t.TempDir(), "x.ndjson"), filled(t, o))
	equal(t, "messages", must(t, saved, err).Messages, 1)
	same(t, "asked", requests(fake, "live")[0].Params,
		params{"place": "weighbridge", "stream": "cam-a", "kinds": "visit,now", "since": "-1h"})
}

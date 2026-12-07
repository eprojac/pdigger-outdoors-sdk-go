package pdiggeroutdoors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// body is a reply with a text.
func body(status int, kind, text string) *http.Response {
	header := http.Header{}
	if kind != "" {
		header.Set("Content-Type", kind)
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(text))}
}

// numbers are the numbers of frames.
func numbers(frames []*outdoors.Frame) string {
	var out []string
	for _, f := range frames {
		out = append(out, fmt.Sprint(f.G))
	}
	return strings.Join(out, " ")
}

// fromTo are the numbers from lo to hi.
func fromTo(lo, hi int) string {
	var out []string
	for n := lo; n <= hi; n++ {
		out = append(out, fmt.Sprint(n))
	}
	return strings.Join(out, " ")
}

// frameUnit is a fake unit with the frames of cam-a, of which so many are stored.
func frameUnit(t testing.TB, stored int) *outdoorstest.FakeUnit {
	t.Helper()
	return yardUnit(t, &outdoorstest.Options{Frames: map[string][]map[string]any{"cam-a": camFrames(t)},
		StoredFrames: &stored})
}

// list gives a list that must come without an error.
func list[T any](t testing.TB, items []T, err error) []T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestEveryOperation(t *testing.T) {
	fake := frameUnit(t, 20)
	api := clientOf(t, fake).API
	seen := func() string { r := fake.Requests(); return short(r[len(r)-1].Params) }

	root, err := api.GetRoot(ctx)
	equal(t, "boot", *must(t, root, err).Boot, fake.Boot())
	document, err := api.GetOpenAPI(ctx)
	equal(t, "paths", len(must(t, document, err)["paths"].(map[string]any)), 22)
	health, err := api.GetHealth(ctx)
	equal(t, "health", *must(t, health, err).Status, "ok")
	metrics, err := api.GetMetrics(ctx)
	equal(t, "metrics", must(t, metrics, err).Items[0].Name, "outdoors_visits")
	streams, err := api.ListStreams(ctx, &outdoors.ListStreamsParams{Place: "weighbridge", Kind: "camera"})
	equal(t, "streams", streamIDs(list(t, streams, err)), "cam-a cam-b cam-c")
	stream, err := api.GetStream(ctx, "cam-a")
	equal(t, "stream", *must(t, stream, err).Name, "Gatehouse")

	ask := &outdoors.ListStreamFramesParams{From: "2026-12-03T06:57:00Z", To: "now", Limit: outdoors.Ptr(5),
		Every: outdoors.Ptr(0.5)}
	frames, err := api.ListStreamFrames(ctx, "cam-a", ask)
	page := must(t, frames, err)
	equal(t, "a page", numbers(list(t, page.Items, nil)), "26341 26344 26347 26350 26353")
	equal(t, "asked", seen(), `{"every":"0.5","from":"2026-12-03T06:57:00Z","limit":"5","to":"now"}`)
	ask.Limit, ask.Cursor = nil, *page.Next
	frames, err = api.ListStreamFrames(ctx, "cam-a", ask)
	equal(t, "the last page", numbers(must(t, frames, err).Items), "26356 26359")
	equal(t, "no more", frames.Next == nil, true)
	frame, err := api.GetFrame(ctx, "cam-a", nil)
	equal(t, "the newest frame", must(t, frame, err).G, 26360)
	frame, err = api.GetFrame(ctx, "cam-a", &outdoors.GetFrameParams{G: outdoors.Ptr(int64(26350)),
		Layers: []string{"clean", "raw"}})
	equal(t, "a frame", must(t, frame, err).G, 26350)
	equal(t, "its packet", frame.Packet != nil, true)
	equal(t, "live frames", numbers(first(t, 2, api.StreamFrames(ctx, "cam-a",
		&outdoors.StreamFramesParams{Layers: []string{"clean"}, MaxS: outdoors.Ptr(60)}))), "26361 26362")
	equal(t, "asked", seen(), `{"layers":"clean","max_s":"60"}`)
	picture, err := api.GetStreamPicture(ctx, "cam-a", &outdoors.GetStreamPictureParams{At: "now"})
	equal(t, "time of a picture", must(t, picture, err).Time != nil, true)

	places, err := api.ListPlaces(ctx)
	equal(t, "places", len(list(t, places, err)), 3)
	place, err := api.GetPlace(ctx, "weighbridge")
	equal(t, "place", *must(t, place, err).Units, "m")
	now, err := api.GetNow(ctx, "weighbridge", &outdoors.GetNowParams{At: "2026-12-03T05:33:00Z", Kind: "vehicle"})
	equal(t, "vehicles", must(t, now, err).Vehicles, 1)
	alignment, err := api.GetAlignment(ctx, "weighbridge")
	equal(t, "reference", *must(t, alignment, err).Reference, "cam-a")

	visits, err := api.ListVisits(ctx, &outdoors.ListVisitsParams{Place: "weighbridge", Stream: "cam-a", Kind: "vehicle",
		Type: "semi_trailer", Load: "loaded", State: "closed", Zone: "scale", Complete: outdoors.Ptr(true),
		MinS: outdoors.Ptr(1.0), From: "2026-12-03", To: "2026-12-03", Order: "desc", Limit: outdoors.Ptr(1)})
	equal(t, "a visit", must(t, visits, err).Items[0].ID, "weighbridge-V000018")
	equal(t, "asked", seen(), `{"complete":"true","from":"2026-12-03","kind":"vehicle","limit":"1","load":"loaded",`+
		`"min_s":"1","order":"desc","place":"weighbridge","state":"closed","stream":"cam-a","to":"2026-12-03",`+
		`"type":"semi_trailer","zone":"scale"}`)
	equal(t, "there are more", visits.Next != nil, true)
	more, err := api.ListVisits(ctx, &outdoors.ListVisitsParams{Limit: outdoors.Ptr(1)})
	more, err = api.ListVisits(ctx, &outdoors.ListVisitsParams{Limit: outdoors.Ptr(1), Cursor: *must(t, more, err).Next})
	equal(t, "the second", must(t, more, err).Items[0].ID != "loading-yard-V000001", true)
	visit, err := api.GetVisit(ctx, visit17)
	equal(t, "visit", must(t, visit, err).ID, visit17)
	path, err := api.GetVisitPath(ctx, visit17, &outdoors.GetVisitPathParams{Step: outdoors.Ptr(1.0)})
	equal(t, "path", len(must(t, path, err).Points), 2)
	equal(t, "asked", seen(), `{"step":"1"}`)
	picture, err = api.GetVisitPicture(ctx, visit17, &outdoors.GetVisitPictureParams{When: "best"})
	equal(t, "picture", len(must(t, picture, err).JPEG) > 0, true)
	events, err := api.ListEvents(ctx, &outdoors.ListEventsParams{Place: "weighbridge", Stream: "cam-b", Visit: visit17,
		Kind: "left", From: "2026-12-03", To: "now", Order: "asc", Limit: outdoors.Ptr(9)})
	equal(t, "event", *must(t, events, err).Items[0].ID, visit17+"-e11")
	equal(t, "asked", seen(), `{"from":"2026-12-03","kind":"left","limit":"9","order":"asc","place":"weighbridge",`+
		`"stream":"cam-b","to":"now","visit":"weighbridge-V000017"}`)
	events, err = api.ListEvents(ctx, &outdoors.ListEventsParams{Limit: outdoors.Ptr(2)})
	events, err = api.ListEvents(ctx, &outdoors.ListEventsParams{Cursor: *must(t, events, err).Next})
	equal(t, "the other events", len(must(t, events, err).Items), 19)

	counts := func(p *outdoors.GetCountsParams) int64 {
		c, err := api.GetCounts(ctx, p)
		return must(t, c, err).Total.Arrived
	}
	equal(t, "counts", counts(&outdoors.GetCountsParams{Place: "weighbridge", Kind: "vehicle", From: "-3d", To: "now",
		Bucket: "day"}) > 0, true)
	some := counts(&outdoors.GetCountsParams{Zone: "scale", MinS: outdoors.Ptr(100.0)})
	onIt := counts(&outdoors.GetCountsParams{Zone: "scale"})
	equal(t, fmt.Sprint(some, onIt), 0 < some && some < onIt && onIt < counts(nil), true)

	hello := first(t, 1, api.Live(ctx, &outdoors.LiveParams{Place: "weighbridge", Kinds: []string{"visit"}, Since: "-1h",
		MaxS: outdoors.Ptr(60)}))[0]
	equal(t, "hello", hello.Kind(), "hello")
	equal(t, "asked", seen(), `{"kinds":"visit","max_s":"60","place":"weighbridge","since":"-1h"}`)
	messages := first(t, 3, api.Live(ctx, &outdoors.LiveParams{Stream: "cam-a", Kinds: []string{"visit"},
		LastEventID: outdoors.Ptr(int64(50))}))
	equal(t, "messages", messages[0].Kind()+" "+messages[1].Kind()+" "+messages[2].Kind(), "hello visit visit")
	equal(t, "they are newer", *messages[1].ID() > 50 && *messages[2].ID() > *messages[1].ID(), true)
	equal(t, "asked", fake.Requests()[len(fake.Requests())-1].Header.Get("Last-Event-ID"), "50")
	line := first(t, 1, api.ExportLog(ctx, &outdoors.ExportLogParams{Place: "weighbridge", From: "2026-12-03", To: "now",
		Kinds: []string{"event"}}))[0]
	equal(t, "export", strings.HasPrefix(line, `{"boot":`) && strings.Contains(line, `"schema":"om3-record-1"`), true)

	called := map[string]bool{}
	for _, r := range fake.Requests() {
		called[r.Operation] = true
	}
	equal(t, "operations", len(called), 22)
}

// TestArgumentsThatAreNone checks that no call sends a time that is none, and that the error names the argument.
func TestArgumentsThatAreNone(t *testing.T) {
	fake := yardUnit(t, nil)
	c := clientOf(t, fake)
	y := yardOf(t, fake)
	never := outdoors.Epoch(1e12)
	path := filepath.Join(t.TempDir(), "x.ndjson")
	one := func(_ any, err error) error { return err }
	two := func(_ []outdoors.Message, err error) error { return err }
	for field, calls := range map[string][]func() error{
		"from": {
			func() error {
				return one(c.API.ListStreamFrames(ctx, "cam-a", &outdoors.ListStreamFramesParams{From: never}))
			},
			func() error { return one(c.API.ListVisits(ctx, &outdoors.ListVisitsParams{From: never})) },
			func() error { return one(c.API.ListEvents(ctx, &outdoors.ListEventsParams{From: never})) },
			func() error { return one(c.API.GetCounts(ctx, &outdoors.GetCountsParams{From: never})) },
			func() error { return one(collect(c.API.ExportLog(ctx, &outdoors.ExportLogParams{From: never}))) },
		},
		"to": {
			func() error {
				return one(c.API.ListStreamFrames(ctx, "cam-a", &outdoors.ListStreamFramesParams{To: never}))
			},
			func() error { return one(c.API.ListVisits(ctx, &outdoors.ListVisitsParams{To: never})) },
			func() error { return one(c.API.ListEvents(ctx, &outdoors.ListEventsParams{To: never})) },
			func() error { return one(c.API.GetCounts(ctx, &outdoors.GetCountsParams{To: never})) },
			func() error { return one(collect(c.API.ExportLog(ctx, &outdoors.ExportLogParams{To: never}))) },
		},
		"at": {
			func() error { return one(c.API.GetNow(ctx, "weighbridge", &outdoors.GetNowParams{At: never})) },
			func() error { return one(c.Streams.Picture(ctx, "cam-a", &outdoors.GetStreamPictureParams{At: never})) },
			func() error { return one(y.At(ctx, never, &outdoors.NowOptions{Place: "weighbridge"})) },
		},
		"since": {
			func() error { return one(collect(c.Visits(ctx, &outdoors.VisitFilter{Since: never}))) },
			func() error { return one(collect(c.Events(ctx, &outdoors.EventFilter{Since: never}))) },
			func() error {
				return one(collect(c.Streams.History(ctx, "cam-a", &outdoors.HistoryOptions{Since: never})))
			},
			func() error {
				return one(collect(c.Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{Since: never})))
			},
			func() error { return one(c.Save(ctx, path, &outdoors.ExportOptions{Since: never})) },
			func() error { return one(collect(c.Export(ctx, &outdoors.ExportOptions{Since: never}))) },
			func() error {
				return one(collect(c.Streams.Packets(ctx, "cam-a", &outdoors.PacketsOptions{Since: never})))
			},
			func() error { return two(collect(c.API.Live(ctx, &outdoors.LiveParams{Since: never}))) },
			func() error { return two(collect(c.Live(ctx, &outdoors.LiveOptions{Since: never}))) },
			func() error { return one(c.WaitFor(ctx, "visit", &outdoors.WaitOptions{Since: never})) },
			func() error { return one(c.Record(ctx, path, &outdoors.RecordOptions{Since: never})) },
			func() error { return one(collect(c.Follow(ctx, &outdoors.FollowVisitsOptions{Since: never}))) },
			func() error { return one(y.Save(ctx, path, &outdoors.SaveOptions{Since: never})) },
		},
		"until": {
			func() error { return one(collect(c.Visits(ctx, &outdoors.VisitFilter{Until: never}))) },
			func() error { return one(collect(c.Events(ctx, &outdoors.EventFilter{Until: never}))) },
			func() error {
				return one(collect(c.Streams.History(ctx, "cam-a", &outdoors.HistoryOptions{Until: never})))
			},
			func() error { return one(collect(c.Export(ctx, &outdoors.ExportOptions{Until: never}))) },
			func() error { return one(c.Save(ctx, path, &outdoors.ExportOptions{Until: never})) },
			func() error { return one(y.Visits(ctx, &outdoors.VisitsOptions{Until: never})) },
			func() error { return one(y.Events(ctx, &outdoors.EventsOptions{Until: never})) },
			func() error { return one(y.Counts(ctx, &outdoors.CountsOptions{Until: never})) },
		},
	} {
		for i, call := range calls {
			e := fails(t, call(), outdoors.CodeInvalidParam)
			equal(t, fmt.Sprint(field, i), e.Field, field)
		}
	}
	for _, r := range fake.Requests() {
		equal(t, "asked", r.Operation, "listPlaces") // At names its place first
	}
	equal(t, "asked", len(fake.Requests()) <= 1, true)
}

func TestErrorsOfOperations(t *testing.T) {
	_, err := clientOf(t, yardUnit(t, nil)).API.GetVisit(ctx, "nothing")
	equal(t, "status", fails(t, err, outdoors.CodeNotFound).Status, 404)
}

func TestAClosedClientSaysSo(t *testing.T) {
	fake := yardUnit(t, nil)
	c := clientOf(t, fake)
	c.Close()
	_, err := c.API.GetRoot(ctx)
	equal(t, "message", fails(t, err, outdoors.CodeStreamClosed).Message, "getRoot: the client is closed")
	_, err = collect(c.Live(ctx, nil))
	fails(t, err, outdoors.CodeStreamClosed)
	equal(t, "nothing was sent", len(fake.Requests()), 0)
}

func TestNamesAreReadOnce(t *testing.T) {
	fake := yardUnit(t, nil)
	c := clientOf(t, fake)
	fake.Fail("listPlaces", outdoorstest.Failure{Status: 404, Code: "not_found"})
	names, err := c.Names(ctx)
	equal(t, "no names", names == nil && err == nil, true)
	for range 2 {
		names, err = c.Names(ctx)
		equal(t, "zone", must(t, names, err).Zone(outdoors.Ptr("weighbridge"), "scale"), "Scale")
		equal(t, "gate", names.Gate(outdoors.Ptr("weighbridge"), "barrier"), "Barrier")
	}
	equal(t, "asked", len(requests(fake, "listPlaces")), 2)
	ended, cancel := context.WithCancel(ctx)
	cancel()
	_, err = clientOf(t, fake).Names(ended)
	fails(t, err, outdoors.CodeTransport)
}

// messageIDs are the numbers of messages that have one.
func messageIDs(messages []outdoors.Message) []int64 {
	var out []int64
	for _, m := range messages {
		if id := m.ID(); id != nil {
			out = append(out, *id)
		}
	}
	return out
}

// kindsOf are the kinds of messages, each once, sorted.
func kindsOf(messages []outdoors.Message) string {
	var out []string
	for _, m := range messages {
		out = append(out, m.Kind())
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), " ")
}

// rising says whether numbers only go up.
func rising(ids []int64) bool {
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			return false
		}
	}
	return true
}

func TestLive(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(15)})
	messages := until(t, clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{Place: "weighbridge"}))
	equal(t, "kinds", kindsOf(messages), "alignment event now stream visit")
	ids := messageIDs(messages)
	equal(t, "only new ones, each once", rising(ids) && ids[0] > 15, true)
	for _, m := range messages {
		if e, ok := m.(*outdoors.EventMessage); ok {
			equal(t, "zone", e.Event.Names.Zone(outdoors.Ptr("weighbridge"), "scale"), "Scale")
			break
		}
	}
}

func TestLiveSurvivesEverything(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(30), Chunk: 7})
	fake.BreakAfter(4, "", 0)
	fake.ByeAfter(5, "", "", 0)
	fake.Inject("event: odd_kind\ndata: {}\n\nevent: visit\nid: 9999\ndata: {}\n\n: hb\n\n", 3, "")
	messages := until(t, clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{Since: "2026-12-03T05:00:00Z"}))
	ids := messageIDs(messages)
	var logged []int64
	last := fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)) - 1
	for id := ids[0]; id <= last; id++ {
		logged = append(logged, id)
	}
	equal(t, "every one, once", slices.Equal(ids, logged), true)
	odd := 0
	for _, m := range messages {
		switch m.(type) {
		case *outdoors.OtherMessage:
			odd++
		case *outdoors.HelloMessage, *outdoors.ByeMessage:
			t.Error("the client hands on", m.Kind())
		}
	}
	equal(t, "kinds not known", odd, 1)
	equal(t, "waits", len(fake.Time.Slept()), 2)
	equal(t, "pictures", strings.Contains(kindsOf(messages), "now"), true)
}

func TestMessagesOfStreams(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(0)})
	m := first(t, 1, clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{Kinds: []string{"stream"}}))[0]
	equal(t, "stream", m.(*outdoors.StreamMessage).Stream.ID, "cam-c")
}

func TestALogThatForgot(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(40)})
	fake.Forget(20)
	messages := until(t, clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{LastID: outdoors.Ptr(int64(5)),
		Kinds: []string{"visit", "event"}}))
	gap := messages[0].(*outdoors.GapMessage)
	equal(t, "missed", *gap.Missed, 15)
	equal(t, "words", gap.Describe(), "15 messages missed")
}

func TestLiveWithoutResumingEnds(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(40)})
	fake.ByeAfter(3, "", "", 0)
	c := clientOf(t, fake)
	once := &outdoors.LiveOptions{NoResume: true}
	messages, err := collect(c.Live(ctx, once))
	equal(t, "how many", len(messages), 2)
	equal(t, "no error", err, nil)
	fake.BreakAfter(1, "", 0)
	_, err = collect(c.Live(ctx, once))
	fails(t, err, outdoors.CodeTransport)
	fake.Fail("live", outdoorstest.Failure{Status: 403, Code: "forbidden"})
	_, err = collect(c.Live(ctx, nil))
	fails(t, err, outdoors.CodeForbidden)
}

func TestGivingUp(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.BreakAfter(1, "", 9)
	_, err := collect(clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{MaxReconnects: outdoors.Ptr(2)}))
	e := fails(t, err, outdoors.CodeStreamClosed)
	equal(t, "message", e.Message, "gave up after 2 reconnects: transport: live: the connection broke")
	equal(t, "cause", outdoors.AsError(e.Err).Code, outdoors.CodeTransport)
	fake = outdoorstest.New(nil)
	fake.ByeAfter(1, "", "", 9)
	_, err = collect(clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{MaxReconnects: outdoors.Ptr(0)}))
	equal(t, "message", fails(t, err, outdoors.CodeStreamClosed).Message,
		"gave up after 0 reconnects: the unit ends every connection at once")
}

func TestAStreamIsClosedWhenLeft(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(40)})
	c := clientOf(t, fake)
	for _, err := range c.Live(ctx, nil) {
		must(t, 0, err)
		equal(t, "open", fake.OpenStreams(), 1)
		break
	}
	equal(t, "open", fake.OpenStreams(), 0)
	equal(t, "how many", len(first(t, 3, c.Live(ctx, nil))), 3)
	equal(t, "open", fake.OpenStreams(), 0)
}

func TestALoopBeginsAnew(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(0)})
	messages := clientOf(t, fake).Live(ctx, &outdoors.LiveOptions{Kinds: []string{"visit"}, Since: "2026-10-01"})
	again := until(t, messages)
	equal(t, "the same messages", len(until(t, messages)), len(again))
}

// reportIDs are the ids of reports, each of them once.
func reportIDs(t testing.TB, reports []*outdoors.VisitReport) string {
	t.Helper()
	var out []string
	for _, r := range reports {
		if slices.Contains(out, r.ID()) {
			t.Errorf("%s came twice", r.ID())
		}
		out = append(out, r.ID())
	}
	return strings.Join(out, " ")
}

func TestFollowOfTheClient(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(40)})
	fake.BreakAfter(5, "", 3)
	c := clientOf(t, fake)
	reports := until(t, c.Follow(ctx, &outdoors.FollowVisitsOptions{Since: "2026-10-27"}))
	reportIDs(t, reports)
	equal(t, "how many", len(reports), 17)
	_, err := collect(c.Follow(ctx, &outdoors.FollowVisitsOptions{Kind: "boat"}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "kind")
	fake = yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(10)})
	equal(t, "of a camera", reportIDs(t, until(t, clientOf(t, fake).Follow(ctx, &outdoors.FollowVisitsOptions{
		Place: "weighbridge", Stream: "cam-c", Kind: "vehicle"}))),
		"weighbridge-V000018 weighbridge-V000022 weighbridge-V000021")
}

func TestFollowWhenTheFirstConnectionSaysNothing(t *testing.T) {
	for name, trouble := range map[string]func(*outdoorstest.FakeUnit){
		"it ends":         func(f *outdoorstest.FakeUnit) { f.ByeAfter(0, "", "", 0) },
		"it breaks":       func(f *outdoorstest.FakeUnit) { f.BreakAfter(0, "", 0) },
		"it is empty":     func(f *outdoorstest.FakeUnit) { f.Reply("live", body(200, "text/event-stream", "")) },
		"it makes no use": func(f *outdoorstest.FakeUnit) { f.Inject("event: odd\ndata: 1\n\n", 0, "") },
	} {
		fake := outdoorstest.New(nil)
		trouble(fake)
		fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
		equal(t, name, reportIDs(t, until(t, clientOf(t, fake).Follow(ctx, &outdoors.FollowVisitsOptions{Since: "-1h",
			Kind: "all"}))), "weighbridge-V000001")
	}
}

func TestFollowPassesOnWhatEndsIt(t *testing.T) {
	for _, operation := range []string{"listPlaces", "live", "listVisits"} {
		stopped, stop := context.WithCancel(ctx)
		fake := outdoorstest.New(nil)
		fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
		o := fake.Options()
		o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
			reply, err := fake.RoundTrip(r)
			if seen := fake.Requests(); seen[len(seen)-1].Operation == operation {
				stop()
			}
			return reply, err
		})
		c, err := outdoors.NewClient("http://fake", o)
		_, err = collect(must(t, c, err).Follow(stopped, &outdoors.FollowVisitsOptions{Since: "-1h"}))
		e := fails(t, err, outdoors.CodeTransport)
		equal(t, operation, errors.Is(e, context.Canceled) && !e.IsRetryable(), true)
	}
}

func TestFollowGivesUp(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.ByeAfter(1, "", "", 9)
	_, err := collect(clientOf(t, fake).Follow(ctx, &outdoors.FollowVisitsOptions{MaxReconnects: outdoors.Ptr(1)}))
	fails(t, err, outdoors.CodeStreamClosed)
}

func TestWatchOfTheClient(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(60)})
	c := clientOf(t, fake)
	seen := until(t, c.Watch(ctx, "weighbridge", &outdoors.WatchOptions{Kind: "person"}))
	equal(t, "how many", len(seen), 6)
	for _, n := range seen {
		equal(t, "vehicles", n.Vehicles, 0)
	}
	_, err := collect(c.Watch(ctx, "weighbridge", &outdoors.WatchOptions{Kind: "boat"}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "kind")
}

func TestWaitFor(t *testing.T) {
	fake := outdoorstest.New(nil)
	publish := func(kind string, data map[string]any) {
		fake.OnIdle(func() error { fake.Publish(kind, data); return nil })
	}
	publish("event", outdoorstest.MakeEvent("stopped", outdoorstest.With{"zone": "scale"}))
	c := clientOf(t, fake)
	m, err := c.WaitFor(ctx, "stopped", nil)
	equal(t, "an event", must(t, m, err).Describe(), "2026-12-03 05:32:00Z weighbridge-V000001 stopped on Scale")
	publish("visit", map[string]any{"change": "closed", "visit": outdoorstest.MakeVisit("weighbridge-V000001", nil)})
	m, err = c.WaitFor(ctx, "visit", &outdoors.WaitOptions{Place: "weighbridge", Timeout: time.Minute})
	equal(t, "a message", must(t, m, err).Kind(), "visit")
	m, err = c.WaitForFunc(ctx, func(m outdoors.Message) bool {
		v, ok := m.(*outdoors.VisitMessage)
		return ok && *v.Visit.Type == "semi_trailer"
	}, &outdoors.WaitOptions{Kinds: []string{"visit"}, Since: "2026-12-03", Stream: "cam-a"})
	equal(t, "what fits", must(t, m, err).Kind(), "visit")
	m, err = c.WaitFor(ctx, "stopped", &outdoors.WaitOptions{Kinds: []string{"visit", "event"}, Since: "2026-12-03"})
	equal(t, "another event", must(t, m, err).Kind(), "event")
	m, err = c.WaitFor(ctx, "visit", &outdoors.WaitOptions{Kinds: []string{"visit", "event"}, Since: "2026-12-03"})
	equal(t, "another visit", must(t, m, err).Kind(), "visit")
	equal(t, "open", fake.OpenStreams(), 0)
	var asked []string
	for _, r := range requests(fake, "live") {
		asked = append(asked, r.Params["kinds"])
	}
	equal(t, "asked", strings.Join(asked, " "), "event visit visit visit,event visit,event")
	fake.OnIdle(nil)
	_, err = c.WaitFor(ctx, "left", nil)
	equal(t, "nothing left", errors.Is(err, outdoorstest.ErrExhausted), true)
}

func TestWaitsAreWrittenAsShortAsPossible(t *testing.T) {
	for timeout, want := range map[time.Duration]string{
		time.Nanosecond:       "0.000000001",
		5 * time.Millisecond:  "0.005",
		20 * time.Millisecond: "0.02",
	} {
		fake := outdoorstest.New(nil)
		fake.OnIdle(func() error { fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)); return nil })
		_, err := clientOf(t, fake).WaitFor(ctx, "left", &outdoors.WaitOptions{Timeout: timeout})
		equal(t, "words", fails(t, err, outdoors.CodeTimeout).Message, "waited "+want+" s for a 'left' event")
		equal(t, "open", fake.OpenStreams(), 0)
	}
	fake := outdoorstest.New(nil)
	fake.OnIdle(func() error { fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)); return nil })
	c := clientOf(t, fake)
	_, err := c.WaitFor(ctx, "visit", &outdoors.WaitOptions{Timeout: 1, Kinds: []string{"event"}})
	equal(t, "words", fails(t, err, outdoors.CodeTimeout).Message, "waited 0.000000001 s for a visit message")
	_, err = c.WaitForFunc(ctx, func(outdoors.Message) bool { return false }, &outdoors.WaitOptions{Timeout: 1})
	equal(t, "words", fails(t, err, outdoors.CodeTimeout).Message, "waited 0.000000001 s for a message that fits")
}

// TestTheCallersOwnEndIsNoTimeout checks that a context that ends is told from a wait that is over.
func TestTheCallersOwnEndIsNoTimeout(t *testing.T) {
	fake := outdoorstest.New(nil)
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	fake.OnIdle(func() error { fake.Publish("event", outdoorstest.MakeEvent("stopped", nil)); return nil })
	_, err := clientOf(t, fake).WaitFor(short, "left", &outdoors.WaitOptions{Timeout: time.Hour})
	equal(t, "cause", errors.Is(fails(t, err, outdoors.CodeTransport), context.DeadlineExceeded), true)
}

// TestAnErrorAtTheEndOfTheTimeIsPassedOn checks that only the end of the wait itself is a timeout.
func TestAnErrorAtTheEndOfTheTimeIsPassedOn(t *testing.T) {
	fake := outdoorstest.New(nil)
	own := errors.New("my own")
	fake.OnIdle(func() error {
		time.Sleep(20 * time.Millisecond)
		return own
	})
	_, err := clientOf(t, fake).WaitFor(ctx, "left", &outdoors.WaitOptions{Timeout: 2 * time.Millisecond})
	fails(t, err, outdoors.CodeTimeout)
	fake.Fail("live", outdoorstest.Failure{Status: 418, Code: "teapot"})
	o := fake.Options()
	o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
		reply, err := fake.RoundTrip(r)
		if strings.HasSuffix(r.URL.Path, "/live") {
			<-r.Context().Done()
		}
		return reply, err
	})
	c, err := outdoors.NewClient("http://fake", o)
	_, err = must(t, c, err).WaitFor(ctx, "left", &outdoors.WaitOptions{Timeout: 5 * time.Millisecond})
	fails(t, err, "teapot")
}

func TestHistory(t *testing.T) {
	fake := yardUnit(t, nil)
	c := clientOf(t, fake)
	visitIDs := func(f *outdoors.VisitFilter) string {
		var out []string
		for v, err := range c.Visits(ctx, f) {
			out = append(out, must(t, v, err).ID)
		}
		return strings.Join(out, " ")
	}
	equal(t, "visits", visitIDs(&outdoors.VisitFilter{Place: "weighbridge", Stream: "cam-a", Kind: "all", State: "closed",
		Complete: outdoors.Ptr(true), Since: "2026-12-03", Until: "2026-12-03", Order: "desc", Limit: outdoors.Ptr(3)}),
		"weighbridge-V000020 weighbridge-V000018 weighbridge-P000003")
	equal(t, "loaded", len(strings.Fields(visitIDs(&outdoors.VisitFilter{Type: "semi_trailer", Load: "loaded",
		MinS: outdoors.Ptr(0.0)}))), 3)
	onIt := visitIDs(&outdoors.VisitFilter{Zone: "scale"})
	equal(t, "zone", onIt != "" && len(onIt) < len(visitIDs(nil)), true)
	events, err := collect(c.Events(ctx, &outdoors.EventFilter{Visit: visit17, Kind: "stopped", Place: "weighbridge"}))
	equal(t, "events", len(list(t, events, err)), 1)
	equal(t, "words", events[0].Describe(), "2026-12-03 05:31:40Z weighbridge-V000017 stopped on Scale")
	events, err = collect(c.Events(ctx, &outdoors.EventFilter{Stream: "cam-b", Since: "-3d", Until: "now", Order: "desc",
		Limit: outdoors.Ptr(1)}))
	equal(t, "the newest", len(list(t, events, err)), 1)
	path, err := c.Path(ctx, visit17, &outdoors.GetVisitPathParams{Step: outdoors.Ptr(2.5)})
	equal(t, "path", *must(t, path, err).Units, "m")
	export, err := collect(c.Export(ctx, &outdoors.ExportOptions{Place: "weighbridge", Since: "-1h", Until: "now",
		Kinds: []string{"event"}}))
	var header struct{ Kinds []string }
	must(t, 0, json.Unmarshal([]byte(list(t, export, err)[0]), &header))
	same(t, "kinds", header.Kinds, []string{"event"})
	for field, f := range map[string]*outdoors.VisitFilter{"limit": {Limit: outdoors.Ptr(0)}, "kind": {Kind: "boat"}} {
		_, err = collect(c.Visits(ctx, f))
		equal(t, field, fails(t, err, outdoors.CodeInvalidParam).Field, field)
	}
	_, err = collect(c.Events(ctx, &outdoors.EventFilter{Limit: outdoors.Ptr(0)}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "limit")
	ended, cancel := context.WithCancel(ctx)
	cancel()
	_, err = collect(c.Events(ended, nil))
	fails(t, err, outdoors.CodeTransport)
}

func TestAnExportWithoutALastLineEnd(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Reply("exportLog", body(200, "", "a\nb"))
	export, err := collect(clientOf(t, fake).Export(ctx, nil))
	same(t, "lines", list(t, export, err), []string{"a", "b"})
}

func TestAnExportThatBreaks(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Reply("exportLog", &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(strings.NewReader("a\nb"),
		readerOf(func([]byte) (int, error) { return 0, errors.New("cut off") })))})
	export, err := collect(clientOf(t, fake).Export(ctx, nil))
	same(t, "lines", export, []string{"a"})
	equal(t, "error", fails(t, err, outdoors.CodeTransport).Message, "exportLog: cut off")
}

// readerOf is a reader made of a function.
type readerOf func([]byte) (int, error)

func (f readerOf) Read(p []byte) (int, error) { return f(p) }

func TestFrames(t *testing.T) {
	fake := frameUnit(t, 8)
	fake.BreakAfter(4, "streamFrames", 0)
	c := clientOf(t, fake)
	streams, err := c.Streams.List(ctx, &outdoors.ListStreamsParams{Place: "north-gate", Kind: "recording"})
	equal(t, "streams", streamIDs(list(t, streams, err)), "gate-b")
	streams, err = c.Streams.List(ctx, nil)
	equal(t, "all streams", len(list(t, streams, err)), 6)
	equal(t, "frames", numbers(until(t, c.Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{
		Since: "2026-12-03T06:57:00Z"}))), fromTo(26341, 26365))
	stored, err := collect(c.Streams.History(ctx, "cam-a", &outdoors.HistoryOptions{Since: "2026-12-03", Until: "now",
		Every: outdoors.Ptr(1.0), Limit: outdoors.Ptr(3)}))
	equal(t, "stored", numbers(list(t, stored, err)), "26341 26346 26351")
	var packets []string
	for _, p := range until(t, c.Streams.Packets(ctx, "cam-a", &outdoors.PacketsOptions{Since: "2026-12-03T06:57:04Z"})) {
		packets = append(packets, fmt.Sprint(p["g"]))
	}
	equal(t, "packets", strings.Join(packets, " "), fromTo(26361, 26365))
	picture, err := c.Streams.Picture(ctx, "cam-a", &outdoors.GetStreamPictureParams{At: "now"})
	equal(t, "picture", must(t, picture, err).Source, "cam-a")
	_, err = collect(c.Streams.History(ctx, "cam-a", &outdoors.HistoryOptions{Limit: outdoors.Ptr(0)}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "limit")
	_, err = collect(c.Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{Since: "soon"}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "from")
}

func TestFramesThatAreNone(t *testing.T) {
	fake := frameUnit(t, 20)
	fake.Inject("event: frame\ndata: x\n\nevent: odd\ndata: {}\n\n", 0, "streamFrames")
	fake.ByeAfter(3, "streamFrames", "", 0)
	c := clientOf(t, fake)
	frames, err := collect(c.API.StreamFrames(ctx, "cam-a", nil))
	equal(t, "frames", numbers(list(t, frames, err)), "26361 26362")
	equal(t, "packets", len(until(t, c.Streams.Packets(ctx, "cam-a", nil))), 3)
}

func TestFramesWithoutResumingEnd(t *testing.T) {
	fake := frameUnit(t, 20)
	fake.ByeAfter(2, "streamFrames", "", 0)
	frames, err := collect(clientOf(t, fake).Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{NoResume: true}))
	equal(t, "frames", numbers(list(t, frames, err)), "26361")
}

// TestFramesEveryFewSeconds: every is a number of seconds from 0 (every frame) to a day; any other is refused before
// anything is asked, also without since.
func TestFramesEveryFewSeconds(t *testing.T) {
	fake := frameUnit(t, 20)
	fake.ByeAfter(2, "streamFrames", "", 0)
	c := clientOf(t, fake)
	for _, every := range []float64{-1, 86400.5, math.NaN(), math.Inf(1)} {
		_, err := collect(c.Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{Every: &every}))
		e := fails(t, err, outdoors.CodeInvalidParam)
		equal(t, "words", e.Field+": "+e.Message, "every: every is a number of seconds from 0 to 86400")
	}
	equal(t, "asked", len(fake.Requests()), 0)
	options := &outdoors.FramesOptions{Every: outdoors.Ptr(0.0), NoResume: true}
	frames, err := collect(c.Streams.Frames(ctx, "cam-a", options))
	equal(t, "every frame", numbers(list(t, frames, err)), "26361")
}

func TestFramesWithoutPackets(t *testing.T) {
	frames := camFrames(t)
	for _, f := range frames {
		delete(f, "raw")
	}
	fake := yardUnit(t, &outdoorstest.Options{Frames: map[string][]map[string]any{"cam-a": frames}})
	equal(t, "packets", len(until(t, clientOf(t, fake).Streams.Packets(ctx, "cam-a", &outdoors.PacketsOptions{
		Since: "2026-12-03T06:57:00Z"}))), 0)
}

func TestCodeThatMakesItsOwnClient(t *testing.T) {
	fake := yardUnit(t, nil)
	fake.Fail("getRoot", outdoorstest.Failure{})
	defer outdoorstest.UseFake(fake)()
	c, err := outdoors.NewClient("", nil)
	equal(t, "address", must(t, c, err).URL(), "http://outdoors-orin.local:8130")
	root, err := c.API.GetRoot(ctx)
	equal(t, "unit", *must(t, root, err).UnitID, "yard-unit")
	equal(t, "waits", len(fake.Time.Slept()), 1)
}

func TestADocumentThatIsNone(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Reply("getOpenApi", outdoorstest.JSONReply(200, []any{}))
	_, err := clientOf(t, fake).API.GetOpenAPI(ctx)
	fails(t, err, outdoors.CodeDecode)
}

// TestErrorsOfEveryOperation checks that each sends one request, and passes on what goes wrong with it.
func TestErrorsOfEveryOperation(t *testing.T) {
	calls := map[string]func(*outdoors.API) error{
		"getRoot":          func(a *outdoors.API) error { _, err := a.GetRoot(ctx); return err },
		"getOpenApi":       func(a *outdoors.API) error { _, err := a.GetOpenAPI(ctx); return err },
		"getHealth":        func(a *outdoors.API) error { _, err := a.GetHealth(ctx); return err },
		"getMetrics":       func(a *outdoors.API) error { _, err := a.GetMetrics(ctx); return err },
		"listStreams":      func(a *outdoors.API) error { _, err := a.ListStreams(ctx, nil); return err },
		"getStream":        func(a *outdoors.API) error { _, err := a.GetStream(ctx, "cam-a"); return err },
		"listStreamFrames": func(a *outdoors.API) error { _, err := a.ListStreamFrames(ctx, "cam-a", nil); return err },
		"getFrame":         func(a *outdoors.API) error { _, err := a.GetFrame(ctx, "cam-a", nil); return err },
		"streamFrames":     func(a *outdoors.API) error { _, err := collect(a.StreamFrames(ctx, "cam-a", nil)); return err },
		"getStreamPicture": func(a *outdoors.API) error { _, err := a.GetStreamPicture(ctx, "cam-a", nil); return err },
		"listPlaces":       func(a *outdoors.API) error { _, err := a.ListPlaces(ctx); return err },
		"getPlace":         func(a *outdoors.API) error { _, err := a.GetPlace(ctx, "weighbridge"); return err },
		"getNow":           func(a *outdoors.API) error { _, err := a.GetNow(ctx, "weighbridge", nil); return err },
		"getAlignment":     func(a *outdoors.API) error { _, err := a.GetAlignment(ctx, "weighbridge"); return err },
		"listVisits":       func(a *outdoors.API) error { _, err := a.ListVisits(ctx, nil); return err },
		"getVisit":         func(a *outdoors.API) error { _, err := a.GetVisit(ctx, visit17); return err },
		"getVisitPath":     func(a *outdoors.API) error { _, err := a.GetVisitPath(ctx, visit17, nil); return err },
		"getVisitPicture":  func(a *outdoors.API) error { _, err := a.GetVisitPicture(ctx, visit17, nil); return err },
		"listEvents":       func(a *outdoors.API) error { _, err := a.ListEvents(ctx, nil); return err },
		"getCounts":        func(a *outdoors.API) error { _, err := a.GetCounts(ctx, nil); return err },
		"live":             func(a *outdoors.API) error { _, err := collect(a.Live(ctx, nil)); return err },
		"exportLog":        func(a *outdoors.API) error { _, err := collect(a.ExportLog(ctx, nil)); return err },
	}
	equal(t, "how many", len(calls), 22)
	for operation, call := range calls {
		fake := yardUnit(t, nil)
		fake.Fail(operation, outdoorstest.Failure{Status: 418, Code: "teapot", Message: "I am a teapot"})
		err := call(clientOf(t, fake).API)
		if e := outdoors.AsError(err); e == nil || e.Error() != "HTTP 418 teapot: I am a teapot" {
			t.Errorf("%s: %v", operation, err)
		}
		equal(t, operation, fake.Requests()[0].Operation, operation)
		equal(t, operation, len(fake.Requests()), 1)
		fake.Reply(operation, body(302, "", ""))
		e := fails(t, call(clientOf(t, fake).API), outdoors.CodeDecode)
		equal(t, operation, e.Message, operation+": this is no reply of the API")
	}
}

func TestOneConnectionSkipsWhatDoesNotDecode(t *testing.T) {
	fake := yardUnit(t, nil)
	fake.Inject("event: visit\nid: 7\ndata: {}\n\nevent: visit\nid: 8\ndata: no json\n\n", 0, "")
	fake.ByeAfter(1, "", "", 0)
	messages, err := collect(clientOf(t, fake).API.Live(ctx, nil))
	equal(t, "kinds", kindsOf(list(t, messages, err)), "bye hello")
}

// TestNamesThatEndWithTheirContext checks every call that reads what zones are called: a context that ends meanwhile
// ends the call.
func TestNamesThatEndWithTheirContext(t *testing.T) {
	place := &outdoors.NowOptions{Place: "weighbridge"}
	for name, call := range map[string]func(context.Context, *outdoors.Yard, *outdoors.OutdoorsClient) error{
		"now": func(c context.Context, y *outdoors.Yard, _ *outdoors.OutdoorsClient) error {
			_, err := y.Now(c, place)
			return err
		},
		"visits": func(c context.Context, y *outdoors.Yard, _ *outdoors.OutdoorsClient) error {
			_, err := y.Visits(c, nil)
			return err
		},
		"visit": func(c context.Context, y *outdoors.Yard, _ *outdoors.OutdoorsClient) error {
			_, err := y.Visit(c, visit17)
			return err
		},
		"events": func(c context.Context, y *outdoors.Yard, _ *outdoors.OutdoorsClient) error {
			_, err := y.Events(c, nil)
			return err
		},
		"watch": func(c context.Context, y *outdoors.Yard, _ *outdoors.OutdoorsClient) error {
			_, err := collect(y.Watch(c, place))
			return err
		},
		"live": func(c context.Context, _ *outdoors.Yard, client *outdoors.OutdoorsClient) error {
			_, err := collect(client.Live(c, nil))
			return err
		},
		"follow": func(c context.Context, _ *outdoors.Yard, client *outdoors.OutdoorsClient) error {
			_, err := collect(client.Follow(c, nil))
			return err
		},
	} {
		fake := yardUnit(t, nil)
		ended, cancel := context.WithCancel(ctx)
		o := fake.Options()
		o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/places") {
				cancel()
				return nil, r.Context().Err()
			}
			return fake.RoundTrip(r)
		})
		y, err := outdoors.NewYard("http://fake", o)
		must(t, y, err)
		c, err := outdoors.NewClient("http://fake", o)
		err = call(ended, y, must(t, c, err))
		equal(t, name, errors.Is(fails(t, err, outdoors.CodeTransport), context.Canceled), true)
		cancel()
	}
}

func TestLeavingAFollowerInItsHistory(t *testing.T) {
	fake := yardUnit(t, nil)
	got := first(t, 2, clientOf(t, fake).Follow(ctx, &outdoors.FollowVisitsOptions{Since: "2026-10-27"}))
	equal(t, "visits", reportIDs(t, got), "loading-yard-V000002 loading-yard-V000001")
	equal(t, "live", len(requests(fake, "live")), 1)
}

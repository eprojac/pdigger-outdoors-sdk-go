package pdiggeroutdoors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// With is short for what a message has.
type With = map[string]any

// said is a message of a recording.
type said struct {
	kind string
	data any
}

// closed is a message that a visit closed.
func closed(visit With) said { return said{"visit", With{"change": "closed", "visit": visit}} }

// linesOf are the lines of a recording of some messages. The header is more for its first line, as JSON.
func linesOf(t testing.TB, header string, messages ...said) string {
	t.Helper()
	text := `{"schema":"om3-record-1"` + header + "}\n"
	for n, m := range messages {
		b, err := json.Marshal(With{"id": n + 1, "kind": m.kind, "data": m.data})
		text += string(must(t, b, err)) + "\n"
	}
	return text
}

// replayOf is a replay of some messages.
func replayOf(t testing.TB, header string, messages ...said) *outdoors.Replay {
	t.Helper()
	r, err := outdoors.DecodeRecording(strings.NewReader(linesOf(t, header, messages...)))
	return outdoors.NewReplay(must(t, r, err))
}

func TestTheRecordingItself(t *testing.T) {
	replay := opened(t, yard)
	equal(t, "source", replay.Source, yard)
	equal(t, "unit", *replay.Header().UnitID, "yard-unit")
	equal(t, "messages", fmt.Sprint(len(replay.Messages()), replay.Skipped()), "72 0")
	same(t, "data", replay.ToMap(), With{"unit_id": "yard-unit", "unit_name": "Yard unit", "places": 3, "streams": 6,
		"messages": 72, "visits": 19, "start": "2026-10-27T08:15:00.000Z", "end": "2026-12-03T07:00:00.000Z"})
	empty := replayOf(t, "")
	equal(t, "source", empty.Source, "recording")
	equal(t, "words", empty.Describe(), "recording: 0 places, 0 streams, 0 messages, 0 visits")
	same(t, "data", empty.ToMap(), With{"unit_id": nil, "unit_name": nil, "places": 0, "streams": 0, "messages": 0,
		"visits": 0, "start": nil, "end": nil})
	v, err := empty.Visits(ctx, nil)
	equal(t, "visits", must(t, v, err).Describe(), "no visits")
	_, err = outdoors.OpenReplay(ctx, "nothing.ndjson", nil)
	equal(t, "error", err != nil, true)
}

// data is a result as data, or its error.
func data[T any](t testing.TB, got T, err error) any {
	t.Helper()
	switch v := any(must(t, got, err)).(type) {
	case interface{ ToMap() map[string]any }:
		return v.ToMap()
	}
	t.Fatalf("%T is no result", got)
	return nil
}

func TestARecordingAndItsUnitSayTheSame(t *testing.T) {
	replay, unit := opened(t, yard), yardOf(t, yardUnit(t, nil))
	bridge, err := replay.Place("weighbridge")
	must(t, bridge, err)
	cam, err := replay.Stream("cam-c")
	must(t, cam, err)
	for name, pair := range map[string][2]outdoors.Source{
		"all":    {replay, unit},
		"place":  {bridge, unit.Place("weighbridge")},
		"stream": {cam, unit.Stream("cam-c")},
	} {
		ask := func(of outdoors.Source) []any {
			var out []any
			for _, o := range []*outdoors.VisitsOptions{{Kind: "all"}, {Since: "-1h", Limit: outdoors.Ptr(2)}, {Day: "2026-12-03"}} {
				v, err := of.Visits(ctx, o)
				out = append(out, data(t, v, err))
			}
			for _, o := range []*outdoors.EventsOptions{nil, {Last: "1h", Limit: outdoors.Ptr(3)}} {
				e, err := of.Events(ctx, o)
				out = append(out, data(t, e, err))
			}
			for _, o := range []*outdoors.CountsOptions{{Bucket: "day"}, {Kind: "person"}, {Kind: "all"}} {
				c, err := of.Counts(ctx, o)
				out = append(out, must(t, c, err).Describe())
			}
			places, err := of.Places(ctx)
			out = append(out, data(t, places, err))
			streams, err := of.Streams(ctx)
			return append(out, data(t, streams, err))
		}
		same(t, name, ask(pair[0]), ask(pair[1]))
	}
	here := &outdoors.NowOptions{Place: "weighbridge"}
	for _, at := range []outdoors.When{"2026-12-03T05:33:00Z", "-10m", "now"} {
		a, err1 := replay.At(ctx, at, here)
		b, err2 := unit.At(ctx, at, here)
		sameAnswers(t, string(at), a, b, err1, err2)
	}
	a, err1 := replay.Visit(ctx, visit17)
	b, err2 := unit.Visit(ctx, visit17)
	sameAnswers(t, "visit", a, b, err1, err2)
	c, err1 := replay.Alignment(ctx, &outdoors.AlignmentOptions{Place: "north-gate"})
	d, err2 := unit.Alignment(ctx, &outdoors.AlignmentOptions{Place: "north-gate"})
	sameAnswers(t, "alignment", c, d, err1, err2)
}

func TestNarrowing(t *testing.T) {
	replay := opened(t, yard)
	place := func(id string) *outdoors.Replay {
		r, err := replay.Place(id)
		return must(t, r, err)
	}
	stream := func(id string) *outdoors.Replay {
		r, err := replay.Stream(id)
		return must(t, r, err)
	}
	now, err := place("north-gate").Now(ctx, nil)
	equal(t, "now", must(t, now, err).Place, "north-gate")
	a, err := stream("gate-b").Alignment(ctx, nil)
	equal(t, "alignment", must(t, a, err).Place, "north-gate")
	v, err := place("weighbridge").Visits(ctx, &outdoors.VisitsOptions{Stream: "cam-c"})
	equal(t, "visits", len(must(t, v, err)), 3)
	v, err = stream("cam-c").Visits(ctx, &outdoors.VisitsOptions{Place: "north-gate"})
	equal(t, "visits", len(must(t, v, err)), 2)
	now, err = stream("cam-c").At(ctx, "2026-12-03T06:16:18Z", nil)
	var objects []string
	for _, o := range must(t, now, err).Objects {
		objects = append(objects, o.ID)
	}
	equal(t, "objects", strings.Join(objects, " "), "weighbridge-V000021 weighbridge-V000022")
	equal(t, "header", place("north-gate").Header(), replay.Header())
	c, err := stream("cam-c").Counts(ctx, nil)
	equal(t, "counts", *must(t, c, err).Place, "weighbridge")
	s, err := place("north-gate").Summary()
	equal(t, "summary", must(t, s, err).Visits, 2)
	places, err := stream("cam-c").Places(ctx)
	equal(t, "places", placeIDs(list(t, places, err)), "weighbridge")

	type O = outdoors.VisitsOptions
	one := func(_ any, err error) error { return err }
	// where the id is what is asked for, it is not found; in a filter of a list, it is a wrong parameter (as the unit says)
	for field, calls := range map[string][]func() error{
		"place": {
			func() error { return one(replay.Place("x")) },
			func() error { return one(replay.Now(ctx, &outdoors.NowOptions{Place: "x"})) },
			func() error { return one(replay.At(ctx, "now", &outdoors.NowOptions{Place: "x"})) },
			func() error { return one(collect(replay.Watch(ctx, &outdoors.NowOptions{Place: "x"}))) },
			func() error { return one(replay.Alignment(ctx, &outdoors.AlignmentOptions{Place: "x"})) },
		},
		"stream": {func() error { return one(replay.Stream("x")) }},
		"visit":  {func() error { return one(replay.Visit(ctx, "x")) }},
	} {
		for _, call := range calls {
			e := fails(t, call(), outdoors.CodeNotFound)
			equal(t, "field", fmt.Sprint(e.Field, e.Status), field+"404")
		}
	}
	for field, calls := range map[string][]func() error{
		"place": {
			func() error { return one(replay.Visits(ctx, &O{Place: "x"})) },
			func() error { return one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Place: "x"}))) },
			func() error { return one(replay.Events(ctx, &outdoors.EventsOptions{Place: "x"})) },
			func() error { return one(replay.Counts(ctx, &outdoors.CountsOptions{Place: "x"})) },
		},
		"stream": {
			func() error { return one(replay.Visits(ctx, &O{Stream: "x"})) },
			func() error { return one(replay.Visits(ctx, &O{Place: "north-gate", Stream: "cam-a"})) },
		},
	} {
		for _, call := range calls {
			equal(t, "field", fails(t, call(), outdoors.CodeInvalidParam).Field, field)
		}
	}
	_, err = replay.Visits(ctx, &O{Place: "north-gate", Stream: "cam-a"})
	equal(t, "not there", err.Error(), "invalid_param: stream 'cam-a' is not at place 'north-gate' (field stream)")
	_, err = replay.Visits(ctx, &O{Place: "x"})
	said := "invalid_param: place is weighbridge, loading-yard, north-gate, not 'x' (field place)"
	equal(t, "which places", err.Error(), said)
	_, err = replay.Now(ctx, nil)
	fails(t, err, outdoors.CodeWhichPlace)
	_, err = collect(replay.Watch(ctx, nil))
	equal(t, "field", fails(t, err, outdoors.CodeWhichPlace).Field, "place")
}

func TestWhatAReplayIsAskedIsChecked(t *testing.T) {
	replay := opened(t, yard)
	one := func(_ any, err error) error { return err }
	here := "weighbridge"
	for field, calls := range map[string][]func() error{
		"kind": {
			func() error { return one(replay.Visits(ctx, &outdoors.VisitsOptions{Kind: "boat"})) },
			func() error { return one(replay.Now(ctx, &outdoors.NowOptions{Kind: "boat", Place: here})) },
			func() error { return one(replay.At(ctx, "now", &outdoors.NowOptions{Kind: "boat", Place: here})) },
			func() error { return one(collect(replay.Watch(ctx, &outdoors.NowOptions{Kind: "boat", Place: here}))) },
			func() error { return one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Kind: "boat"}))) },
			func() error { return one(replay.Counts(ctx, &outdoors.CountsOptions{Kind: "boat"})) },
		},
		"limit": {
			func() error { return one(replay.Visits(ctx, &outdoors.VisitsOptions{Limit: outdoors.Ptr(0)})) },
			func() error { return one(replay.Events(ctx, &outdoors.EventsOptions{Limit: outdoors.Ptr(-1)})) },
		},
		"last": {
			func() error { return one(replay.Visits(ctx, &outdoors.VisitsOptions{Last: "x"})) },
			func() error { return one(replay.Events(ctx, &outdoors.EventsOptions{Last: "1h", Day: "2026-12-03"})) },
			func() error { return one(replay.Counts(ctx, &outdoors.CountsOptions{Last: "1h", Until: "now"})) },
		},
		"from": {
			func() error { return one(replay.Visits(ctx, &outdoors.VisitsOptions{Since: "soon"})) },
			func() error {
				return one(replay.Visits(ctx, &outdoors.VisitsOptions{Since: "2026-12-03", Until: "2026-10-27"}))
			},
			func() error { return one(replay.Events(ctx, &outdoors.EventsOptions{Since: "soon"})) },
			func() error { return one(replay.Counts(ctx, &outdoors.CountsOptions{Since: "soon"})) },
		},
		"to": {func() error { return one(replay.Visits(ctx, &outdoors.VisitsOptions{Until: "soon"})) }},
		"at": {
			func() error { return one(replay.At(ctx, "soon", &outdoors.NowOptions{Place: here})) },
			func() error { return one(replay.At(ctx, outdoors.Epoch(1e12), &outdoors.NowOptions{Place: here})) },
		},
		"since": {
			func() error { return one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Since: "soon"}))) },
			func() error {
				return one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Since: outdoors.Epoch(1e12)})))
			},
		},
		"bucket": {
			func() error { return one(replay.Counts(ctx, &outdoors.CountsOptions{Bucket: "week"})) },
			func() error { return one(replay.Counts(ctx, &outdoors.CountsOptions{Since: "2020-01-01"})) },
		},
	} {
		for i, call := range calls {
			equal(t, fmt.Sprint(field, i), fails(t, call(), outdoors.CodeInvalidParam).Field, field)
		}
	}
	_, err := replay.At(ctx, "2020-01-01", &outdoors.NowOptions{Place: here})
	equal(t, "status", fails(t, err, outdoors.CodeNoData).Status, 404)
}

// TestWhatIsCheckedFirst checks which error comes when several things are wrong, in the order a Yard checks them: first
// what can be told without the data (the kind, the limit), then the place and the stream, then the times (words like
// "soon" are passed on as they are, as to a unit, and only found wrong here).
func TestWhatIsCheckedFirst(t *testing.T) {
	replay := opened(t, yard)
	here, none := "weighbridge", outdoors.Ptr(0)
	type N = outdoors.NowOptions
	one := func(_ any, err error) error { return err }
	for want, calls := range map[string][]error{
		"kind": {
			one(replay.Now(ctx, &N{Place: "x", Kind: "boat"})),
			one(replay.At(ctx, "soon", &N{Place: "x", Kind: "boat"})),
			one(collect(replay.Watch(ctx, &N{Place: "x", Kind: "boat"}))),
			one(replay.Visits(ctx, &outdoors.VisitsOptions{Place: "x", Kind: "boat", Since: "soon"})),
			one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Place: "x", Stream: "x", Kind: "boat", Since: "soon"}))),
			one(replay.Counts(ctx, &outdoors.CountsOptions{Place: "x", Kind: "boat", Since: "soon"})),
		},
		"limit": {
			one(replay.Visits(ctx, &outdoors.VisitsOptions{Place: "x", Stream: "x", Kind: "boat", Since: "soon", Limit: none})),
			one(replay.Events(ctx, &outdoors.EventsOptions{Place: "x", Stream: "x", Since: "soon", Limit: none})),
		},
		"place": {
			one(replay.At(ctx, "soon", &N{Place: "x"})),
			one(replay.Visits(ctx, &outdoors.VisitsOptions{Place: "x", Stream: "x", Since: "soon"})),
			one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Place: "x", Stream: "x", Since: "soon"}))),
			one(replay.Events(ctx, &outdoors.EventsOptions{Place: "x", Stream: "x", Since: "soon"})),
			one(replay.Counts(ctx, &outdoors.CountsOptions{Place: "x", Since: "soon"})),
		},
		"stream": {
			one(replay.Visits(ctx, &outdoors.VisitsOptions{Stream: "x", Since: "soon"})),
			one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Stream: "x", Since: "soon"}))),
			one(replay.Events(ctx, &outdoors.EventsOptions{Stream: "x", Since: "soon"})),
		},
		"at": {one(replay.At(ctx, "soon", &N{Place: here}))},
		"from": {
			one(replay.Visits(ctx, &outdoors.VisitsOptions{Since: "soon"})),
			one(replay.Events(ctx, &outdoors.EventsOptions{Since: "soon"})),
			one(replay.Counts(ctx, &outdoors.CountsOptions{Since: "soon"})),
		},
		"since": {one(collect(replay.Follow(ctx, &outdoors.FollowOptions{Since: "soon"})))},
	} {
		for i, err := range calls {
			if e := outdoors.AsError(err); e == nil || e.Field != want {
				t.Errorf("%s %d: %v", want, i, err)
			}
		}
	}
}

// TestErrorsOfARecording checks them word for word.
func TestErrorsOfARecording(t *testing.T) {
	empty := replayOf(t, `,"places":[{"id":"p","alignment":{"state":"single"}},{"id":"q"}],"streams":[{"id":"s"}]`)
	stream, err := empty.Stream("s")
	must(t, stream, err)
	some := replayOf(t, "", closed(outdoorstest.MakeVisit("weighbridge-V000001", nil)))
	here := &outdoors.NowOptions{Place: "p"}
	type V = outdoors.VisitsOptions
	type C = outdoors.CountsOptions
	check := func(want string) func(any, error) {
		return func(_ any, err error) {
			t.Helper()
			e := outdoors.AsError(err)
			if e == nil {
				t.Fatalf("no error like %q: %v", want, err)
			}
			equal(t, "error", fmt.Sprintf("%s %d %s: %s", e.Code, e.Status, e.Field, e.Message), want)
		}
	}
	check("no_data 404 : place 'p' has no data")(empty.Now(ctx, here))
	check("no_data 0 at: there is no data yet")(empty.At(ctx, "now", here))
	check("no_data 404 : place 'p' has no data")(empty.At(ctx, "2026-12-03", here))
	check("no_data 404 : there is no data")(empty.Counts(ctx, nil))
	check("no_data 404 : place 'p' has no data")(empty.Counts(ctx, &C{Place: "p"}))
	check("no_data 404 : stream 's' has no data")(stream.Counts(ctx, nil))
	check("no_data 0 from: there is no data yet")(empty.Visits(ctx, &V{Last: "1h"}))
	check("no_data 404 : place 'q' has no alignment")(empty.Alignment(ctx, &outdoors.AlignmentOptions{Place: "q"}))
	check("no_data 0 : a recording holds no pictures")(empty.Picture(ctx, nil))
	check("not_found 404 place: no place 'x'")(empty.Place("x"))
	check("not_found 404 place: no place 'x'")(empty.Now(ctx, &outdoors.NowOptions{Place: "x"}))
	check("not_found 404 stream: no stream 'x'")(empty.Stream("x"))
	check("not_found 404 visit: no visit 'x'")(empty.Visit(ctx, "x"))
	check("which_place 0 place: there are several places, say which one: p, q")(empty.Now(ctx, nil))
	check("invalid_param 0 from: not a time: 'soon'")(empty.Visits(ctx, &V{Since: "soon"}))
	check("invalid_param 0 from: from (2026-12-03T00:00:00.000Z) is after to (2026-10-28T00:00:00.000Z)")(
		empty.Visits(ctx, &V{Since: "2026-12-03", Until: "2026-10-27"}))
	check("invalid_param 0 kind: kind is vehicle, person or all, not 'boat'")(empty.Visits(ctx, &V{Kind: "boat"}))
	check("invalid_param 0 limit: limit is a whole number, 1 or more, not 0")(
		empty.Visits(ctx, &V{Limit: outdoors.Ptr(0)}))
	check("invalid_param 0 bucket: bucket is hour or day, not 'week'")(
		empty.Counts(ctx, &C{Since: "2026-12-03", Until: "2026-12-04", Bucket: "week"}))
	check("invalid_param 0 bucket: more than 1000 buckets: ask for a shorter time")(
		empty.Counts(ctx, &C{Since: "2020-01-01", Until: "2026-12-04"}))
	check("invalid_param 0 bucket: more than 1000 buckets: ask for a shorter time or bucket=day")(
		empty.Counts(ctx, &C{Since: "2020-01-01", Until: "2026-12-04", Bucket: "hour"}))
	check("no_data 404 : place 'weighbridge' has data from 2026-12-03T05:31:20.000Z to 2026-12-03T05:34:02.000Z")(
		some.At(ctx, "2020-01-01", nil))
}

// TestTheTracksOfAMoment checks that the newest track of every camera that saw it then counts.
func TestTheTracksOfAMoment(t *testing.T) {
	const start, left, end = "2026-12-03T05:00:00.000Z", "2026-12-03T05:10:00.000Z", "2026-12-03T05:20:00.000Z"
	replay := replayOf(t, "", closed(outdoorstest.MakeVisit("weighbridge-V000001", With{"start": start, "end": end,
		"cameras": []any{With{"stream": "cam-a", "start": start, "end": end, "tracks": []string{"v1", "v2"}},
			With{"stream": "cam-b", "start": start, "end": left, "tracks": []string{"v3"}},
			With{"stream": "cam-c", "start": start, "end": end, "tracks": []string{}}}})))
	for at, want := range map[outdoors.When]With{
		left:                       {"cam-a": "v2", "cam-b": "v3"},
		"2026-12-03T05:10:00.001Z": {"cam-a": "v2"},
	} {
		now, err := replay.At(ctx, at, nil)
		same(t, string(at), must(t, now, err).Objects[0].Tracks, want)
	}
}

func TestTheOnlyPlaceNeedNotBeNamed(t *testing.T) {
	replay := replayOf(t, "", closed(outdoorstest.MakeVisit("weighbridge-V000001", nil)))
	now, err := replay.Now(ctx, nil)
	equal(t, "now", must(t, now, err).Place, "weighbridge")
	places, err := replay.Places(ctx)
	equal(t, "places", placeIDs(list(t, places, err)), "weighbridge")
	streams, err := replay.Streams(ctx)
	equal(t, "streams", streamIDs(list(t, streams, err)), "cam-a")
}

func TestAStreamWithoutAPlaceInARecording(t *testing.T) {
	replay := replayOf(t, `,"streams":[{"id":"x"}],"places":[{"id":"p"}]`,
		closed(outdoorstest.MakeVisit("weighbridge-V000001", With{"cameras": []string{"x"}})))
	narrowed, err := replay.Stream("x")
	_, err = must(t, narrowed, err).Now(ctx, nil)
	fails(t, err, outdoors.CodeWhichPlace)
	_, err = narrowed.Counts(ctx, nil)
	fails(t, err, outdoors.CodeWhichPlace)
	_, err = narrowed.Alignment(ctx, nil)
	fails(t, err, outdoors.CodeWhichPlace)
}

func TestTimesOfARecording(t *testing.T) {
	replay := opened(t, yard)
	here := &outdoors.NowOptions{Place: "weighbridge"}
	a, err1 := replay.At(ctx, "-15m", here)
	b, err2 := replay.At(ctx, "2026-12-03T06:45:00Z", here)
	equal(t, "time", must(t, a, err1).Time.Equal(*must(t, b, err2).Time), true)
	v, err := replay.Visits(ctx, &outdoors.VisitsOptions{Since: "2026-10-27", Until: "2026-10-27"})
	equal(t, "a day", len(must(t, v, err)), 4)
}

func TestNothingToTellOf(t *testing.T) {
	empty := replayOf(t, `,"places":[{"id":"p","alignment":{"state":"single"}},{"id":"q"}],"streams":[{"id":"s"}]`)
	narrowed, err := empty.Stream("s")
	must(t, narrowed, err)
	one := func(_ any, err error) error { return err }
	for i, call := range []func() error{
		func() error { return one(empty.Now(ctx, &outdoors.NowOptions{Place: "p"})) },
		func() error { return one(empty.At(ctx, "now", &outdoors.NowOptions{Place: "p"})) },
		func() error { return one(empty.At(ctx, "2026-12-03", &outdoors.NowOptions{Place: "p"})) },
		func() error { return one(empty.Counts(ctx, nil)) },
		func() error { return one(empty.Counts(ctx, &outdoors.CountsOptions{Place: "p"})) },
		func() error { return one(narrowed.Counts(ctx, nil)) },
		func() error { return one(empty.Visits(ctx, &outdoors.VisitsOptions{Last: "1h"})) },
		func() error { return one(empty.Alignment(ctx, &outdoors.AlignmentOptions{Place: "q"})) },
		func() error { return one(empty.Picture(ctx, nil)) },
	} {
		e := fails(t, call(), outdoors.CodeNoData)
		equal(t, fmt.Sprint(i, e.Message), e.Message != "", true)
	}
	a, err := empty.Alignment(ctx, &outdoors.AlignmentOptions{Place: "p"})
	equal(t, "alignment", must(t, a, err).State, "single")
	events, err := empty.Events(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "events", events.Describe(), "nothing")
	reports, err := collect(empty.Follow(ctx, nil))
	equal(t, "reports", len(list(t, reports, err)), 0)
}

func TestFollowAndWatchOfARecording(t *testing.T) {
	replay := opened(t, yard)
	all := strings.Fields(reportIDs(t, first(t, 99, replay.Follow(ctx, &outdoors.FollowOptions{Kind: "all"}))))
	equal(t, "all", fmt.Sprint(len(all), all[0]), "17loading-yard-V000002")
	some, err := collect(replay.Follow(ctx, &outdoors.FollowOptions{Place: "loading-yard", Since: "2026-10-27T10:00:00Z"}))
	equal(t, "some", reportIDs(t, list(t, some, err)), "loading-yard-V000003 loading-yard-V000004")
	zone, err := collect(replay.Follow(ctx, &outdoors.FollowOptions{Zone: "scale", Place: "weighbridge"}))
	equal(t, "zone", len(list(t, zone, err)) > 0, true)
	for _, r := range zone {
		equal(t, r.ID(), r.Passes() != nil || r.Stops() != nil, true)
	}
	place, err := replay.Place("weighbridge")
	seen, err := collect(must(t, place, err).Watch(ctx, &outdoors.NowOptions{Kind: "person"}))
	var counts []string
	for _, n := range list(t, seen, err) {
		counts = append(counts, fmt.Sprint(n.Vehicles, n.People))
	}
	equal(t, "pictures", strings.Join(counts, ", "), "0 1, 0 0, 0 0, 0 0, 0 1")
	seen, err = collect(replay.Watch(ctx, &outdoors.NowOptions{Place: "loading-yard"}))
	equal(t, "no pictures", len(list(t, seen, err)), 0)
	equal(t, "left", len(first(t, 1, replay.Follow(ctx, nil))), 1)
	equal(t, "left", len(first(t, 2, place.Watch(ctx, nil))), 2)
}

// TestFollowSinceAMoment checks that the visits come whose last time (the end, or the start and the length) is that moment
// or later.
func TestFollowSinceAMoment(t *testing.T) {
	const start = "2026-12-03T05:00:00Z"
	replay := replayOf(t, "",
		closed(outdoorstest.MakeVisit("a", With{"start": start, "end": "2026-12-03T05:10:00Z"})),
		closed(outdoorstest.MakeVisit("b", With{"start": start, "end": nil, "duration_s": 1200.4996, "state": "closed"})),
		closed(outdoorstest.MakeVisit("c", With{"start": start, "end": "2026-12-03T05:30:00Z"})),
	)
	for since, want := range map[string]string{"05:10:00.000": "a b c", "05:10:00.001": "b c", "05:20:00.500": "b c",
		"05:20:00.501": "c", "05:31": ""} {
		o := &outdoors.FollowOptions{Since: outdoors.When("2026-12-03T" + since + "Z")}
		reports, err := collect(replay.Follow(ctx, o))
		got := strings.Fields(reportIDs(t, list(t, reports, err)))
		slices.Sort(got)
		equal(t, since, strings.Join(got, " "), want)
	}
}

func TestAnEndedContextEndsALoop(t *testing.T) {
	ended, cancel := context.WithCancel(ctx)
	defer cancel()
	replay := opened(t, yard)
	n := 0
	var last error
	for _, err := range replay.Follow(ended, nil) {
		n++
		last = err
		cancel()
	}
	equal(t, "how many", n, 2)
	equal(t, "cause", errors.Is(fails(t, last, outdoors.CodeTransport), context.Canceled), true)
	_, err := collect(replay.Watch(ended, &outdoors.NowOptions{Place: "weighbridge"}))
	equal(t, "message", fails(t, err, outdoors.CodeTransport).Message, "replay: context canceled")
}

func TestTheLastVersionOfAVisitCounts(t *testing.T) {
	visit := func(id string, with With) With { return outdoorstest.MakeVisit(id, with) }
	replay := replayOf(t, "",
		closed(visit("a", With{"rev": 3, "type": "car"})),
		closed(visit("a", With{"rev": 2, "type": "tractor"})),
		said{"visit", With{"change": "merged", "visit": visit("a", With{"rev": 3, "state": "merged", "type": "utv"})}},
		closed(visit("b", With{"rev": 1})),
	)
	v, err := replay.Visits(ctx, nil)
	same(t, "visits", ids(must(t, v, err)), []string{"b"})
	v, err = replay.Visits(ctx, &outdoors.VisitsOptions{State: "merged"})
	equal(t, "merged", v[0].ID()+" "+*must(t, v, err)[0].Type(), "a utv")
	// Follow gives every visit as it was when it first closed, as the live stream did
	reports, err := collect(replay.Follow(ctx, nil))
	equal(t, "followed", reportIDs(t, list(t, reports, err)), "a b")
	equal(t, "as it was", *reports[0].Type(), "car")
}

func TestAVersionWithoutANumberIsTheOldest(t *testing.T) {
	without := outdoorstest.MakeVisit("a", With{"type": "utv"})
	without["rev"] = nil
	replay := replayOf(t, "", closed(outdoorstest.MakeVisit("a", With{"rev": 1, "type": "car"})), closed(without))
	v, err := replay.Visits(ctx, nil)
	equal(t, "how many", len(must(t, v, err)), 1)
	equal(t, "type", *v[0].Type(), "car")
}

func TestEventsOfOneMomentComeByTheirIDs(t *testing.T) {
	var messages []said
	for _, id := range []any{"b", nil, "a"} {
		e := outdoorstest.MakeEvent("stopped", nil)
		e["id"] = id
		messages = append(messages, said{"event", e})
	}
	events, err := replayOf(t, "", messages...).Events(ctx, nil)
	var got []string
	for _, e := range must(t, events, err) {
		got = append(got, outdoors.Or(e.ID, "none"))
	}
	equal(t, "ids", strings.Join(got, " "), "none a b")
}

func TestDaysShareNothing(t *testing.T) {
	const last, first = "2026-12-02T23:59:59.999Z", "2026-12-03T00:00:00.000Z"
	var messages []said
	for id, at := range map[string]string{"a": last, "b": first} {
		messages = append(messages, closed(outdoorstest.MakeVisit(id, With{"start": at, "end": at})),
			said{"event", outdoorstest.MakeEvent("stopped", With{"id": id, "time": at})})
	}
	replay := replayOf(t, "", messages...)
	for day, id := range map[outdoors.When]string{"2026-12-02": "a", "2026-12-03": "b"} {
		v, err := replay.Visits(ctx, &outdoors.VisitsOptions{Day: day})
		equal(t, "visits of "+string(day), strings.Join(ids(must(t, v, err)), " "), id)
		e, err := replay.Events(ctx, &outdoors.EventsOptions{Day: day})
		equal(t, "events of "+string(day), len(must(t, e, err)), 1)
		equal(t, "events of "+string(day), *e[0].ID, id)
	}
}

func TestAStreamHasItsOwnFirstAndNewestData(t *testing.T) {
	a := outdoorstest.MakeVisit("a", With{"cameras": []string{"cam-a"}, "start": "2026-12-03T05:00:00Z",
		"end": "2026-12-03T05:10:00Z"})
	b := outdoorstest.MakeVisit("b", With{"cameras": []string{"cam-b"}, "start": "2026-12-03T04:00:00Z",
		"end": "2026-12-03T06:00:00Z"})
	late := outdoorstest.MakeEvent("crossed", With{"stream": "cam-b", "time": "2026-12-03T07:00:00Z", "id": "late"})
	replay := replayOf(t, "", closed(a), closed(b), said{"event", late})
	ofA, err := replay.Stream("cam-a")
	must(t, ofA, err)
	for want, o := range map[string]outdoors.VisitsOptions{
		"a":  {Last: "1m"},
		"a ": {Since: "+00:10:00"},
		"":   {Since: "+00:10:00.001"},
	} {
		v, err := ofA.Visits(ctx, &o)
		equal(t, fmt.Sprintf("%+v", o), strings.Join(ids(must(t, v, err)), " "), strings.TrimSpace(want))
	}
	events, err := replay.Events(ctx, &outdoors.EventsOptions{Last: "1m"})
	equal(t, "events", len(must(t, events, err)) == 1 && *events[0].ID == "late", true)
	_, err = replay.Visits(ctx, &outdoors.VisitsOptions{Since: "+00:10:00"}) // only a stream has a start
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "from")
}

func TestNobodyIsStillThereWhenNothingIsKnownOfThePlace(t *testing.T) {
	opened := func(place string) said {
		v := outdoorstest.MakeVisit(place, With{"place": place, "start": "2026-12-03T05:00:00Z", "end": nil, "duration_s": 60.0})
		return said{"visit", With{"change": "opened", "visit": v}}
	}
	header := `,"streams":[{"id":"a","place":"played","kind":"recording"},{"id":"b","place":"seen","kind":"camera"}]`
	late := outdoorstest.MakeEvent("stopped", With{"place": "elsewhere", "time": "2026-12-03T06:00:00Z", "visit": nil})
	replay := replayOf(t, header, opened("played"), opened("seen"), said{"event", late})
	for since, want := range map[outdoors.When]string{
		"2026-12-03T05:01:00Z":     "played seen",
		"2026-12-03T05:01:00.001Z": "seen",
		"2026-12-03T06:00:00Z":     "seen",
		"2026-12-03T06:00:00.001Z": "",
	} {
		v, err := replay.Visits(ctx, &outdoors.VisitsOptions{Since: since})
		equal(t, string(since), strings.Join(ids(must(t, v, err)), " "), want)
	}
	v, err := replay.Visits(ctx, &outdoors.VisitsOptions{Until: "2026-12-03T07:00:00Z"})
	equal(t, "until", strings.Join(ids(must(t, v, err)), " "), "played seen")
}

func TestASavedStretchOfTime(t *testing.T) {
	gone := closed(outdoorstest.MakeVisit("a", With{"start": "2026-12-03T05:00:00Z", "end": "2026-12-03T05:10:00Z"}))
	open := outdoorstest.MakeVisit("b", With{"start": "2026-12-03T05:05:00Z", "end": nil, "duration_s": 600.0})
	here := said{"visit", With{"visit": open}}
	times := func(r *outdoors.Replay) string { return fmt.Sprint(r.ToMap()["start"], " ", r.ToMap()["end"]) }
	visits := func(r *outdoors.Replay, since outdoors.When) string {
		v, err := r.Visits(ctx, &outdoors.VisitsOptions{Since: since})
		return strings.Join(ids(must(t, v, err)), " ")
	}
	since := replayOf(t, `,"from":"2026-12-03T05:04:00Z"`, gone, here)
	equal(t, "from", times(since), "2026-12-03T05:04:00.000Z 2026-12-03T05:15:00.000Z")
	now, err := since.At(ctx, "2026-12-03T05:15:05Z", nil)
	equal(t, "without a to as of any recording", must(t, now, err).Vehicles, 1)
	until := replayOf(t, `,"to":"2026-12-03T05:06:00Z"`, gone, here)
	equal(t, "to", times(until), "2026-12-03T05:00:00.000Z 2026-12-03T05:06:00.000Z")
	equal(t, "at its end", visits(until, "now"), "a b")
	equal(t, "after its end", visits(until, "2026-12-03T05:06:00.001Z"), "a")
	_, err = until.At(ctx, "2026-12-03T05:06:00.001Z", nil)
	fails(t, err, outdoors.CodeNoData)
	past := replayOf(t, `,"from":"2026-12-03T08:00:00Z","to":"2026-12-03T09:00:00Z"`, gone, here)
	equal(t, "nothing", times(past), "<nil> <nil>")
	equal(t, "all", visits(past, ""), "a b")
	equal(t, "since", visits(past, "2026-12-03T05:00:00Z"), "a")
	_, err = past.Now(ctx, nil)
	equal(t, "nothing", fails(t, err, outdoors.CodeNoData).Message, "place 'weighbridge' has no data")
}

func TestWhenAVisitWasLastSeenAtAPastMoment(t *testing.T) {
	var cameras []any
	for n, view := range [][2]any{{"05:01", "05:02"}, {"05:03", "05:04"}, {"05:06", nil}} {
		camera := With{"stream": fmt.Sprint("cam-", n), "start": fmt.Sprint("2026-12-03T", view[0], ":00Z"), "end": nil}
		if view[1] != nil {
			camera["end"] = fmt.Sprint("2026-12-03T", view[1], ":00Z")
		}
		cameras = append(cameras, camera)
	}
	replay := replayOf(t, "", closed(outdoorstest.MakeVisit("a", With{"start": "2026-12-03T05:00:00Z",
		"end": "2026-12-03T05:10:00Z", "cameras": cameras})))
	for at, seen := range map[string]string{"05:00:30": "05:00:00", "05:02:30": "05:02:00", "05:05:00": "05:04:00"} {
		now, err := replay.At(ctx, outdoors.When("2026-12-03T"+at+"Z"), nil)
		same(t, at, must(t, now, err).Objects[0].Raw["seen"], "2026-12-03T"+seen+".000Z")
	}
}

func TestAVisitWithoutALengthWasLastSeenWhenItCame(t *testing.T) {
	const start = "2026-12-03T05:00:00.000Z"
	visit := outdoorstest.MakeVisit("a", With{"start": start, "end": nil})
	visit["duration_s"] = nil
	replay := replayOf(t, "", said{"visit", With{"change": "opened", "visit": visit}})
	same(t, "times", []any{replay.ToMap()["start"], replay.ToMap()["end"]}, []string{start, start})
	v, err := replay.Visits(ctx, &outdoors.VisitsOptions{MinS: outdoors.Ptr(0.0)})
	equal(t, "at least no time", len(must(t, v, err)), 1)
	v, err = replay.Visits(ctx, &outdoors.VisitsOptions{MinS: outdoors.Ptr(0.001)})
	equal(t, "at least a moment", len(must(t, v, err)), 0)
}

func TestPlacesAndStreamsThatOnlyMessagesName(t *testing.T) {
	without := outdoorstest.MakeVisit("b", nil)
	without["place"] = nil
	replay := replayOf(t, "",
		closed(outdoorstest.MakeVisit("a", With{"place": "yard", "cameras": []string{"cam-x"}})),
		said{"alignment", With{"place": "gate", "state": "single"}},
		said{"now", With{"place": "shed", "time": "2026-12-03T05:00:00Z", "objects": []any{}}},
		said{"now", With{"place": "nowhere"}},
		said{"stream", With{"id": "cam-y", "place": "gate", "kind": "camera"}},
		closed(without),
	)
	places, err := replay.Places(ctx)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "places", places.Describe(), "yard: 1 stream (cam-x)\ngate: 1 stream (cam-y)\nshed: 0 streams")
	same(t, "a place", places[0], With{"id": "yard", "name": "yard", "streams": []string{"cam-x"}, "live": false})
	streams, err := replay.Streams(ctx)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "streams", streams.Describe(),
		"cam-y: camera at gate\ncam-x: recording at yard, stored\ncam-a: recording, stored")
	a, err := replay.Alignment(ctx, &outdoors.AlignmentOptions{Place: "gate"})
	equal(t, "alignment", must(t, a, err).Describe(), "gate: one camera, nothing to align")
}

func TestAPastMomentHasTheAlignmentOfItsTime(t *testing.T) {
	state := func(replay *outdoors.Replay, at outdoors.When) string {
		now, err := replay.At(ctx, at, &outdoors.NowOptions{Place: "weighbridge"})
		if a := must(t, now, err).Alignment; a != nil {
			return *a.State
		}
		return "none"
	}
	last := func(replay *outdoors.Replay) string {
		a, err := replay.Alignment(ctx, nil)
		return must(t, a, err).State
	}
	told := func(state, updated string) string {
		return `{"place":"weighbridge","state":"` + state + `","updated":` + updated + "}"
	}
	const places = `,"places":[{"id":"weighbridge","alignment":{"state":"aligned"}}]`
	visit := closed(outdoorstest.MakeVisit("a", With{"start": "2026-12-03T05:00:00Z", "end": "2026-12-03T06:00:00Z"}))
	// what is in the header is how it was when the recording was made
	replay := replayOf(t, places, visit)
	equal(t, "then", state(replay, "2026-12-03T05:30:00Z"), "none")
	equal(t, "at the end", last(replay), "aligned")
	now, err := replay.Now(ctx, nil)
	equal(t, "now", must(t, now, err).Alignment == nil, true)
	replay = replayOf(t, places+`,"alignments":[`+told("weak", `"2026-12-03T05:20:00Z"`)+"]", visit,
		said{"alignment", json.RawMessage(told("failed", `"2026-12-03T05:40:00Z"`))})
	for at, want := range map[outdoors.When]string{"05:19:59.999": "none", "05:20:00": "weak", "05:39:59": "weak",
		"05:40:00": "failed", "06:00:00": "failed"} {
		equal(t, string(at), state(replay, "2026-12-03T"+at+"Z"), want)
	}
	equal(t, "at the end", last(replay), "failed")
	now, err = replay.At(ctx, "2026-12-03T05:20:00Z", nil)
	equal(t, "words", strings.HasSuffix(must(t, now, err).Describe(), "cameras only roughly aligned"), true)
	// one that says no time counts for all times
	replay = replayOf(t, places+`,"alignments":[`+told("learning", "null")+"]", visit)
	equal(t, "without a time", state(replay, "2026-12-03T05:00:00Z"), "learning")
	// and one that only its message says a time of counts from then on
	r, err := outdoors.DecodeRecording(strings.NewReader(`{"schema":"om3-record-1"` + places + "}\n" +
		`{"id":1,"time":"2026-12-03T05:30:00Z","kind":"alignment","data":` + told("weak", "null") + "}\n" +
		`{"id":2,"kind":"now","data":{"place":"weighbridge","time":"2026-12-03T05:00:00Z","objects":[]}}` + "\n" +
		`{"id":3,"kind":"event","data":{"place":"weighbridge","time":"2026-12-03T06:00:00Z","kind":"stopped"}}`))
	replay = outdoors.NewReplay(must(t, r, err))
	equal(t, "before", state(replay, "2026-12-03T05:29:59Z"), "none")
	equal(t, "after", state(replay, "2026-12-03T05:30:00Z"), "weak")
}

func TestANowMessageTellsOfTheNextFiveSeconds(t *testing.T) {
	replay := replayOf(t, "", closed(outdoorstest.MakeVisit("weighbridge-V000001", nil)),
		said{"now", With{"place": "weighbridge", "time": "2026-12-03T05:33:00Z",
			"objects": []any{With{"id": "x", "kind": "vehicle"}}}})
	for at, want := range map[outdoors.When]string{"05:33:05": "x", "05:33:05.001": "weighbridge-V000001",
		"05:32:59": "weighbridge-V000001", "05:34:07": ""} {
		now, err := replay.At(ctx, "2026-12-03T"+at+"Z", nil)
		var objects []string
		for _, o := range must(t, now, err).Objects {
			objects = append(objects, o.ID)
		}
		equal(t, string(at), strings.Join(objects, " "), want)
	}
	for _, at := range []outdoors.When{"2026-12-03T05:34:07.001Z", "2026-12-03T05:31:19.999Z"} {
		_, err := replay.At(ctx, at, nil)
		equal(t, "message", fails(t, err, outdoors.CodeNoData).Message,
			"place 'weighbridge' has data from 2026-12-03T05:31:20.000Z to 2026-12-03T05:34:02.000Z")
	}
}

func buckets(t testing.TB, replay *outdoors.Replay, o *outdoors.CountsOptions) string {
	t.Helper()
	c, err := replay.Counts(ctx, o)
	var out []string
	for _, b := range must(t, c, err).Buckets {
		out = append(out, fmt.Sprint(b.Arrived, b.Left))
	}
	return strings.Join(out, ", ")
}

func TestCountsAtTheEdges(t *testing.T) {
	const hour = "2026-12-03T05:00:00.000Z"
	type O = outdoors.CountsOptions
	replay := replayOf(t, "",
		closed(outdoorstest.MakeVisit("a", With{"start": hour, "end": "2026-12-03T06:00:00.000Z"})),
		closed(outdoorstest.MakeVisit("b", With{"start": "2026-12-03T05:30:00.000Z", "end": nil})),
		closed(outdoorstest.MakeVisit("c", With{"start": "2026-12-03T05:59:59.999Z", "end": "2026-12-03T06:00:00.000Z",
			"duration_s": 0.0005})),
		said{"event", outdoorstest.MakeEvent("stopped", With{"time": "2026-12-03T06:30:00.000Z"})},
	)
	equal(t, "one hour", buckets(t, replay, &O{Since: hour, Until: "2026-12-03T06:00:00Z"}), "3 0")
	two := &O{Since: hour, Until: "2026-12-03T06:00:00.001Z"}
	equal(t, "and a moment", buckets(t, replay, two), "3 0, 0 2")
	c, err := replay.Counts(ctx, two)
	equal(t, "stays", fmt.Sprint(*must(t, c, err).Total.MeanS, *c.Total.LongestS), "1800.001 3600")
	equal(t, "a moment", buckets(t, replay, &O{Since: hour, Until: hour}), "1 0")
	equal(t, "all", buckets(t, replay, nil), "3 0, 0 2")
	equal(t, "two hours", buckets(t, opened(t, yard), &O{Place: "weighbridge", Since: "2026-12-03T05:00:00Z",
		Until: "2026-12-03T07:00:00Z"}), "3 2, 7 7")
}

func TestCountsOfAThousandBucketsAtMost(t *testing.T) {
	replay := opened(t, yard)
	start := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	end := start.Add(1000 * time.Hour)
	o := &outdoors.CountsOptions{Since: outdoors.Time(start), Until: outdoors.Time(end)}
	c, err := replay.Counts(ctx, o)
	equal(t, "buckets", len(must(t, c, err).Buckets), 1000)
	o.Until = outdoors.Time(end.Add(time.Millisecond)) // hours would be too many
	days, err := replay.Counts(ctx, o)
	equal(t, "days", fmt.Sprint(*must(t, days, err).Bucket, " ", len(days.Buckets)), "day 42")
	o.Bucket = "day"
	asked, err := replay.Counts(ctx, o)
	equal(t, "the same", must(t, asked, err).Describe(), days.Describe())
	o.Bucket = "hour"
	_, err = replay.Counts(ctx, o)
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "bucket")
}

// TestCountsOfATimeWithoutData checks that what is not given is the data's, or the other end where all the data is
// beyond that.
func TestCountsOfATimeWithoutData(t *testing.T) {
	replay := opened(t, yard)
	for at, o := range map[string]outdoors.CountsOptions{
		"2020-01-01 10:00": {Place: "weighbridge", Until: "2020-01-01T10:00:00Z"},
		"2030-01-01 10:00": {Place: "weighbridge", Since: "2030-01-01T10:00:00Z"},
	} {
		c, err := replay.Counts(ctx, &o)
		equal(t, "from", must(t, c, err).Start.Format("2006-01-02 15:04"), at)
		equal(t, "to", c.End.Format("2006-01-02 15:04"), at)
		equal(t, "nothing", buckets(t, replay, &o), "0 0")
	}
}

func TestCountsFromOrToAMoment(t *testing.T) {
	replay := opened(t, yard)
	moment := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	counted := func(o outdoors.CountsOptions) [2]time.Time {
		o.Bucket = "day"
		c, err := replay.Counts(ctx, &o)
		return [2]time.Time{*must(t, c, err).Start, *c.End}
	}
	whole := counted(outdoors.CountsOptions{})
	equal(t, "from", counted(outdoors.CountsOptions{Since: outdoors.Time(moment)}), [2]time.Time{moment, whole[1]})
	equal(t, "to", counted(outdoors.CountsOptions{Until: outdoors.Time(moment)}), [2]time.Time{whole[0], moment})
	_, err := replay.Counts(ctx, &outdoors.CountsOptions{Place: "nowhere", Since: outdoors.Time(moment),
		Until: outdoors.Time(moment.Add(time.Hour))})
	equal(t, "no such place", fails(t, err, outdoors.CodeInvalidParam).Field, "place")
}

// source is a yard or a recording.
type source interface {
	Visits(context.Context, *outdoors.VisitsOptions) (outdoors.Visits, error)
	Counts(context.Context, *outdoors.CountsOptions) (*outdoors.Counts, error)
}

// sources are a recording of some visits, and a yard that has them.
func sources(t testing.TB, header string, visits ...With) map[string]source {
	t.Helper()
	var messages []said
	for _, v := range visits {
		messages = append(messages, said{"visit", With{"change": v["state"], "visit": v}})
	}
	r, err := outdoors.DecodeRecording(strings.NewReader(linesOf(t, header, messages...)))
	fake := outdoorstest.New(&outdoorstest.Options{Recording: must(t, r, err)})
	return map[string]source{"a recording": replayOf(t, header, messages...), "a yard": yardOf(t, fake)}
}

// TestCountsOfAPlaceWithoutData checks that the answer is nothing with both ends given, and that there is none with an open
// end.
func TestCountsOfAPlaceWithoutData(t *testing.T) {
	type O = outdoors.CountsOptions
	header := `,"places":[{"id":"a"},{"id":"b"}]`
	for what, s := range sources(t, header, outdoorstest.MakeVisit("v", With{"place": "a"})) {
		for words, o := range map[string]O{
			"b, vehicles, 2026-12-03 00:00:00Z to 2026-12-04 00:00:00Z: 0 came, 0 left": {Day: "2026-12-03", Bucket: "day"},
			"b, vehicles, 2026-12-03 01:00:00Z to 02:30:00Z: 0 came, 0 left": {Since: "2026-12-03T01:00:00Z",
				Until: "2026-12-03T02:30:00Z"},
		} {
			o.Place = "b"
			c, err := s.Counts(ctx, &o)
			equal(t, what, must(t, c, err).Describe(), words)
		}
		for _, o := range []O{{}, {Since: "2026-12-03"}, {Until: "2026-12-03"}} {
			o.Place = "b"
			_, err := s.Counts(ctx, &o)
			fails(t, err, outdoors.CodeNoData)
		}
	}
}

func TestStaysOfAtLeastThatLength(t *testing.T) {
	visits := []With{
		outdoorstest.MakeVisit("a", With{"duration_s": 60.0}),
		outdoorstest.MakeVisit("b", With{"end": nil}),
		outdoorstest.MakeVisit("c", With{"duration_s": 59.999}),
	}
	for what, s := range sources(t, "", visits...) {
		v, err := s.Visits(ctx, nil)
		equal(t, what, strings.Join(ids(must(t, v, err)), " "), "a b c")
		for least, want := range map[float64]string{0: "a b c", 0.001: "a c", 59.999: "a c", 60: "a", 60.001: ""} {
			v, err := s.Visits(ctx, &outdoors.VisitsOptions{MinS: &least})
			equal(t, fmt.Sprint(what, " ", least), strings.Join(ids(must(t, v, err)), " "), want)
		}
		// what the unit refuses, both refuse
		for _, least := range []float64{-1, 2e8} {
			_, err := s.Visits(ctx, &outdoors.VisitsOptions{MinS: &least})
			equal(t, fmt.Sprint(what, " ", least), fails(t, err, outdoors.CodeInvalidParam).Field, "min_s")
			_, err = s.Counts(ctx, &outdoors.CountsOptions{MinS: &least})
			equal(t, fmt.Sprint(what, " counts ", least), fails(t, err, outdoors.CodeInvalidParam).Field, "min_s")
		}
		_, err = s.Visits(ctx, &outdoors.VisitsOptions{State: "gone"})
		equal(t, fmt.Sprint(what, " state"), fails(t, err, outdoors.CodeInvalidParam).Field, "state")
	}
}

// TestFiltersThatTheUnitRefusesAreRefused: a state the unit does not know, and a shortest stay that is no number of
// seconds from 0 to 1e8, are refused in the unit's words; the counts look at the shortest stay last.
func TestFiltersThatTheUnitRefusesAreRefused(t *testing.T) {
	r := opened(t, yard)
	minus, big, half := -1.0, 2e8, -1.5
	for _, c := range []struct {
		work         func() error
		field, words string
	}{
		{func() error { _, err := r.Visits(ctx, &outdoors.VisitsOptions{State: "gone"}); return err },
			"state", "state is open, closed, merged, not 'gone'"},
		{func() error { _, err := r.Visits(ctx, &outdoors.VisitsOptions{MinS: &minus}); return err },
			"min_s", "min_s is a number of seconds from 0 to 1e+08, not '-1'"},
		{func() error { _, err := r.Visits(ctx, &outdoors.VisitsOptions{MinS: &big}); return err },
			"min_s", "min_s is a number of seconds from 0 to 1e+08, not '200000000'"},
		{func() error { _, err := r.Counts(ctx, &outdoors.CountsOptions{MinS: &half}); return err },
			"min_s", "min_s is a number of seconds from 0 to 1e+08, not '-1.5'"},
		{func() error {
			_, err := r.Counts(ctx, &outdoors.CountsOptions{MinS: &minus, Bucket: "week"})
			return err
		},
			"bucket", "bucket is hour or day, not 'week'"},
	} {
		e := fails(t, c.work(), outdoors.CodeInvalidParam)
		equal(t, c.words, e.Field+" "+e.Message, c.field+" "+c.words)
	}
	least := 0.5
	v, err := r.Visits(ctx, &outdoors.VisitsOptions{MinS: &least, State: "closed"})
	equal(t, "some", len(must(t, v, err)) > 0, true)
	for _, report := range v {
		equal(t, report.ID(), report.State(), "closed")
	}
}

func TestTheBusyRecording(t *testing.T) {
	replay := outdoors.NewReplay(recordingOf(t, "busy-synthetic.ndjson.gz"))
	v, err := replay.Visits(ctx, &outdoors.VisitsOptions{Kind: "all"})
	equal(t, "visits", len(must(t, v, err)), 150)
	s, err := replay.Summary()
	equal(t, "summary", must(t, s, err).Visits, 150)
	v, err = replay.Visits(ctx, nil)
	same(t, "not complete", must(t, v, err).Summary().ToMap()["not_complete"], 31)
}

func TestMessagesGiveCopies(t *testing.T) {
	m := opened(t, yard).Messages()[0]
	clear(m.ToMap()["data"].(map[string]any))
	equal(t, "data", len(m.Data()) > 0, true)
}

// TestAStayThatIsTooLongToBeTrue checks that times stay within the calendar.
func TestAStayThatIsTooLongToBeTrue(t *testing.T) {
	open := outdoorstest.MakeVisit("weighbridge-V000001", With{"end": nil})
	open["duration_s"] = 1e12
	replay := replayOf(t, "", closed(open))
	equal(t, "words", strings.HasSuffix(replay.Describe(), "2026-12-03 05:31:20Z to 9999-12-31 23:59:59Z"), true)
	fake := outdoorstest.New(nil)
	news := []With{open, outdoorstest.MakeVisit("weighbridge-V000001", With{"rev": 2})}
	fake.OnIdle(func() error {
		fake.Publish("visit", With{"visit": news[0]})
		news = news[1:]
		return nil
	})
	equal(t, "followed", first(t, 1, yardOf(t, fake).Follow(ctx, nil))[0].ID(), "weighbridge-V000001")
}

func TestARecordingThatEndsWithTheCalendar(t *testing.T) {
	replay := replayOf(t, "", closed(outdoorstest.MakeVisit("a", With{"start": "9999-12-31T23:59:50Z",
		"end": "9999-12-31T23:59:59.999Z"})))
	now, err := replay.Now(ctx, nil)
	equal(t, "vehicles", must(t, now, err).Vehicles, 1)
}

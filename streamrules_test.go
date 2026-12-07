package pdiggeroutdoors

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The rules of section 4 of the contract one by one: where a stream goes on, what counts as new, when it gives up. Each
// test is a script of a unit (flows_test.go plays it).

const t0 = "2026-12-03T05:00:00.000Z"

// text is a value as JSON.
func text(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// event is an event of an event stream (id "" is none).
func event(name string, data any, id string) string {
	if id != "" {
		id = "id: " + id + "\n"
	}
	return id + "event: " + name + "\ndata: " + text(data) + "\n\n"
}

// helloAt is the first event of a connection: the newest number of the log, and the unit's time (nil is none).
func helloAt(id, at any) string {
	return event("hello", map[string]any{"boot": "b1", "id": id, "time": at}, "")
}

func helloOf(id any) string { return helloAt(id, t0) }

// bootOf is a hello of a unit that has started anew.
func bootOf(boot string, id int) string {
	return event("hello", map[string]any{"boot": boot, "id": id, "time": t0}, "")
}

// aVisit is a closed visit. With "end" nil it is open.
func aVisit(id string, with map[string]any) map[string]any {
	v := map[string]any{"id": id, "place": "weighbridge", "kind": "vehicle", "type": "semi_trailer", "state": "closed",
		"start": "2026-12-03T05:31:20.000Z", "end": "2026-12-03T05:34:02.000Z", "duration_s": 161.8, "rev": 1,
		"cameras": []any{map[string]any{"stream": "cam-a"}}}
	for k, x := range with {
		v[k] = x
	}
	if v["end"] == nil {
		v["state"] = "open"
	}
	return v
}

func visitEvent(id int, change string, visit map[string]any) string {
	return event("visit", map[string]any{"change": change, "visit": visit}, strconv.Itoa(id))
}

func closedVisit(id int, visit string) string { return visitEvent(id, "closed", aVisit(visit, nil)) }

// oldVisit is a closed visit of a unit that does not count versions.
func oldVisit(id int, visit string) string {
	return visitEvent(id, "closed", aVisit(visit, map[string]any{"rev": nil}))
}

// live: the live stream is asked for, and sends these pieces. last is the number it goes on from ("" is none).
func liveOf(query map[string]any, last string, chunks []string) exchangeOf {
	x := exchangeOf{Request: map[string]any{"path": "/api/v3/live", "query": query}}
	if last != "" {
		x.Request["last_event_id"] = last
	}
	x.Reply.Chunks = chunks
	return x
}

func liveVisits(last string, chunks ...string) exchangeOf {
	return liveOf(map[string]any{"kinds": "visit"}, last, chunks)
}

func liveAll(last string, chunks ...string) exchangeOf { return liveOf(map[string]any{}, last, chunks) }

// broken is a stream that breaks at its end.
func broken(x exchangeOf) exchangeOf {
	x.Reply.End = "break"
	return x
}

func getOf(path string, query map[string]any, status int, reply any) exchangeOf {
	x := exchangeOf{Request: map[string]any{"path": "/api/v3" + path, "query": query}}
	x.Reply.Status, x.Reply.JSON = status, json.RawMessage(text(reply))
	return x
}

// historyOf: the closed visits since then are asked for; the page is of the time from start on (nil is not said).
func historyOf(since string, start any, visits ...map[string]any) exchangeOf {
	return getOf("/visits", map[string]any{"kind": "vehicle", "state": "closed", "from": since, "order": "asc",
		"limit": "200"}, 200, map[string]any{"items": append([]map[string]any{}, visits...), "next": nil, "from": start, "to": t0})
}

var (
	namesAsked = []exchangeOf{
		getOf("/places", map[string]any{}, 200, map[string]any{"items": []any{map[string]any{"id": "weighbridge",
			"zones": []any{map[string]any{"id": "scale", "name": "Scale"}}}}}),
		getOf("/streams", map[string]any{}, 200, map[string]any{"items": []any{map[string]any{"id": "cam-a",
			"place": "weighbridge"}}}),
	}
	noNames = getOf("/places", map[string]any{}, 404, map[string]any{"error": map[string]any{"code": "no_data"}})
)

// steps puts exchanges and lists of them together.
func steps(parts ...any) (out []exchangeOf) {
	for _, p := range parts {
		switch p := p.(type) {
		case exchangeOf:
			out = append(out, p)
		case []exchangeOf:
			out = append(out, p...)
		}
	}
	return out
}

// played is what a script gives: the ids of the visits. It must be asked exactly what it says, in both modes.
func played(t *testing.T, call string, args flowArgs, exchanges []exchangeOf) string {
	t.Helper()
	modes := []bool{true}
	if call == "follow" {
		modes = []bool{true, false}
	}
	var said string
	for _, advanced := range modes {
		got := play(t, &flow{Call: call, Args: args, Exchanges: exchanges}, advanced)
		sameData(t, fmt.Sprint("wrong requests, advanced mode ", advanced), got["wrong"], []string{})
		is(t, "requests", got["requests"].(int), len(exchanges))
		is(t, "end", got["end"], any("script"))
		var ids []string
		for _, item := range got["items"].([]any) {
			head, _, _ := strings.Cut(item.(string), ",")
			ids = append(ids, head[strings.LastIndex(head, " ")+1:])
		}
		said = strings.Join(ids, " ")
		if advanced && call == "follow" {
			defer func(want string) { is(t, "both modes", said, want) }(said)
		}
	}
	return said
}

// ---- 4.2 connecting again -------------------------------------------------------------------------------------------

func TestReconnectingUsesTheLatestOpaqueReplayScope(t *testing.T) {
	first, next := "one+/ ?&=é", " second&+%2F "
	scoped := func(scope string) string { return event("hello", map[string]any{"replay_scope": scope}, "") }
	is(t, "visits", played(t, "live", flowArgs{Since: "-15m"}, steps(
		namesAsked,
		broken(liveOf(map[string]any{"since": "-15m"}, "", []string{scoped(first)})),
		broken(liveOf(map[string]any{"replay_scope": first}, "", []string{scoped(next), closedVisit(7, "v7")})),
		broken(liveOf(map[string]any{"replay_scope": next}, "7", []string{helloOf(8)})),
		liveAll("7", closedVisit(8, "v8")),
	)), "v7 v8")
}

func TestWhatComesAfterByeWaitsForTheNextConnection(t *testing.T) {
	// bye is the end, also when the connection stays open; what came in the same piece is still given
	bye := event("bye", map[string]any{"reason": "max_s"}, "")
	is(t, "visits", played(t, "follow", flowArgs{Kind: "all"}, steps(
		liveVisits("", helloOf(1), closedVisit(2, "v2")+bye+closedVisit(3, "v3"), closedVisit(4, "v4")),
		namesAsked,
		broken(liveVisits("3", helloOf(4), closedVisit(4, "v4"))),
		liveVisits("4", helloOf(4)),
	)), "v2 v3 v4")
}

// ---- 4.3 messages ---------------------------------------------------------------------------------------------------

func TestNumbersOfMessages(t *testing.T) {
	for _, c := range []struct {
		kind, sent string
		want       int64 // 0 is none
	}{
		{"event", "7", 7},
		{"event", "999999999999999999", 999999999999999999},
		{"event", "1000000000000000000", 0},
		{"event", "٧", 0},
		{"event", "²", 0},
		{"event", "-7", 0},
		{"event", "7.0", 0},
		{"event", "", 0},
		{"now", "7", 0},
		{"odd", "7", 0},
		{"hello", "7", 0},
	} {
		sent := event(c.kind, map[string]any{"kind": "stopped", "time": t0, "place": "p", "boot": "b", "id": 1}, "x")
		sent = strings.Replace(sent, "id: x", "id: "+c.sent, 1)
		client, err := NewClient("http://x", &Options{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return answered(200, http.Header{}, []byte(sent)), nil
		})})
		is(t, "error", err, nil)
		n := 0
		for m, err := range client.API.Live(context.Background(), nil) {
			n++
			is(t, "error", err, nil)
			is(t, c.kind+" "+c.sent, fmt.Sprint(m.Kind(), Or(m.ID(), 0)), fmt.Sprint(c.kind, c.want))
		}
		is(t, "how many", n, 1)
	}
}

func TestANumberThatDoesNotCountIsNoPlaceToGoOn(t *testing.T) {
	stopped := map[string]any{"kind": "stopped", "time": t0}
	got := played(t, "live", flowArgs{}, steps(
		namesAsked,
		broken(liveAll("", helloOf(3), event("event", stopped, "4"), event("now", map[string]any{"place": "p"}, "90"),
			event("event", map[string]any{}, "91"))),
		broken(liveAll("4", helloOf(4), event("event", stopped, "5"))),
		liveAll("5", helloOf(5)),
	))
	is(t, "how many", len(strings.Fields(got)), 3)
}

func TestAVisitThatTheLogTellsAgain(t *testing.T) {
	// the same number is not another log: versions that were given are still known
	rev := func(id, rev int) string { return visitEvent(id, "closed", aVisit("v1", map[string]any{"rev": rev})) }
	is(t, "visits", played(t, "live", flowArgs{}, steps(
		namesAsked,
		broken(liveAll("", helloOf(3), rev(4, 2))),
		broken(liveAll("4", helloOf(4), rev(5, 2), rev(6, 1), rev(7, 3))),
		liveAll("7", helloOf(7)),
	)), "v1 v1")
}

// TestAFirstVersionWithoutANumber checks that the lowest version there can be is still newer than none.
func TestAFirstVersionWithoutANumber(t *testing.T) {
	var c logCursor
	v := visitFrom(t, `{"id": "v", "state": "open", "start": "`+t0+`", "rev": 0}`)
	is(t, "the first time", c.isNewer(v), true)
	is(t, "again", c.isNewer(v), false)
	v.State = "closed"
	is(t, "closed", c.isNewer(v), true)
	v.State = "open"
	is(t, "an older one", c.isNewer(v), false)
	v.Rev = Ptr(int64(1))
	is(t, "a newer one", c.isNewer(v), true)
}

func TestALogThatStartsOver(t *testing.T) {
	is(t, "visits", played(t, "live", flowArgs{}, steps(
		namesAsked,
		broken(liveAll("", helloOf(3), closedVisit(4, "v1"))),
		broken(liveAll("4", helloOf(0), closedVisit(1, "v1"))),
		liveAll("1", helloOf(1)),
	)), "v1 v1")
}

func TestALogThatStartsOverBelowTheHighestNumberTold(t *testing.T) {
	// also when it is above the newest message given: its visits come again, the stream goes on from the newest message
	// given, and the next hello forgets nothing again
	is(t, "visits", played(t, "live", flowArgs{}, steps(
		namesAsked,
		broken(liveAll("", helloOf(3), closedVisit(4, "v1"))),
		broken(liveAll("4", helloOf(20))),
		broken(liveAll("4", helloOf(19), closedVisit(20, "v1"))),
		broken(liveAll("20", helloOf(20), closedVisit(21, "v1"))),
		liveAll("21", helloOf(21)),
	)), "v1 v1")
}

func TestAHelloWithoutANumber(t *testing.T) {
	is(t, "visits", played(t, "live", flowArgs{}, steps(
		namesAsked,
		broken(liveAll("", helloOf(nil))),
		broken(liveAll("", helloOf(nil), closedVisit(4, "v1"))),
		broken(liveAll("4", helloOf(nil), closedVisit(4, "v1"), closedVisit(5, "v1"))),
		liveAll("5", helloOf(5)),
	)), "v1")
}

// ---- 4.5 follow -----------------------------------------------------------------------------------------------------

func TestAFollowerIsNotConfusedByAHelloWithoutANumber(t *testing.T) {
	is(t, "visits", played(t, "follow", flowArgs{}, steps(
		broken(liveVisits("", helloOf(7), oldVisit(8, "v1"))),
		namesAsked,
		broken(liveVisits("8", helloOf(nil), oldVisit(9, "v1"))),
		broken(liveVisits("9", helloOf(9), oldVisit(10, "v1"))),
		liveVisits("10", helloOf(10)),
	)), "v1")
}

func TestAFollowerForgetsWhenTheLogStartsOver(t *testing.T) {
	// below the highest number seen, be it a message's or only a hello's
	is(t, "another log", played(t, "follow", flowArgs{}, steps(
		broken(liveVisits("", helloOf(7), closedVisit(8, "v1"))),
		namesAsked,
		broken(liveVisits("8", helloOf(20))),
		broken(liveVisits("8", helloOf(19), closedVisit(20, "v1"))),
		liveVisits("20", helloOf(20)),
	)), "v1 v1")
	is(t, "another boot", played(t, "follow", flowArgs{}, steps(
		broken(liveVisits("", helloOf(7), closedVisit(8, "v1"))),
		namesAsked,
		broken(liveVisits("8", bootOf("b2", 7), closedVisit(8, "v1"))),
		namesAsked,
		liveVisits("8", bootOf("b2", 8)),
	)), "v1 v1")
}

func TestAFollowerKeepsTheHighestNumberSeen(t *testing.T) {
	// an older message told again does not lower the number that a falling hello is held against
	for _, visit := range []func(int, string) string{closedVisit, oldVisit} {
		is(t, "visits", played(t, "follow", flowArgs{}, steps(
			broken(liveVisits("", helloOf(7), visit(8, "v1"))),
			namesAsked,
			broken(liveVisits("8", helloOf(20), visit(15, "v2"))),
			broken(liveVisits("15", helloOf(19), visit(20, "v1"))),
			liveVisits("20", helloOf(20)),
		)), "v1 v2 v1")
	}
}

func TestAListWhoseFirstCursorComesAgainIsFoundOut(t *testing.T) {
	// a cursor that was given before is a decode error, also when the first page of a list was asked for alone (the
	// visits of one camera that are counted, and the history that follow reads first)
	var asked []string
	unit := roundTrip(func(r *http.Request) (*http.Response, error) {
		switch strings.TrimPrefix(r.URL.Path, "/api/v3") {
		case "/places":
			return answered(200, http.Header{}, []byte(`{"items": [{"id": "weighbridge"}]}`)), nil
		case "/streams":
			return answered(200, http.Header{}, []byte(`{"items": [{"id": "cam-a", "place": "weighbridge"}]}`)), nil
		case "/live":
			return answered(200, http.Header{"Content-Type": {"text/event-stream"}}, []byte(helloOf(1))), nil
		}
		cursor, id, next := r.URL.Query().Get("cursor"), "v1", any("A")
		if cursor != "" {
			id = "v2"
		}
		if asked = append(asked, cmp.Or(cursor, "-")); len(asked) >= 3 {
			next = nil
		}
		page := map[string]any{"items": []any{aVisit(id, nil)}, "next": next, "from": t0, "to": t0}
		return answered(200, http.Header{}, []byte(text(page))), nil
	})
	y, err := NewYard("http://unit", &Options{Transport: unit})
	is(t, "error", err, nil)
	asks := []func() error{
		func() error {
			_, err := y.Stream("cam-a").Counts(context.Background(), &CountsOptions{Kind: "all"})
			return err
		},
		func() error {
			for _, err := range y.Follow(context.Background(), &FollowOptions{Since: t0}) {
				return err
			}
			return nil
		},
	}
	for _, ask := range asks {
		asked = nil
		e := AsError(ask())
		is(t, "error", e != nil && e.Code == CodeDecode, true)
		is(t, "asked", strings.Join(asked, " "), "- A")
	}
}

func TestNamesThatCouldNotBeReadAreReadAtTheNextConnection(t *testing.T) {
	in := func(id int, visit string) string {
		return visitEvent(id, "closed", aVisit(visit, map[string]any{"zones": []any{map[string]any{"zone": "scale",
			"start": t0, "end": t0, "duration_s": 5}}}))
	}
	exchanges := steps(
		broken(liveVisits("", helloOf(1), in(2, "v2"))),
		namesAsked,
		broken(liveVisits("2", bootOf("b2", 2), in(3, "v3"))),
		noNames,
		broken(liveVisits("3", bootOf("b2", 3), in(4, "v4"))),
		namesAsked,
		broken(liveVisits("4", bootOf("b2", 4), in(5, "v5"))),
		liveVisits("5", bootOf("b2", 5)),
	)
	is(t, "visits", played(t, "follow", flowArgs{}, exchanges), "v2 v3 v4 v5")
	y, err := NewYard("http://x", &Options{Transport: &script{exchanges: exchanges},
		Sleep: func(context.Context, time.Duration) error { return nil }})
	is(t, "error", err, nil)
	var zones []string
	for r, err := range y.Follow(context.Background(), nil) {
		if err != nil {
			break
		}
		zones = append(zones, strings.Fields(strings.Split(r.Describe(), "\n")[1])[1])
	}
	is(t, "zones", strings.Join(zones, " "), "Scale scale Scale Scale")
}

func TestAGapBeforeAnyVisit(t *testing.T) {
	// the history is read from the first hello's time, less the minute in which a visit closes
	is(t, "visits", played(t, "follow", flowArgs{}, steps(
		broken(liveVisits("", helloOf(1))),
		namesAsked,
		liveVisits("1", helloAt(9, "2026-12-03T06:00:00.000Z"), event("gap", map[string]any{"missed": 3}, "")),
		historyOf("2026-12-03T04:59:00.000Z", nil, aVisit("v1", nil)),
		liveVisits("1", helloOf(9)),
	)), "v1")
}

func TestAGapBeforeAnyVisitWithSince(t *testing.T) {
	// the time is that of the hello of the live stream, not of the one that only told the number
	gap := event("gap", map[string]any{}, "")
	is(t, "visits", played(t, "follow", flowArgs{Since: "2026-12-03"}, steps(
		liveVisits("", helloAt(1, "2026-12-03T05:00:00.000Z")),
		namesAsked,
		historyOf("2026-12-03", "2026-12-03T01:00:00.000Z"),
		broken(liveVisits("1", helloAt(1, "2026-12-03T05:20:00.000Z"), gap)),
		historyOf("2026-12-03T05:10:00.000Z", "2026-12-03T05:10:00.000Z"),
		liveVisits("1", helloOf(1), gap),
		historyOf("2026-12-03T05:10:00.000Z", "2026-12-03T05:10:00.000Z"),
		liveVisits("1", helloOf(1)),
	)), "")
}

func TestAGapIsFilledFromTenMinutesBeforeTheNewestTime(t *testing.T) {
	// the newest time any visit told of, not the last one: an open visit counts too
	open := aVisit("v9", map[string]any{"start": "2026-12-03T07:00:00.000Z", "end": nil, "duration_s": 600.0})
	is(t, "visits", played(t, "follow", flowArgs{}, steps(
		liveVisits("", helloOf(1), visitEvent(2, "updated", open), closedVisit(3, "v1"), event("gap", map[string]any{}, "")),
		namesAsked,
		historyOf("2026-12-03T07:00:00.000Z", nil, aVisit("v1", nil), aVisit("v2", nil)),
		liveVisits("3", helloOf(3)),
	)), "v1 v2")
}

func TestAGapWhenNoTimeIsKnown(t *testing.T) {
	gap := event("gap", map[string]any{}, "")
	is(t, "visits", played(t, "follow", flowArgs{}, steps(
		broken(liveVisits("", helloAt(1, nil), gap)),
		namesAsked,
		broken(liveVisits("1", helloAt(1, nil), closedVisit(2, "v1"), gap)),
		historyOf("2026-12-03T05:24:02.000Z", nil, aVisit("v2", nil)),
		liveVisits("2", helloAt(2, nil)),
	)), "v1 v2")
}

func TestStoredVisitsComeInTheOrderTheyEnded(t *testing.T) {
	times := func(id, start string, end any) map[string]any {
		return aVisit(id, map[string]any{"start": "2026-12-03T" + start + ":00Z", "end": end})
	}
	a := times("a", "05:00", "2026-12-03T05:50:00Z")
	b := times("b", "05:10", "2026-12-03T05:20:00Z")
	c := times("c", "05:30", nil)
	c["state"] = "closed"
	d := times("d", "05:15", "2026-12-03T05:20:00Z")
	is(t, "visits", played(t, "follow", flowArgs{Since: "-2h"}, steps(
		liveVisits("", helloOf(1)),
		namesAsked,
		historyOf("-2h", t0, a, d, b, c),
		liveVisits("1", helloOf(1)),
	)), "b d c a")
}

func TestOnlyTheFirstMessageTellsWhereTheLogIs(t *testing.T) {
	// the connection that tells the number is closed again: nothing more is read of it
	is(t, "visits", played(t, "follow", flowArgs{Since: "-2h"}, steps(
		liveVisits("", helloOf(1)+closedVisit(2, "v2"), closedVisit(3, "v3")),
		namesAsked,
		historyOf("-2h", t0),
		liveVisits("1", helloOf(3), closedVisit(2, "v2"), closedVisit(3, "v3")),
		liveVisits("3", helloOf(3)),
	)), "v2 v3")
}

// ---- 4.4 frames -----------------------------------------------------------------------------------------------------

// framesAt are the numbers of the frames that are given, when they come at these times (in ms).
func framesAt(t *testing.T, every *float64, times ...int64) string {
	t.Helper()
	chunks := []string{event("stream", map[string]any{"id": "cam-a"}, "")}
	for g, ms := range times {
		at := iso(timeOf(t, "2026-12-03T05:00:00Z").Add(time.Duration(ms) * time.Millisecond))
		chunks = append(chunks, event("frame", map[string]any{"stream": "cam-a", "g": g, "time": at}, ""))
	}
	x := exchangeOf{Request: map[string]any{"path": "/api/v3/streams/cam-a/live", "query": map[string]any{}}}
	x.Reply.Chunks = chunks
	got := play(t, &flow{Call: "frames", Args: flowArgs{Stream: "cam-a", Every: every}, Exchanges: []exchangeOf{x}}, true)
	sameData(t, "wrong requests", got["wrong"], []string{})
	var out []string
	for _, item := range got["items"].([]any) {
		out = append(out, strings.Fields(item.(string))[1])
	}
	return strings.Join(out, " ")
}

func TestFramesAtMostSoOften(t *testing.T) {
	for _, c := range []struct {
		every float64
		want  string
		times []int64
	}{
		{0.4, "0 2", []int64{0, 398, 399}},
		{0.4, "0 1 2", []int64{0, 399, 798}},
		{0.4, "0 1", []int64{0, 399, 797}},
		{0.4, "0 1 4", []int64{0, 400, 400, 399, 800}},
		{1, "0 1 2 4", []int64{0, 999, 1998, 2996, 2997}},
		{0, "0 1 2", []int64{0, 1, 2}},
	} {
		is(t, c.times, framesAt(t, &c.every, c.times...), c.want)
	}
}

func TestACameraWhoseClockWasSetBack(t *testing.T) {
	// 60 s is late, not another timeline
	is(t, "late", framesAt(t, nil, 120_000, 60_000, 60_001, 120_001), "0 3")
	is(t, "set back", framesAt(t, nil, 120_000, 59_999, 60_000, 59_998), "0 1 2")
	is(t, "every 30 s", framesAt(t, Ptr(30.0), 120_000, 59_999, 60_000), "0 1")
}

// ---- what is logged -------------------------------------------------------------------------------------------------

func TestWhatIsLoggedOfABreak(t *testing.T) {
	var out bytes.Buffer
	n := 0
	client, err := NewClient("http://x", &Options{
		Logger: slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Sleep:  func(context.Context, time.Duration) error { return nil },
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/v3/streams/cam-a/live" {
				return answered(503, http.Header{}, []byte("starting")), nil
			}
			n++
			switch n {
			case 1:
				return nil, errRefused
			case 2:
				return &http.Response{StatusCode: 200, Body: io.NopCloser(&chunks{left: []string{
					"event: frame\ndata: x\n\n", "event: odd\ndata: {}\n\n"}, end: "break"})}, nil
			}
			return nil, errScriptEnd
		}),
	})
	is(t, "error", err, nil)
	for range client.Streams.Frames(context.Background(), "cam-a", nil) {
	}
	var said []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		_, rest, _ := strings.Cut(line, " ")
		said = append(said, strings.Split(rest, " wait_s=")[0])
	}
	sameData(t, "the log", said, []string{
		`level=DEBUG msg="trying again" operation=streamFrames error="transport: streamFrames: connection refused" try=2`,
		`level=WARN msg="a frame was skipped" error="invalid character 'x' looking for beginning of value"`,
		`level=WARN msg="the stream broke; connecting again" error="transport: streamFrames: the connection broke"`,
	})
	out.Reset()
	names, err := client.Names(context.Background())
	is(t, "no names", names == nil && err == nil, true)
	is(t, "the log", strings.Contains(out.String(), `level=DEBUG msg="no names" error="HTTP 503 not_ready: starting"`), true)
}

// ---- what is remembered ---------------------------------------------------------------------------------------------

func TestOnlySoManyAreRemembered(t *testing.T) {
	var r recent[int]
	for i, key := range []string{"a", "b", "a", "c", "d"} {
		r.set(key, i, 3)
	}
	var left []string
	for _, key := range []string{"a", "b", "c", "d"} {
		if v, ok := r.get(key); ok {
			left = append(left, fmt.Sprint(key, v))
		}
	}
	is(t, "the newest three", strings.Join(left, " "), "a2 c3 d4")
	r.clear()
	_, ok := r.get("a")
	is(t, "nothing", ok, false)
}

func TestAUnitThatDoesNotNumberItsLog(t *testing.T) {
	var cursor logCursor
	cursor.hello(&HelloMessage{}, false)
	is(t, "no number", cursor.last == nil, true)
	m, err := readMessage("visit", map[string]any{"visit": aVisit("v1", map[string]any{"rev": nil})}, nil, nil, nil)
	is(t, "error", err, nil)
	first := cursor.isNew(m)
	second := cursor.isNew(m)
	is(t, "new", first && second, true)
}

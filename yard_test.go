package pdiggeroutdoors_test

import (
	"encoding/json"
	"errors"
	"fmt"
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

// emptyUnit is a fake unit with this header, and nothing else.
func emptyUnit(t testing.TB, header string) *outdoorstest.FakeUnit {
	t.Helper()
	r, err := outdoors.DecodeRecording(strings.NewReader(`{"schema":"om3-record-1"` + header + "}"))
	return outdoorstest.New(&outdoorstest.Options{Recording: must(t, r, err)})
}

// streamIDs are the ids of streams, placeIDs those of places.
func streamIDs(streams outdoors.Results[*outdoors.Stream]) string {
	var out []string
	for _, s := range streams {
		out = append(out, s.ID)
	}
	return strings.Join(out, " ")
}

func placeIDs(places outdoors.Results[*outdoors.Place]) string {
	var out []string
	for _, p := range places {
		out = append(out, p.ID)
	}
	return strings.Join(out, " ")
}

// requests are the requests of an operation.
func requests(fake *outdoorstest.FakeUnit, operation string) []outdoorstest.Seen {
	return slices.DeleteFunc(fake.Requests(), func(s outdoorstest.Seen) bool { return s.Operation != operation })
}

// until gives what comes in a loop until the fake has nothing left.
func until[T any](t testing.TB, items func(func(T, error) bool)) []T {
	t.Helper()
	out, err := collect(items)
	if !errors.Is(err, outdoorstest.ErrExhausted) {
		t.Fatalf("the loop ended with %v", err)
	}
	return out
}

// first gives the first so many of a loop.
func first[T any](t testing.TB, n int, items func(func(T, error) bool)) []T {
	t.Helper()
	var out []T
	for item, err := range items {
		out = append(out, must(t, item, err))
		if len(out) == n {
			break
		}
	}
	return out
}

func TestTheAddress(t *testing.T) {
	url := func(address string) string {
		y, err := outdoors.NewYard(address, nil)
		return must(t, y, err).URL()
	}
	equal(t, "usual", url(""), "http://outdoors-orin.local:8130")
	t.Setenv(outdoors.EnvURL, "unit:8131/api/v3/")
	equal(t, "from the environment", url(""), "http://unit:8131")
	equal(t, "given", url(" https://unit/behind/proxy/ "), "https://unit/behind/proxy")
	equal(t, "IPv6", url("http://[::1]:8130"), "http://[::1]:8130")
	for _, wrong := range []string{"ftp://unit", "http://", "http://unit?x=1", "http://unit#x", "http://uni t:port",
		"http://unit:abc", "http://unit:65536", "://", "http://unit?", "http://unit#", "http://unit/x?", "http://unit/#"} {
		_, err := outdoors.NewYard(wrong, nil)
		equal(t, wrong, fails(t, err, outdoors.CodeInvalidParam).Field, "url")
		_, err = outdoors.NewClient(wrong, nil)
		fails(t, err, outdoors.CodeInvalidParam)
	}
	for _, secret := range []string{"http://me:hidden@unit", "me:hidden@unit:8130", "http://hidden@uni t:port/x",
		"ftp://me:hid@den@x", "http://me:hid/den@unit:8130", "http://unit/a@b", "http://unit/?me=hid@den"} {
		_, err := outdoors.NewYard(secret, nil)
		said := "invalid_param: no user or password in the address: use token or headers (field url)"
		equal(t, secret, fails(t, err, outdoors.CodeInvalidParam).Error(), said)
	}
	for wrong, shown := range map[string]string{"http://unit:abc/x?key=hidden": "http://unit:abc/x",
		"ftp://unit#hidden": "ftp://unit", "http://unit": "", "http://uni t": "http://uni t"} {
		_, err := outdoors.NewYard(wrong, nil)
		if shown == "" {
			equal(t, wrong, err, nil)
			continue
		}
		said := "invalid_param: not an address like http://outdoors-orin.local:8130: '" + shown + "' (field url)"
		equal(t, wrong, fails(t, err, outdoors.CodeInvalidParam).Error(), said)
	}
}

func TestWhatIsSent(t *testing.T) {
	fake := yardUnit(t, nil)
	o := fake.Options()
	o.Token, o.Headers = "secret", map[string]string{"X-Site": "north"}
	y, err := outdoors.NewYard("http://fake", o)
	root, err2 := must(t, y, err).About(ctx)
	equal(t, "name", *must(t, root, err2).UnitName, "Yard unit")
	seen := fake.Requests()[0]
	equal(t, "request", seen.Operation+" "+seen.Path, "getRoot /api/v3/")
	equal(t, "parameters", len(seen.Params), 0)
	for name, want := range map[string]string{"Authorization": "Bearer secret", "X-Site": "north",
		"User-Agent": outdoors.UserAgent, "Accept": "application/json"} {
		equal(t, name, seen.Header.Get(name), want)
	}
	o.Headers = map[string]string{"User-Agent": "mine"}
	y, err = outdoors.NewYard("http://fake", o)
	_, err = must(t, y, err).About(ctx)
	equal(t, "user agent", must(t, fake, err).Requests()[1].Header.Get("User-Agent"), "mine")
}

func TestAClosedYardSaysSo(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	y.Close()
	_, err := y.Place("weighbridge").About(ctx)
	e := fails(t, err, outdoors.CodeStreamClosed)
	equal(t, "message", e.Message, "getRoot: the client is closed")
	equal(t, "retryable", e.IsRetryable(), false)
}

func TestPlacesAndStreams(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	places := func(y *outdoors.Yard) string {
		p, err := y.Places(ctx)
		return placeIDs(must(t, p, err))
	}
	streams := func(y *outdoors.Yard) string {
		s, err := y.Streams(ctx)
		return streamIDs(must(t, s, err))
	}
	equal(t, "places", places(y), "weighbridge loading-yard north-gate")
	equal(t, "streams", streams(y), "cam-a cam-b cam-c yard-a gate-a gate-b")
	equal(t, "streams of a place", streams(y.Place("north-gate")), "gate-a gate-b")
	equal(t, "places of a place", places(y.Place("north-gate")), "north-gate")
	equal(t, "places of a stream", places(y.Stream("cam-b")), "weighbridge")
	equal(t, "streams of a stream", streams(y.Stream("cam-b")), "cam-b")
	alignment := func(y *outdoors.Yard, place string) *outdoors.Alignment {
		a, err := y.Alignment(ctx, &outdoors.AlignmentOptions{Place: place})
		return must(t, a, err)
	}
	equal(t, "alignment", alignment(y.Place("weighbridge"), "").State, "aligned")
	equal(t, "alignment", alignment(y, "loading-yard").State, "single")
	equal(t, "alignment", alignment(y.Stream("gate-b"), "").Place, "north-gate")
	list, err := y.Places(ctx)
	same(t, "as data", must(t, list, err).ToMap()["items"].([]any)[0].(map[string]any)["id"], "weighbridge")
}

func TestSeveralPlacesMustBeToldApart(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	_, err := y.Now(ctx, nil)
	e := fails(t, err, outdoors.CodeWhichPlace)
	equal(t, "message", e.Message, "there are several places, say which one: loading-yard, north-gate, weighbridge")
	equal(t, "field", e.Field, "place")
	_, err = y.Alignment(ctx, nil)
	fails(t, err, outdoors.CodeWhichPlace)
	_, err = collect(y.Watch(ctx, nil))
	fails(t, err, outdoors.CodeWhichPlace)
	_, err = yardOf(t, emptyUnit(t, "")).Now(ctx, nil)
	equal(t, "message", fails(t, err, outdoors.CodeNoData).Message, "there is no place")
}

func TestNowAndAt(t *testing.T) {
	fake := yardUnit(t, nil)
	y := yardOf(t, fake).Place("weighbridge")
	now, err := y.Now(ctx, nil)
	must(t, now, err)
	equal(t, "now", fmt.Sprintln(now.Place, now.Live, now.Vehicles), "weighbridge true 1\n")
	then, err := y.At(ctx, "2026-12-03T05:33:00Z", nil)
	equal(t, "live", must(t, then, err).Live, false)
	equal(t, "then", then.Describe(), "weighbridge, 2026-12-03 05:33:00Z, from history: 1 vehicle, 1 person\n"+
		"  person weighbridge-P000003, seen by cam-a and cam-b\n"+
		"  semi-trailer weighbridge-V000017, standing for 1 min 20 s, on Scale, 50-75 % full, seen by cam-a and cam-b")
	then, err = y.At(ctx, outdoors.Time(time.Date(2026, 12, 3, 5, 33, 0, 0, time.UTC)), &outdoors.NowOptions{Kind: "person"})
	equal(t, "people", must(t, then, err).Vehicles, 0)
	then, err = yardOf(t, fake).Stream("cam-c").At(ctx, "2026-12-03T05:33:00Z", nil)
	equal(t, "of a stream", must(t, then, err).Describe(), "weighbridge, 2026-12-03 05:33:00Z, from history: nothing there")
	var sent []map[string]string
	for _, r := range requests(fake, "getNow") {
		sent = append(sent, r.Params)
	}
	same(t, "what was asked", sent, []map[string]string{{}, {"at": "2026-12-03T05:33:00Z"},
		{"at": "2026-12-03T05:33:00.000Z", "kind": "person"}, {"at": "2026-12-03T05:33:00Z"}})
	// what zones are called is read once for a yard and all that is narrowed from it
	equal(t, "names", len(requests(fake, "listPlaces")), 2)
}

func TestAMomentMustBeGiven(t *testing.T) {
	fake := yardUnit(t, nil)
	_, err := yardOf(t, fake).Place("weighbridge").At(ctx, "", nil)
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "at")
}

func TestKindsOfAPlace(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil)).Place("weighbridge")
	_, err := y.Now(ctx, &outdoors.NowOptions{Kind: "boat"})
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "kind")
	_, err = collect(y.Watch(ctx, &outdoors.NowOptions{Kind: "boat"}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "kind")
	now, err := y.Now(ctx, &outdoors.NowOptions{Kind: "person"})
	equal(t, "vehicles", must(t, now, err).Vehicles, 0)
}

func TestAPlaceWithoutDataYet(t *testing.T) {
	now, err := yardOf(t, outdoorstest.New(nil)).Now(ctx, nil)
	equal(t, "now", must(t, now, err).Describe(), "weighbridge: no data yet")
}

func TestNamesThatCannotBeReadAreAskedForAgain(t *testing.T) {
	fake := yardUnit(t, nil)
	y := yardOf(t, fake)
	fake.Fail("listPlaces", outdoorstest.Failure{Status: 404, Code: "not_found"})
	for _, want := range []string{"on scale, ", "on Scale, "} {
		n, err := y.At(ctx, "2026-12-03T05:33:00Z", &outdoors.NowOptions{Place: "weighbridge"})
		equal(t, want, strings.Contains(must(t, n, err).Describe(), want), true)
	}
}

func TestWatch(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(60)})
	y := yardOf(t, fake)
	n := 0
	for now, err := range y.Watch(ctx, &outdoors.NowOptions{Place: "weighbridge", Kind: "vehicle"}) {
		equal(t, "place", must(t, now, err).Place, "weighbridge")
		equal(t, "open", fake.OpenStreams(), 1)
		if n++; n == 3 {
			break
		}
	}
	equal(t, "how many", n, 3)
	equal(t, "open", fake.OpenStreams(), 0)
	same(t, "asked", requests(fake, "live")[0].Params, map[string]string{"place": "weighbridge", "kinds": "now"})
	now := first(t, 1, y.Stream("cam-b").Watch(ctx, nil))[0]
	for _, o := range now.Objects {
		_, tracked := o.Tracks["cam-b"]
		equal(t, o.ID, tracked || slices.Contains(o.Cameras, "cam-b"), true)
	}
}

func visits(t testing.TB, y *outdoors.Yard, o *outdoors.VisitsOptions) outdoors.Visits {
	t.Helper()
	v, err := y.Visits(ctx, o)
	return must(t, v, err)
}

func TestVisits(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	type O = outdoors.VisitsOptions
	all := visits(t, y, nil)
	equal(t, "how many", len(all), 16)
	equal(t, "the first", all[0].ID(), "loading-yard-V000001")
	list := func(y *outdoors.Yard, o O) string { return strings.Join(ids(visits(t, y, &o)), " ") }
	equal(t, "limit", list(y, O{Limit: outdoors.Ptr(2)}), "weighbridge-V000026 weighbridge-V000027")
	equal(t, "people", list(y, O{Kind: "person"}), "weighbridge-P000003 weighbridge-P000004 weighbridge-P000005")
	equal(t, "merged", list(y, O{State: "merged"}), "weighbridge-V000024")
	equal(t, "open", list(y, O{State: "open"}), "weighbridge-V000027")
	equal(t, "min_s", list(y, O{MinS: outdoors.Ptr(3600.5), Load: "covered"}), "loading-yard-V000001")
	equal(t, "nothing", visits(t, y, &O{Type: "tractor", Load: "empty"}).Describe(), "no visits")
	for _, c := range []struct {
		y    *outdoors.Yard
		o    O
		want int
	}{
		{y, O{Kind: "all"}, 19},
		{y, O{Place: "weighbridge"}, 10},
		{y.Place("weighbridge"), O{}, 10},
		{y.Stream("cam-c"), O{}, 3},
		{y.Place("weighbridge"), O{Stream: "cam-c"}, 3},
		{y.Stream("cam-c"), O{Place: "north-gate"}, 2},
		{y, O{Day: "2026-10-27"}, 4},
		{y, O{Last: "1h"}, 9},
		{y, O{Since: "2026-12-03T06:00:00Z", Until: "2026-12-03T06:10:00Z"}, 5},
		{y, O{Since: "2026-12-03T06:00:00Z", Until: "2026-12-03T06:09:59.999Z"}, 4},
	} {
		equal(t, short(c.o), len(visits(t, c.y, &c.o)), c.want)
	}
	fake := yardUnit(t, nil)
	visits(t, yardOf(t, fake).Place("weighbridge"), &O{Stream: "cam-a"})
	asked := requests(fake, "listVisits")[0].Params
	equal(t, "a stream is asked for together with its place", asked["place"]+" "+asked["stream"], "weighbridge cam-a")
	for _, v := range visits(t, y, &O{Type: "semi_trailer"}) {
		equal(t, v.ID(), *v.Type(), "semi_trailer")
	}
	for _, complete := range []bool{true, false} {
		for _, v := range visits(t, y, &O{Complete: &complete}) {
			equal(t, v.ID(), v.Complete(), complete)
		}
	}
	var onIt []string
	for _, v := range all {
		if slices.ContainsFunc(v.Visit.Zones, func(z outdoors.ZoneStay) bool { return z.Zone == "scale" }) {
			onIt = append(onIt, v.ID())
		}
	}
	equal(t, "on the scale", len(onIt) > 0 && len(onIt) < 16, true)
	equal(t, "zone", list(y, O{Zone: "scale"}), strings.Join(onIt, " "))
	equal(t, "zone", list(y.Place("weighbridge"), O{Zone: "scale"}), strings.Join(onIt, " "))
	equal(t, "summary", strings.HasPrefix(all.Summary().Describe(), "16 visits (16 vehicles)"), true)
	for field, o := range map[string]O{"zone": {Zone: "nowhere"}, "last": {Last: "1h", Day: "2026-10-27"},
		"kind": {Kind: "boat"}, "limit": {Limit: outdoors.Ptr(0)}} {
		_, err := y.Visits(ctx, &o)
		equal(t, field, fails(t, err, outdoors.CodeInvalidParam).Field, field)
	}
}

func TestOneVisit(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	r, err := y.Visit(ctx, visit17)
	equal(t, "words", must(t, r, err).Describe(),
		"semi-trailer weighbridge-V000017, 2026-12-03 05:31:20Z to 05:34:02Z (2 min 42 s), complete\n"+
			"  looks: white cab, silver body, 2 trailers\n"+
			"  load: 50-75 % full when it came, empty when it left (unloaded here, 81 % sure)\n"+
			"  stopped 1 min 58 s on Scale, whole vehicle on it\n"+
			"  on Queue for 7 s, no stop there\n"+
			"  crossed Barrier at 05:33:50Z (left to right)\n"+
			"  seen by 2 cameras: cam-a, cam-b")
	equal(t, "what it is", strings.Join([]string{r.ID(), *r.Place(), *r.Kind(), *r.Type(), r.Noun(), r.State()}, " "),
		"weighbridge-V000017 weighbridge vehicle semi_trailer semi-trailer closed")
	equal(t, "load", fmt.Sprintln(*r.LoadCame(), *r.LoadLeft(), *r.Load(), *r.LoadChange(), *r.LoadSure()),
		"50-75 % full empty 50-75 % full unloaded_here 0.81\n")
	equal(t, "more", fmt.Sprintln(r.Complete(), r.Why(), r.Cargo(), r.ClockVerified(), len(r.Doubts()), len(r.Stops()),
		r.StoppedS(), len(r.Passes()), len(r.Gates()), r.Cameras(), *r.DurationS()),
		"true [] <nil> true 0 1 118.2 1 1 [cam-a cam-b] 161.8\n")
	equal(t, "times", r.Start().Format(time.RFC3339Nano)+" "+r.End().Format(time.RFC3339Nano),
		"2026-12-03T05:31:20.25Z 2026-12-03T05:34:02.05Z")
	_, err = y.Visit(ctx, "nothing")
	e := fails(t, err, outdoors.CodeNotFound)
	equal(t, "what is wrong", fmt.Sprint(e.Status, e.Field), "404visit")
}

func TestFollow(t *testing.T) {
	fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(50)})
	seen := until(t, yardOf(t, fake).Follow(ctx, &outdoors.FollowOptions{Since: "2026-12-03T05:00:00Z"}))
	known := map[string]bool{}
	for _, r := range seen {
		equal(t, r.ID()+" came before", known[r.ID()], false)
		known[r.ID()] = true
	}
	equal(t, "the first", seen[0].ID(), "north-gate-V000001")
	equal(t, "how many", len(seen) > 5, true)
	equal(t, "open", fake.OpenStreams(), 0)
	fake = yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(20)})
	live := yardOf(t, fake).Place("weighbridge").Follow(ctx, &outdoors.FollowOptions{Kind: "person"})
	equal(t, "a person", first(t, 1, live)[0].ID(), "weighbridge-P000003")
	_, err := collect(yardOf(t, fake).Follow(ctx, &outdoors.FollowOptions{Kind: "boat"}))
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "kind")
	_, err = collect(yardOf(t, fake).Follow(ctx, &outdoors.FollowOptions{Kind: "boat", Since: outdoors.Epoch(1e12)}))
	equal(t, "the time is checked first", fails(t, err, outdoors.CodeInvalidParam).Field, "since")
}

// TestTheFirstHelloInPieces checks that the live stream goes on from the number that was noted first, however the
// message with it comes.
func TestTheFirstHelloInPieces(t *testing.T) {
	for _, chunk := range []int{0, 1, 3, 40} {
		fake := yardUnit(t, &outdoorstest.Options{Stored: outdoors.Ptr(50), Chunk: chunk})
		until(t, yardOf(t, fake).Follow(ctx, &outdoors.FollowOptions{Since: "2026-12-03T05:00:00Z"}))
		var last []string
		for _, r := range requests(fake, "live") {
			last = append(last, r.Header.Get("Last-Event-ID"))
		}
		equal(t, fmt.Sprint("pieces of ", chunk), strings.Join(last, "; "), "; 50")
	}
}

func TestEvents(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	type O = outdoors.EventsOptions
	list := func(y *outdoors.Yard, o *O) outdoors.Results[*outdoors.Event] {
		e, err := y.Events(ctx, o)
		return must(t, e, err)
	}
	equal(t, "how many", len(list(y, nil)), 21)
	equal(t, "the third", lines(list(y, nil).Describe())[2], "2026-12-03 05:31:20Z weighbridge-V000017 arrived")
	last := list(y, &O{Visit: visit17, Limit: outdoors.Ptr(2)})
	equal(t, "the last two", len(last) == 2 && last[0].Kind == "load" && last[1].Kind == "left", true)
	crossed := list(y, &O{Kind: "crossed"})
	equal(t, "gates", len(crossed) == 2 && *crossed[0].Gate == "barrier" && crossed[1].Gate == nil, true)
	equal(t, "of a place", list(y.Place("north-gate"), nil).Describe(), "2026-12-03 06:29:00Z north-gate: cameras not aligned")
	equal(t, "of a stream", list(y.Stream("gate-a"), &O{Last: "1h"}).Describe(), "nothing")
	equal(t, "window", len(list(y, &O{Since: "2026-12-03T06:00:00Z", Until: "2026-12-03T06:10:00Z"})), 2)
	for field, o := range map[string]O{"last": {Last: "x"}, "limit": {Limit: outdoors.Ptr(0)}, "day": {Day: "x"}} {
		_, err := y.Events(ctx, &o)
		equal(t, field, fails(t, err, outdoors.CodeInvalidParam).Field, field)
	}
}

func TestCounts(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	type O = outdoors.CountsOptions
	get := func(y *outdoors.Yard, o *O) *outdoors.Counts {
		c, err := y.Counts(ctx, o)
		return must(t, c, err)
	}
	c := get(y, nil)
	equal(t, "all", fmt.Sprintln(c.Total.Arrived, c.Total.Left, c.Place == nil, *c.Bucket), "16 15 true hour\n")
	equal(t, "of a place", get(y.Place("north-gate"), &O{Kind: "all", Bucket: "day"}).Total.Arrived, 2)
	equal(t, "two hours", len(get(y, &O{Place: "weighbridge", Since: "2026-12-03T05:00:00Z",
		Until: "2026-12-03T07:00:00Z"}).Buckets), 2)
	c = get(y.Stream("cam-c"), &O{Kind: "all"})
	equal(t, "of a stream", fmt.Sprint(*c.Place, c.Total.Arrived), "weighbridge4")
	_, err := y.Counts(ctx, &O{Bucket: "week"})
	e := fails(t, err, outdoors.CodeInvalidParam)
	equal(t, "bucket", fmt.Sprint(e.Status, e.Field), "400bucket")
	_, err = y.Stream("cam-a").Counts(ctx, &O{Bucket: "week"})
	equal(t, "bucket", fails(t, err, outdoors.CodeInvalidParam).Field, "bucket")
	for field, o := range map[string]O{"kind": {Kind: "boat"}, "last": {Last: "x"}} {
		_, err := y.Counts(ctx, &o)
		equal(t, field, fails(t, err, outdoors.CodeInvalidParam).Field, field)
	}
}

func TestCountsOfAStreamGoThroughAllPages(t *testing.T) {
	fake := outdoorstest.New(nil)
	for n := range 250 {
		fake.AddVisit(outdoorstest.MakeVisit(fmt.Sprintf("v%04d", n), outdoorstest.With{
			"start": fmt.Sprintf("2026-12-03T05:%02d:%02d.000Z", n/60, n%60), "end": "2026-12-03T05:30:00.000Z"}))
	}
	c, err := yardOf(t, fake).Stream("cam-a").Counts(ctx, nil)
	equal(t, "counts", fmt.Sprint(must(t, c, err).Total.Arrived, c.Total.Left), "250 250")
	asked := requests(fake, "listVisits")
	equal(t, "pages", len(asked), 2)
	for _, r := range asked {
		equal(t, "limit", r.Params["limit"], "200")
	}
}

func TestCountsOfAStreamWithoutData(t *testing.T) {
	_, err := yardOf(t, outdoorstest.New(nil)).Stream("cam-a").Counts(ctx, nil)
	equal(t, "message", fails(t, err, outdoors.CodeNoData).Message, "stream 'cam-a' has no data yet")
}

func TestCountsOfAStreamNeedBothEndsOfThePage(t *testing.T) {
	for _, ends := range []outdoorstest.With{{}, {"from": "2026-12-03T05:00:00Z"}, {"to": "2026-12-03T05:00:00Z"}} {
		fake := yardUnit(t, nil)
		ends["items"], ends["next"] = []any{}, nil
		fake.Reply("listVisits", outdoorstest.JSONReply(200, ends))
		_, err := yardOf(t, fake).Stream("cam-a").Counts(ctx, nil)
		equal(t, "message", fails(t, err, outdoors.CodeNoData).Message, "stream 'cam-a' has no data yet")
	}
}

func TestAPictureOfTheStreamItIsNarrowedTo(t *testing.T) {
	fake := yardUnit(t, nil)
	p, err := yardOf(t, fake).Stream("cam-b").Picture(ctx, nil)
	equal(t, "source", must(t, p, err).Source, "cam-b")
	asked := fake.Requests()
	equal(t, "asked", len(asked), 1)
	equal(t, "asked", asked[0].Operation+" "+asked[0].Path, "getStreamPicture /api/v3/streams/cam-b/picture")
}

func TestPictures(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	type O = outdoors.PictureOptions
	get := func(y *outdoors.Yard, o *O) *outdoors.Picture {
		p, err := y.Picture(ctx, o)
		return must(t, p, err)
	}
	p := get(y, &O{Stream: "cam-a", At: "2026-12-03T05:33:00Z"})
	equal(t, "JPEG", string(p.JPEG[:2]), "\xff\xd8")
	size := len(p.JPEG)
	equal(t, "words", p.Describe(), fmt.Sprintf("picture of cam-a, 2026-12-03 05:33:00Z, %d bytes", size))
	same(t, "data", p.ToMap(), map[string]any{"source": "cam-a", "time": "2026-12-03T05:33:00.000Z", "bytes": size})
	path := filepath.Join(t.TempDir(), "x.jpg")
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	equal(t, "file", string(must(t, b, err)), string(p.JPEG))
	equal(t, "of a stream", get(y.Stream("cam-b"), nil).Source, "cam-b")
	same(t, "of a visit", get(y, &O{Visit: visit17}).ToMap(),
		map[string]any{"source": visit17 + " (best view)", "time": nil, "bytes": size})
	equal(t, "when", get(y, &O{Visit: visit17, When: "left"}).Source, visit17+" (as it left)")
	equal(t, "when", get(y, &O{Visit: visit17, When: "arrived"}).Source, visit17+" (as it came)")
	_, err = y.Picture(ctx, nil)
	e := fails(t, err, outdoors.CodeInvalidParam)
	equal(t, "several", strings.HasPrefix(e.Message, "there are several streams, say which one: cam-a, cam-b, "), true)
	equal(t, "field", e.Field, "stream")
	_, err = y.Place("nothing").Picture(ctx, nil)
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "place")
	_, err = yardOf(t, emptyUnit(t, "")).Picture(ctx, nil)
	fails(t, err, outdoors.CodeNoData)
	_, err = y.Picture(ctx, &O{Visit: visit17, When: "worst"})
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "when")
	_, err = y.Picture(ctx, &O{Stream: "cam-a", At: outdoors.Epoch(1e12)})
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "at")
}

func TestAPictureIsOfAStreamOrOfAVisit(t *testing.T) {
	fake := yardUnit(t, nil)
	y := yardOf(t, fake)
	type O = outdoors.PictureOptions
	for _, at := range []*outdoors.Yard{y, y.Stream("cam-a")} {
		for _, c := range []struct {
			options        O
			field, message string
		}{
			{O{Stream: "cam-a", Visit: visit17}, "stream", "give a stream or a visit, not both"},
			{O{Stream: "x", Visit: visit17, At: "now", When: "left"}, "stream", "give a stream or a visit, not both"},
			{O{Visit: visit17, At: outdoors.Epoch(1e12)}, "at", "at is for the picture of a stream"},
			{O{Stream: "cam-a", When: "best"}, "when", "when is for the picture of a visit"},
			{O{At: "now", When: "worst"}, "when", "when is for the picture of a visit"},
		} {
			_, err := at.Picture(ctx, &c.options)
			e := fails(t, err, outdoors.CodeInvalidParam)
			equal(t, "why", e.Field+": "+e.Message, c.field+": "+c.message)
		}
	}
	equal(t, "asked", len(fake.Requests()), 0)
	p, err := y.Stream("cam-c").Picture(ctx, &O{Visit: visit17})
	equal(t, "of a visit", must(t, p, err).Source, visit17+" (best view)")
}

func TestJSONIsToMap(t *testing.T) {
	y := yardOf(t, yardUnit(t, nil))
	p, err := y.Picture(ctx, &outdoors.PictureOptions{Stream: "cam-a"})
	s, saveErr := y.Save(ctx, filepath.Join(t.TempDir(), "x.ndjson"), nil)
	replay := outdoors.NewReplay(recordingOf(t, "yard-synthetic.ndjson"))
	for _, x := range []interface{ ToMap() map[string]any }{must(t, p, err), must(t, s, saveErr), replay} {
		b, err := json.Marshal(x)
		same(t, "JSON", json.RawMessage(must(t, b, err)), x.ToMap())
	}
}

func TestRequestsAreTriedAgain(t *testing.T) {
	fake := yardUnit(t, nil)
	y := yardOf(t, fake)
	fake.Fail("getRoot", outdoorstest.Failure{RetryMS: outdoors.Ptr(int64(1500))})
	fake.Fail("getRoot", outdoorstest.Failure{Status: 502, Code: "bad_gateway"})
	fake.Disconnect("getRoot", 1)
	root, err := y.About(ctx)
	equal(t, "api", *must(t, root, err).API, "pdigger-outdoors")
	slept := fake.Time.Slept()
	equal(t, "waits", len(slept), 3)
	for i, limits := range [][2]time.Duration{{1500, 1750}, {0, 500}, {0, 1000}} {
		lo, hi := limits[0]*time.Millisecond, limits[1]*time.Millisecond
		equal(t, slept[i].String(), slept[i] >= lo && slept[i] <= hi, true)
	}
	busy := outdoorstest.Failure{Status: 429, Code: "too_many_requests", RetryMS: outdoors.Ptr(int64(30_000))}
	fake.Fail("getRoot", busy)
	_, err = y.About(ctx)
	last := must(t, fake.Time.Slept(), err)[3]
	equal(t, last.String(), last > 30*time.Second && last <= 30_250*time.Millisecond, true)
	busy.RetryMS = outdoors.Ptr(int64(30_001))
	fake.Fail("getRoot", busy)
	_, err = y.About(ctx)
	equal(t, "asked to wait", *fails(t, err, outdoors.CodeTooManyRequests).RetryMS, 30_001)
	equal(t, "waits", len(fake.Time.Slept()), 4)
	fake.Disconnect("getRoot", 4)
	_, err = y.About(ctx)
	equal(t, "gave up", fails(t, err, outdoors.CodeTransport).Error(), "transport: getRoot: connection refused")
	equal(t, "waits", len(fake.Time.Slept()), 7)
}

func TestCodeThatMakesItsOwnYard(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"type": "car"}))
	fake.Publish("event", outdoorstest.MakeEvent("stopped", nil))
	fake.Fail("getRoot", outdoorstest.Failure{})
	end := outdoorstest.UseFake(fake)
	y, err := outdoors.NewYard("", nil)
	root, err2 := must(t, y, err).About(ctx)
	equal(t, "unit", *must(t, root, err2).UnitID, "yard-unit")
	equal(t, "type", *visits(t, y, nil)[0].Type(), "car")
	replay, err := outdoors.OpenReplay(ctx, "http://outdoors-orin.local:8130/api/v3/export", nil)
	v, err2 := must(t, replay, err).Visits(ctx, nil)
	equal(t, "visits", len(must(t, v, err2)), 1)
	equal(t, "waits", len(fake.Time.Slept()), 1)
	end()
	y, err = outdoors.NewYard("", &outdoors.Options{Retries: outdoors.Ptr(0),
		Transport: refusing(func(*http.Request) (*http.Response, error) { return nil, errors.New("no unit") })})
	_, err = must(t, y, err).About(ctx)
	equal(t, "after it", fails(t, err, outdoors.CodeTransport).Message, "getRoot: no unit")
}

// refusing is a transport made of a function.
type refusing func(*http.Request) (*http.Response, error)

func (f refusing) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAStreamWithoutAPlace(t *testing.T) {
	now, err := yardOf(t, emptyUnit(t, `,"streams":[{"id":"x"}],"places":[{"id":"p"}]`)).Stream("x").Now(ctx, nil)
	equal(t, "place", must(t, now, err).Place, "p")
}

func TestTheOnlyStreamNeedNotBeNamed(t *testing.T) {
	fake := emptyUnit(t, `,"streams":[{"id":"x"}]`)
	fake.Publish("event", outdoorstest.MakeEvent("stopped", outdoorstest.With{"stream": "x"}))
	p, err := yardOf(t, fake).Picture(ctx, nil)
	equal(t, "source", must(t, p, err).Source, "x")
}

// TestErrorsOfTheUnitComeThrough checks that every call passes on what goes wrong with any of its requests.
func TestErrorsOfTheUnitComeThrough(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.ndjson")
	calls := map[string]func(*outdoors.Yard) error{
		"about":     func(y *outdoors.Yard) error { _, err := y.About(ctx); return err },
		"places":    func(y *outdoors.Yard) error { _, err := y.Places(ctx); return err },
		"streams":   func(y *outdoors.Yard) error { _, err := y.Streams(ctx); return err },
		"alignment": func(y *outdoors.Yard) error { _, err := y.Alignment(ctx, nil); return err },
		"now":       func(y *outdoors.Yard) error { _, err := y.Now(ctx, nil); return err },
		"visits":    func(y *outdoors.Yard) error { _, err := y.Visits(ctx, nil); return err },
		"visit":     func(y *outdoors.Yard) error { _, err := y.Visit(ctx, "weighbridge-V000001"); return err },
		"events":    func(y *outdoors.Yard) error { _, err := y.Events(ctx, nil); return err },
		"counts":    func(y *outdoors.Yard) error { _, err := y.Counts(ctx, nil); return err },
		"picture":   func(y *outdoors.Yard) error { _, err := y.Picture(ctx, nil); return err },
		"save":      func(y *outdoors.Yard) error { _, err := y.Save(ctx, path, nil); return err },
		"watch":     func(y *outdoors.Yard) error { _, err := collect(y.Watch(ctx, nil)); return err },
		"follow": func(y *outdoors.Yard) error {
			_, err := collect(y.Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}))
			return err
		},
	}
	// the operations of each call, when the yard is narrowed to a stream: what fails in them fails the call
	operations := map[string]string{
		"about": "getRoot", "places": "listPlaces", "streams": "listStreams", "alignment": "getStream getAlignment",
		"now": "getStream getNow", "visits": "listVisits", "visit": "getVisit", "events": "listEvents",
		"counts": "listVisits getStream", "picture": "getStreamPicture",
		"save":  "getStream exportLog listPlaces listStreams listVisits listEvents",
		"watch": "getStream live", "follow": "live listVisits",
	}
	for name, call := range calls {
		for _, operation := range strings.Fields(operations[name]) {
			fake := outdoorstest.New(nil)
			fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
			fake.Fail(operation, outdoorstest.Failure{Status: 418, Code: "teapot", Times: 9})
			err := call(yardOf(t, fake).Stream("cam-a"))
			if e := outdoors.AsError(err); e == nil || e.Code != "teapot" {
				t.Errorf("%s, when %s fails: %v", name, operation, err)
			}
			if _, err := os.Stat(path); err == nil {
				t.Errorf("%s left a file", name)
			}
		}
	}
	fake := outdoorstest.New(nil)
	fake.Fail("listPlaces", outdoorstest.Failure{Status: 418, Code: "teapot"})
	_, err := yardOf(t, fake).Now(ctx, nil)
	fails(t, err, "teapot")
	fake.Fail("listStreams", outdoorstest.Failure{Status: 418, Code: "teapot"})
	_, err = yardOf(t, fake).Picture(ctx, nil)
	fails(t, err, "teapot")
}

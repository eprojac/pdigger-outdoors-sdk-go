package pdiggeroutdoors_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// ---- pages ----------------------------------------------------------------------------------------------------------

func TestSoManyOfSeveralPages(t *testing.T) {
	fake := outdoorstest.New(nil)
	for n := range 450 {
		fake.AddVisit(outdoorstest.MakeVisit(fmt.Sprintf("v%04d", n), With{
			"start": fmt.Sprintf("2026-12-03T05:%02d:%02d.000Z", n/60, n%60)}))
	}
	y, c := yardOf(t, fake), clientOf(t, fake)
	before := 0
	for _, wanted := range []int{1, 199, 200, 201, 250, 399, 400, 401, 450} {
		got := ids(visits(t, y, &outdoors.VisitsOptions{Limit: &wanted}))
		equal(t, "how many", len(got), wanted)
		equal(t, "the first", got[0], fmt.Sprintf("v%04d", 450-wanted))
		equal(t, "the last", got[wanted-1], "v0449")
		var asked []string
		for _, r := range requests(fake, "listVisits")[before:] {
			asked = append(asked, r.Params["limit"])
		}
		before += len(asked)
		var want []string
		for left := wanted; left > 0; left -= 200 {
			want = append(want, fmt.Sprint(min(200, left)))
		}
		same(t, fmt.Sprint(wanted), asked, want)
		all, err := collect(c.Visits(ctx, &outdoors.VisitFilter{Limit: &wanted}))
		equal(t, "of the client", len(list(t, all, err)), wanted)
		before = len(requests(fake, "listVisits"))
	}
	all, err := collect(c.Visits(ctx, nil))
	equal(t, "all", len(list(t, all, err)), 450)
	n := 0
	for v, err := range c.Visits(ctx, nil) {
		if n++; must(t, v, err).ID == "v0250" {
			break
		}
	}
	equal(t, "left in the second page", n, 251)
}

func TestAPageThatComesAgain(t *testing.T) {
	again := func(*http.Request) (*http.Response, error) {
		return outdoorstest.JSONReply(200, With{"items": []any{}, "next": "same"}), nil
	}
	y, err := outdoors.NewYard("http://x", &outdoors.Options{Transport: refusing(again)})
	_, err = must(t, y, err).Visits(ctx, nil)
	equal(t, "message", fails(t, err, outdoors.CodeDecode).Message, "listVisits: the unit gives the same page again")
	_, err = collect(y.Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}))
	fails(t, err, outdoors.CodeDecode)
}

func TestASecondPageThatFails(t *testing.T) {
	fake := outdoorstest.New(nil)
	for n := range 201 {
		fake.AddVisit(outdoorstest.MakeVisit(fmt.Sprintf("v%04d", n), nil))
	}
	o := fake.Options()
	o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Has("cursor") {
			return outdoorstest.JSONReply(418, With{"error": With{"code": "teapot"}}), nil
		}
		return fake.RoundTrip(r)
	})
	y, err := outdoors.NewYard("http://fake", o)
	_, err = must(t, y, err).Visits(ctx, nil)
	fails(t, err, "teapot")
	_, err = y.Stream("cam-a").Counts(ctx, nil)
	fails(t, err, "teapot")
	_, err = collect(y.Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}))
	fails(t, err, "teapot")
}

// TestCountsOfAStreamLeaveMergedVisitsOut checks a unit that lists them.
func TestCountsOfAStreamLeaveMergedVisitsOut(t *testing.T) {
	fake := outdoorstest.New(nil)
	var items []any
	for _, state := range []string{"closed", "merged", "open"} {
		items = append(items, outdoorstest.MakeVisit(state, With{"state": state}))
	}
	fake.Reply("listVisits", outdoorstest.JSONReply(200, With{"items": items, "next": nil,
		"from": "2026-12-03T05:00:00Z", "to": "2026-12-03T06:00:00Z"}))
	c, err := yardOf(t, fake).Stream("cam-a").Counts(ctx, nil)
	equal(t, "counts", fmt.Sprint(must(t, c, err).Total.Arrived, c.Total.Left), "2 1")
}

// ---- connections ----------------------------------------------------------------------------------------------------

func TestAReplyThatRefusesAStreamIsRead(t *testing.T) {
	fake := yardUnit(t, nil)
	y, c := yardOf(t, fake), clientOf(t, fake)
	one := func(_ any, err error) error { return err }
	for i, call := range []func() error{
		func() error { return one(collect(y.Place("nowhere").Follow(ctx, nil))) },
		func() error {
			return one(collect(y.Place("nowhere").Follow(ctx, &outdoors.FollowOptions{Since: "-1h"})))
		},
		func() error { return one(collect(y.Follow(ctx, &outdoors.FollowOptions{Since: "soon"}))) },
		func() error { return one(collect(c.Live(ctx, &outdoors.LiveOptions{Place: "nowhere"}))) },
		func() error { return one(collect(c.Follow(ctx, &outdoors.FollowVisitsOptions{Place: "nowhere"}))) },
		func() error { return one(collect(c.Export(ctx, &outdoors.ExportOptions{Place: "nowhere"}))) },
	} {
		e := fails(t, call(), outdoors.CodeInvalidParam)
		field := "place"
		if i == 2 {
			field = "from"
		}
		equal(t, fmt.Sprint(i), fmt.Sprint(e.Status, e.Field), "400"+field)
	}
	_, err := collect(c.Streams.Frames(ctx, "nothing", nil))
	equal(t, "status", fails(t, err, outdoors.CodeNotFound).Status, 404)
}

func TestGivingUpIsForEveryStream(t *testing.T) {
	fake := frameUnit(t, 20)
	fake.ByeAfter(1, "", "", 99)
	fake.ByeAfter(1, "streamFrames", "", 99)
	c := clientOf(t, fake)
	most := outdoors.Ptr(2)
	one := func(_ any, err error) error { return err }
	for _, call := range []func() error{
		func() error { return one(collect(c.Live(ctx, &outdoors.LiveOptions{MaxReconnects: most}))) },
		func() error { return one(collect(c.Follow(ctx, &outdoors.FollowVisitsOptions{MaxReconnects: most}))) },
		func() error {
			return one(collect(c.Follow(ctx, &outdoors.FollowVisitsOptions{Since: "now", MaxReconnects: most})))
		},
		func() error {
			return one(collect(c.Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{MaxReconnects: most})))
		},
		func() error {
			return one(collect(c.Streams.Packets(ctx, "cam-a", &outdoors.PacketsOptions{MaxReconnects: most})))
		},
	} {
		equal(t, "message", fails(t, call(), outdoors.CodeStreamClosed).Message,
			"gave up after 2 reconnects: the unit ends every connection at once")
	}
}

func TestOneConnectionOnly(t *testing.T) {
	fake := frameUnit(t, 20)
	c := clientOf(t, fake)
	fake.ByeAfter(2, "", "", 0)
	messages, err := collect(c.API.Live(ctx, &outdoors.LiveParams{Kinds: []string{"visit"},
		LastEventID: outdoors.Ptr(int64(50))}))
	equal(t, "kinds", kindsOf(list(t, messages, err)), "bye hello visit")
	equal(t, "the first", messages[0].(*outdoors.HelloMessage).Describe() != "", true)
	for _, stream := range []iter.Seq2[*outdoors.Frame, error]{
		c.API.StreamFrames(ctx, "cam-a", nil),
		c.Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{NoResume: true}),
	} {
		fake.ByeAfter(2, "streamFrames", "", 0)
		frames, err := collect(stream)
		equal(t, "frames", len(list(t, frames, err)), 1)
	}
	fake.ByeAfter(2, "streamFrames", "", 0)
	packets, err := collect(c.Streams.Packets(ctx, "cam-a", &outdoors.PacketsOptions{NoResume: true}))
	equal(t, "packets", len(list(t, packets, err)), 1)
	fake.BreakAfter(1, "", 0)
	_, err = collect(c.API.Live(ctx, nil))
	fails(t, err, outdoors.CodeTransport)
	equal(t, "live", len(requests(fake, "live")), 2)
	equal(t, "frames", len(requests(fake, "streamFrames")), 3)
}

func TestFramesAfterABreakAreReadFromTheNewestOneOn(t *testing.T) {
	fake := frameUnit(t, 8)
	fake.BreakAfter(3, "streamFrames", 0)
	frames := first(t, 17, clientOf(t, fake).Streams.Frames(ctx, "cam-a", nil))
	equal(t, "frames", numbers(frames), fromTo(26349, 26365))
	var asked []string
	for _, r := range requests(fake, "listStreamFrames") {
		asked = append(asked, r.Params["from"])
	}
	same(t, "asked", asked, []string{"2026-12-03T06:57:01.840Z"})
}

func TestWhatGoesWrongWithTheFramesInBetween(t *testing.T) {
	fake := frameUnit(t, 8)
	fake.BreakAfter(3, "streamFrames", 0)
	fake.Fail("listStreamFrames", outdoorstest.Failure{Status: 418, Code: "teapot"})
	_, err := collect(clientOf(t, fake).Streams.Frames(ctx, "cam-a", nil))
	fails(t, err, "teapot")
	fake = frameUnit(t, 8)
	fake.Fail("listStreamFrames", outdoorstest.Failure{Status: 418, Code: "teapot"})
	_, err = collect(clientOf(t, fake).Streams.Frames(ctx, "cam-a", &outdoors.FramesOptions{Since: "-1m"}))
	fails(t, err, "teapot")
}

func TestAnEventThatIsNoFrameIsPassedOverInSilence(t *testing.T) {
	fake := frameUnit(t, 20)
	fake.Inject("event: odd\ndata: {}\n\n", 0, "streamFrames")
	fake.ByeAfter(2, "streamFrames", "", 0)
	var out bytes.Buffer
	o := fake.Options()
	o.Logger = slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c, err := outdoors.NewClient("http://fake", o)
	frames, err := collect(must(t, c, err).API.StreamFrames(ctx, "cam-a", nil))
	equal(t, "frames", len(list(t, frames, err)), 1)
	equal(t, "the log", out.String(), "")
}

// TestAUnitThatStartsAnew checks that a unit that lost its log tells of other visits under the same ids.
func TestAUnitThatStartsAnew(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	step := 0
	fake.OnIdle(func() error {
		step++
		switch step {
		case 1:
			fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000002", With{"type": "car"}))
		case 2:
			fake.Restart(true)
			fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000002", With{"type": "tractor", "rev": 2}))
			return errors.New("the unit is gone")
		}
		return nil
	})
	var seen []string
	for _, r := range until(t, yardOf(t, fake).Follow(ctx, nil)) {
		seen = append(seen, r.ID()+" "+*r.Type())
	}
	same(t, "visits", seen, []string{"weighbridge-V000002 car", "weighbridge-V000002 tractor"})
	equal(t, "names", len(requests(fake, "listPlaces")), 2)
}

// TestNothingIsMissedBetweenTheHistoryAndTheLiveStream lets visits close at every request of a follower.
func TestNothingIsMissedBetweenTheHistoryAndTheLiveStream(t *testing.T) {
	for _, operation := range []string{"live", "listPlaces", "listStreams", "listVisits"} {
		fake := outdoorstest.New(nil)
		var want []string
		close := func() {
			id := fmt.Sprintf("v%02d", len(want))
			want = append(want, id)
			at := fmt.Sprintf("2026-12-03T06:%02d:00.000Z", len(want))
			fake.CloseVisit(outdoorstest.MakeVisit(id, With{"start": "2026-12-03T06:00:00.000Z", "end": at}))
		}
		close()
		o := fake.Options()
		o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
			before := len(requests(fake, operation))
			reply, err := fake.RoundTrip(r) // the reply is made, and then a visit closes before it is read
			if len(requests(fake, operation)) > before {
				close()
			}
			return reply, err
		})
		y, err := outdoors.NewYard("http://fake", o)
		got := until(t, must(t, y, err).Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}))
		equal(t, operation, reportIDs(t, got), strings.Join(want, " "))
		equal(t, operation, len(want) >= 2, true)
	}
}

// ---- replies that are not what the API documents ----------------------------------------------------------------------

// signIn is a page of something between the program and the unit.
func signIn(status int, kind string) *http.Response {
	r := body(status, kind, "<html>sign in</html>")
	r.Header.Set("Location", "http://elsewhere/")
	return r
}

func TestASignInPageInsteadOfTheUnit(t *testing.T) {
	folder := t.TempDir()
	one := func(_ any, err error) error { return err }
	for status, kind := range map[int]string{200: "text/html", 302: "text/html", 204: "", 304: "", 101: ""} {
		y, err := outdoors.NewYard("http://x", &outdoors.Options{
			Transport: refusing(func(*http.Request) (*http.Response, error) { return signIn(status, kind), nil })})
		must(t, y, err)
		for i, call := range []func() error{
			func() error { return one(y.About(ctx)) },
			func() error { return one(y.Visits(ctx, nil)) },
			func() error { return one(y.Picture(ctx, &outdoors.PictureOptions{Stream: "cam-a"})) },
			func() error { return one(y.Picture(ctx, &outdoors.PictureOptions{Visit: visit17})) },
			func() error { return one(collect(y.Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}))) },
			func() error { return one(collect(y.Follow(ctx, nil))) },
			func() error { return one(y.Save(ctx, filepath.Join(folder, "x.ndjson"), nil)) },
		} {
			e := fails(t, call(), outdoors.CodeDecode)
			if i > 1 || status != 200 {
				equal(t, fmt.Sprint(i, e), e.Status, status)
			}
		}
	}
	equal(t, "files", filesIn(t, folder), "")
}

func TestASignInPageForTheClient(t *testing.T) {
	c, err := outdoors.NewClient("http://x", &outdoors.Options{
		Transport: refusing(func(*http.Request) (*http.Response, error) { return signIn(200, "Text/HTML; charset=utf-8"), nil })})
	must(t, c, err)
	one := func(_ any, err error) error { return err }
	for want, calls := range map[string][]func() error{
		"live: text/event-stream is expected, not text/html": {
			func() error { return one(collect(c.Live(ctx, nil))) },
			func() error { return one(collect(c.Follow(ctx, nil))) },
			func() error { return one(collect(c.API.Live(ctx, nil))) },
		},
		"streamFrames: text/event-stream is expected, not text/html": {
			func() error { return one(collect(c.Streams.Frames(ctx, "cam-a", nil))) },
		},
		"exportLog: application/x-ndjson is expected, not text/html": {
			func() error { return one(collect(c.Export(ctx, nil))) },
		},
		"getMetrics: text/plain is expected, not text/html": {
			func() error { return one(c.API.GetMetrics(ctx)) },
		},
		"getStreamPicture: image/jpeg is expected, not text/html": {
			func() error { return one(c.Streams.Picture(ctx, "cam-a", nil)) },
		},
	} {
		for _, call := range calls {
			e := fails(t, call(), outdoors.CodeDecode)
			equal(t, "message", fmt.Sprint(e.Status, e.Message), "200"+want)
		}
	}
}

func TestASignInPageAfterABreakEndsAStream(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	fake.ByeAfter(2, "", "", 0)
	fake.Reply("live", outdoorstest.JSONReply(200, 1)) // the connection that only tells the number: no stream, an error
	_, err := collect(yardOf(t, fake).Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}))
	fails(t, err, outdoors.CodeDecode)
	fake = outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	var got []string
	for r, err := range yardOf(t, fake).Follow(ctx, &outdoors.FollowOptions{Since: "-1h"}) {
		if err != nil {
			fails(t, err, outdoors.CodeDecode)
			break
		}
		got = append(got, r.ID())
		fake.ByeAfter(0, "", "", 0)
		fake.OnIdle(func() error { return nil })
		fake.Reply("live", signIn(302, "text/html"))
	}
	equal(t, "visits", strings.Join(got, " "), "weighbridge-V000001")
}

func TestTypesWithMoreToSay(t *testing.T) {
	reply := func(r *http.Response) *outdoors.Yard {
		y, err := outdoors.NewYard("http://x", &outdoors.Options{
			Transport: refusing(func(*http.Request) (*http.Response, error) { return r, nil })})
		return must(t, y, err)
	}
	p, err := reply(body(200, "Image/JPEG; q=1", "x")).Picture(ctx, &outdoors.PictureOptions{Stream: "cam-a"})
	equal(t, "picture", string(must(t, p, err).JPEG), "x")
	places, err := reply(body(203, "text/plain", `{"items": []}`)).Places(ctx)
	equal(t, "places", len(list(t, places, err)), 0)
}

func TestAnEmptyPicture(t *testing.T) {
	fake := yardUnit(t, nil)
	fake.Reply("getStreamPicture", body(200, "image/jpeg", ""))
	_, err := yardOf(t, fake).Picture(ctx, &outdoors.PictureOptions{Stream: "cam-a"})
	e := fails(t, err, outdoors.CodeDecode)
	equal(t, "message", fmt.Sprint(e.Status, e.Message), "200picture of cam-a: the reply is empty")
}

func TestRepliesThatAreNotJSON(t *testing.T) {
	for text, want := range map[string]string{
		"no json":    "getRoot: the reply is not JSON (invalid character 'o' in literal null (expecting 'u'))",
		"\xff":       "getRoot: the reply is not JSON (it is not UTF-8)",
		"{} {}":      "getRoot: the reply is not JSON (something follows the JSON value)",
		"[]":         "Root: not a JSON object",
		`{"api":NaN`: "getRoot: the reply is not JSON (invalid character 'N' looking for beginning of value)",
	} {
		fake := yardUnit(t, nil)
		fake.Reply("getRoot", body(200, "application/json", text))
		_, err := yardOf(t, fake).About(ctx)
		equal(t, text, fails(t, err, outdoors.CodeDecode).Message, want)
	}
	fake := yardUnit(t, nil)
	fake.Reply("getRoot", body(200, "application/json", "\ufeff{}"))
	_, err := yardOf(t, fake).About(ctx)
	must(t, 0, err)
}

func TestRepliesThatBreak(t *testing.T) {
	broken := func(status int) *outdoors.API {
		c, err := outdoors.NewClient("http://x", &outdoors.Options{Retries: outdoors.Ptr(0),
			Transport: refusing(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Body: io.NopCloser(io.MultiReader(strings.NewReader("{"),
					readerOf(func([]byte) (int, error) { return 0, errors.New("cut off") })))}, nil
			})})
		return must(t, c, err).API
	}
	_, err := broken(200).GetRoot(ctx)
	equal(t, "message", fails(t, err, outdoors.CodeTransport).Message, "getRoot: cut off")
	_, err = broken(403).GetRoot(ctx)
	equal(t, "message", fails(t, err, outdoors.CodeForbidden).Message, "HTTP 403")
}

// ---- headers --------------------------------------------------------------------------------------------------------

func TestEveryHeaderIsSentOnce(t *testing.T) {
	var sent []http.Header
	for token, authorization := range map[string]string{"secret": "Bearer secret", "": "Basic x",
		"two\twords": "Bearer two\twords"} {
		sent = nil
		y, err := outdoors.NewYard("http://x", &outdoors.Options{Token: token,
			Headers: map[string]string{"user-agent": "mine", "accept": "text/html", "authorization": "Basic x", "X-Site": "north"},
			Transport: refusing(func(r *http.Request) (*http.Response, error) {
				sent = append(sent, r.Header)
				return outdoorstest.JSONReply(200, With{}), nil
			})})
		_, err = must(t, y, err).About(ctx)
		must(t, 0, err)
		for name, want := range map[string]string{"User-Agent": "mine", "Accept": "application/json",
			"Authorization": authorization, "X-Site": "north"} {
			same(t, name, sent[0].Values(name), []string{want})
		}
		equal(t, "how many", len(sent[0]), 4)
	}
}

func TestASecretThatNoHeaderTakesIsRefusedAndNotShown(t *testing.T) {
	for _, value := range []string{"secret\n", "sec\r\nX-Other: 1", "secrεt", "secret\x7f", "secret\x00", "ecret\xff"} {
		for field, o := range map[string]*outdoors.Options{"token": {Token: value},
			"headers": {Headers: map[string]string{"X-Key": value}}} {
			_, err := outdoors.NewYard("http://x", o)
			e := fails(t, err, outdoors.CodeInvalidParam)
			equal(t, "message", e.Error(), "invalid_param: "+field+
				": a line end or a character no header takes (field "+field+")")
			_, err = outdoors.NewClient("http://x", o)
			fails(t, err, outdoors.CodeInvalidParam)
		}
	}
}

// TestClosingClosesIdleConnections: closing a client closes the idle connections of its transport, if it has a way to.
func TestClosingClosesIdleConnections(t *testing.T) {
	transport := &idle{}
	c, err := outdoors.NewClient("http://x", &outdoors.Options{Transport: transport})
	must(t, c, err).Close()
	equal(t, "closed", transport.closed, 1)
	plain, err := outdoors.NewClient("http://x", &outdoors.Options{Transport: refusing(nil)})
	must(t, plain, err).Close()
}

type idle struct{ closed int }

func (i *idle) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("no unit") }
func (i *idle) CloseIdleConnections()                           { i.closed++ }

func TestNamesWithAnEndedContext(t *testing.T) {
	ended, cancel := context.WithCancel(ctx)
	fake := yardUnit(t, nil)
	y := yardOf(t, fake).Place("weighbridge")
	o := fake.Options()
	o.Transport = refusing(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/streams") {
			cancel()
			return nil, r.Context().Err()
		}
		return fake.RoundTrip(r)
	})
	c, err := outdoors.NewClient("http://fake", o)
	for m, err := range must(t, c, err).Live(ended, nil) {
		equal(t, "message", m == nil, true)
		equal(t, "cause", errors.Is(fails(t, err, outdoors.CodeTransport), context.Canceled), true)
	}
	_, err = y.Now(ended, nil)
	fails(t, err, outdoors.CodeTransport)
	equal(t, "operations", slices.IndexFunc(fake.Requests(), func(s outdoorstest.Seen) bool { return s.Operation == "live" }), -1)
}

// TestALineThatIsTooLong sends a live stream whose line does not end.
func TestALineThatIsTooLong(t *testing.T) {
	const limit = 64 << 20
	piece := strings.Repeat("x", 1<<16)
	for more, want := range map[int]outdoors.ErrorCode{0: outdoors.CodeTransport, 1: outdoors.CodeDecode} {
		left := limit + more - len("data: ")
		c, err := outdoors.NewClient("http://x", &outdoors.Options{
			Transport: refusing(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(strings.NewReader("data: "),
					readerOf(func(p []byte) (int, error) {
						if left == 0 {
							return 0, errors.New("cut off")
						}
						n := copy(p, piece[:min(len(piece), left)])
						left -= n
						return n, nil
					})))}, nil
			})})
		_, err = collect(must(t, c, err).API.Live(ctx, nil))
		e := fails(t, err, want)
		if more > 0 {
			equal(t, "message", e.Message, "a line of the stream is longer than 67108864 characters")
		}
	}
}

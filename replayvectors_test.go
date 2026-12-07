package pdiggeroutdoors_test

import (
	"fmt"
	"iter"
	"path/filepath"
	"sync"
	"testing"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// replayCase is a call on a recording (SDK-DESIGN.md, 9.5).
type replayCase struct {
	Recording, Place, Stream, Call string
	Args                           replayArgs
	Unit                           *bool
	Expect                         any
}

type replayArgs struct {
	ID, Place, Stream, Kind, Type, Load, State, Zone, Bucket, Last, Visit string
	Since, Until, Day, Time                                               outdoors.When
	MinS                                                                  *float64 `json:"min_s"`
	Complete                                                              *bool
	Limit                                                                 *int
}

// ids are the ids of visits.
func ids(visits outdoors.Visits) []string {
	out := []string{}
	for _, v := range visits {
		out = append(out, v.ID())
	}
	return out
}

// collect gives what comes in a loop, up to its error.
func collect[T any](items iter.Seq2[T, error]) ([]T, error) {
	var out []T
	for item, err := range items {
		if err != nil {
			return out, err
		}
		out = append(out, item)
	}
	return out, nil
}

// texts are the lines of a result's text.
func texts[T outdoors.Described](got T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return lines(got.Describe()), nil
}

// answer is what a source says to a case, in plain data.
func answer(source outdoors.Source, c replayCase) any {
	got, err := asked(source, c)
	if err != nil {
		return refusal(source, err)
	}
	return got
}

// refusal is an error in plain data: its code and, of a recording, its text (a unit has its own words).
func refusal(source outdoors.Source, err error) any {
	e := outdoors.AsError(err)
	if e == nil {
		return err.Error()
	}
	if _, ok := source.(*outdoors.Replay); ok {
		return map[string]any{"error": e.Code, "text": e.Error()}
	}
	return map[string]any{"error": e.Code}
}

func asked(source outdoors.Source, c replayCase) (any, error) {
	a := c.Args
	now := &outdoors.NowOptions{Place: a.Place, Kind: a.Kind}
	switch c.Call {
	case "visits":
		visits, err := source.Visits(ctx, &outdoors.VisitsOptions{Place: a.Place, Stream: a.Stream, Kind: a.Kind,
			Since: a.Since, Until: a.Until, Last: a.Last, Day: a.Day, Type: a.Type, Load: a.Load, Zone: a.Zone,
			State: a.State, Complete: a.Complete, MinS: a.MinS, Limit: a.Limit})
		return ids(visits), err
	case "follow":
		visits, err := collect(source.Follow(ctx, &outdoors.FollowOptions{Place: a.Place, Stream: a.Stream,
			Kind: a.Kind, Zone: a.Zone, Since: a.Since}))
		return ids(visits), err
	case "places":
		places, err := source.Places(ctx)
		out := []string{}
		for _, p := range places {
			out = append(out, p.ID)
		}
		return out, err
	case "streams":
		streams, err := source.Streams(ctx)
		out := []string{}
		for _, s := range streams {
			out = append(out, s.ID)
		}
		return out, err
	case "visit":
		return texts(source.Visit(ctx, a.ID))
	case "events":
		return texts(source.Events(ctx, &outdoors.EventsOptions{Place: a.Place, Stream: a.Stream, Visit: a.Visit,
			Kind: a.Kind, Since: a.Since, Until: a.Until, Last: a.Last, Day: a.Day, Limit: a.Limit}))
	case "counts":
		return texts(source.Counts(ctx, &outdoors.CountsOptions{Place: a.Place, Kind: a.Kind, Zone: a.Zone,
			MinS: a.MinS, Since: a.Since, Until: a.Until, Last: a.Last, Day: a.Day, Bucket: a.Bucket}))
	case "now":
		return texts(source.Now(ctx, now))
	case "at":
		return texts(source.At(ctx, a.Time, now))
	case "alignment":
		return texts(source.Alignment(ctx, &outdoors.AlignmentOptions{Place: a.Place}))
	case "picture":
		return texts(source.Picture(ctx, &outdoors.PictureOptions{Stream: a.Stream, Visit: a.Visit}))
	case "summary":
		if replay, ok := source.(*outdoors.Replay); ok {
			return texts(replay.Summary())
		}
	}
	return nil, fmt.Errorf("no call %s", c.Call)
}

// readOnce are the recordings of the fixtures, each read once.
var readOnce sync.Map

// recordingOf is a recording of the fixtures.
func recordingOf(t testing.TB, name string) *outdoors.Recording {
	t.Helper()
	read, _ := readOnce.LoadOrStore(name, sync.OnceValues(func() (*outdoors.Recording, error) {
		return outdoors.ReadRecording(ctx, filepath.Join("fixtures", "recordings", name), nil)
	}))
	r, err := read.(func() (*outdoors.Recording, error))()
	return must(t, r, err)
}

// narrowedReplay is a replay, narrowed to what a case names.
func narrowedReplay(t *testing.T, c replayCase) (replay *outdoors.Replay, err error) {
	replay = outdoors.NewReplay(recordingOf(t, c.Recording))
	if c.Place != "" {
		if replay, err = replay.Place(c.Place); err != nil {
			return nil, err
		}
	}
	if c.Stream != "" {
		return replay.Stream(c.Stream)
	}
	return replay, nil
}

// TestAFakeOfARecordingSavedWithoutSomeKinds checks that a fake unit says what a recording says: that it holds no
// visits, or no events, because it was saved without them.
func TestAFakeOfARecordingSavedWithoutSomeKinds(t *testing.T) {
	for name, call := range map[string]func(*outdoors.Yard) error{
		"../replay/events-only-synthetic.ndjson": func(y *outdoors.Yard) error { _, err := y.Visits(ctx, nil); return err },
		"../replay/visits-only-synthetic.ndjson": func(y *outdoors.Yard) error { _, err := y.Events(ctx, nil); return err },
	} {
		y := yardOf(t, outdoorstest.New(&outdoorstest.Options{Recording: recordingOf(t, name)}))
		e := fails(t, call(y), outdoors.CodeNoData)
		equal(t, name, e.Status, 404)
	}
}

func TestCallsOnARecording(t *testing.T) {
	cases := load[[]replayCase](t, "vectors/replay.json")
	equal(t, "how many", len(cases) > 200, true)
	for _, c := range cases {
		t.Run(short(c), func(t *testing.T) {
			t.Parallel()
			replay, err := narrowedReplay(t, c)
			if err != nil {
				same(t, "replay", refusal(replay, err), c.Expect)
			} else {
				same(t, "replay", answer(replay, c), c.Expect)
			}
			if c.Call == "follow" || !outdoors.Or(c.Unit, true) {
				return
			}
			y := yardOf(t, outdoorstest.New(&outdoorstest.Options{Recording: recordingOf(t, c.Recording)}))
			if c.Place != "" {
				y = y.Place(c.Place)
			}
			if c.Stream != "" {
				y = y.Stream(c.Stream)
			}
			want := c.Expect
			if refused, ok := want.(map[string]any); ok {
				want = map[string]any{"error": refused["error"]}
			}
			same(t, "unit", answer(y, c), want)
		})
	}
}

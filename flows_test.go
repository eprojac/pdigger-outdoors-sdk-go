package pdiggeroutdoors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/halt"
)

// flow is a script of the vectors (SDK-DESIGN.md, 9.4): what is called, what the unit says, and what comes of it.
type flow struct {
	Name      string
	Call      string
	Args      flowArgs
	Client    struct{ Retries *int }
	Exchanges []exchangeOf
	Expect    map[string]any
}

type flowArgs struct {
	Place, Stream, Kind, Type, Load, State, Zone, Bucket, Last string
	Since, Until, Day, Time                                    When
	Kinds                                                      any
	Every                                                      *float64
	MinS                                                       *float64 `json:"min_s"`
	Complete, Resume                                           *bool
	LastID                                                     *int64 `json:"last_id"`
	MaxReconnects                                              *int   `json:"max_reconnects"`
	Messages, Limit                                            *int
}

// kinds is a list, or (in two of the languages) one text with commas.
func (a *flowArgs) kinds() []string {
	switch v := a.Kinds.(type) {
	case string:
		return strings.Split(v, ",")
	case []any:
		var out []string
		for _, kind := range v {
			out = append(out, kind.(string))
		}
		return out
	}
	return nil
}

type exchangeOf struct {
	Request map[string]any
	Reply   struct {
		Status  int
		JSON    json.RawMessage
		Headers map[string]string
		Chunks  []string
		End     string
		Error   string
	}
}

var (
	errRefused   = errors.New("connection refused")
	errBroken    = errors.New("the connection broke")
	errScriptEnd = fmt.Errorf("the script is over: %w", halt.Err)
)

// script is a transport that answers from a flow.
type script struct {
	exchanges []exchangeOf
	at        int
	wrong     []string
}

// requestOf is a request as scripts write it: the path, the parameters, and where a log is resumed.
func requestOf(r *http.Request) map[string]any {
	query := map[string]any{}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		panic(err)
	}
	for k, v := range values {
		query[k] = strings.Join(v, " and ")
	}
	out := map[string]any{"path": r.URL.Path, "query": query}
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		out["last_event_id"] = last
	}
	return out
}

func (s *script) RoundTrip(r *http.Request) (*http.Response, error) {
	if s.at >= len(s.exchanges) {
		return nil, errScriptEnd
	}
	step := s.exchanges[s.at]
	s.at++
	if got := requestOf(r); !reflect.DeepEqual(got, step.Request) {
		s.wrong = append(s.wrong, fmt.Sprintf("exchange %d: expected %v, got %v", s.at, step.Request, got))
	}
	if step.Reply.Error == "connect" {
		return nil, errRefused
	}
	header := http.Header{}
	for k, v := range step.Reply.Headers {
		header.Set(k, v)
	}
	if step.Reply.Chunks != nil {
		body := &chunks{left: append([]string{}, step.Reply.Chunks...), end: step.Reply.End}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(body)}, nil
	}
	status := step.Reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	return answered(status, header, step.Reply.JSON), nil
}

// chunks is a body that comes in pieces.
type chunks struct {
	left []string
	end  string
}

func (c *chunks) Read(p []byte) (int, error) {
	if len(c.left) == 0 {
		if c.end == "break" {
			return 0, errBroken
		}
		return 0, io.EOF
	}
	n := copy(p, c.left[0])
	c.left[0] = c.left[0][n:]
	if c.left[0] == "" {
		c.left = c.left[1:]
	}
	return n, nil
}

// run is a flow that is played.
type run struct {
	t      *testing.T
	f      *flow
	script *script
	waits  []float64
	items  []any
}

func play(t *testing.T, f *flow, advanced bool) map[string]any {
	r := &run{t: t, f: f, script: &script{exchanges: f.Exchanges}, waits: []float64{}, items: []any{}}
	options := &Options{Transport: r.script, Retries: f.Client.Retries,
		Sleep: func(_ context.Context, d time.Duration) error {
			r.waits = append(r.waits, math.Round(d.Seconds()*1e6)/1e6)
			return nil
		}}
	var err error
	if advanced {
		c, bad := NewClient("http://unit", options)
		if bad != nil {
			t.Fatal(bad)
		}
		c.l.random = func() float64 { return 1 }
		err = r.client(c)
	} else {
		y, bad := NewYard("http://unit", options)
		if bad != nil {
			t.Fatal(bad)
		}
		y.l.random = func() float64 { return 1 }
		err = r.yard(y)
	}
	var end any = "done"
	if e := AsError(err); e != nil {
		end = map[string]any{"code": e.Code}
	} else if errors.Is(err, errScriptEnd) {
		end = "script"
	} else if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"items": r.items, "waits": r.waits, "requests": r.script.at, "end": end,
		"wrong": append([]string{}, r.script.wrong...)}
}

// take notes an item as scripts write it: the first line of its text.
func (r *run) take(d Described) {
	text, _, _ := strings.Cut(d.Describe(), "\n")
	r.items = append(r.items, text)
}

// saved notes a file that was written, and what the SDK says about it.
func (r *run) saved(path string, s *Saved, err error) error {
	if err != nil {
		return err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(text), "\n"), "\n") {
		var o map[string]any
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			r.t.Fatal(err)
		}
		if made, ok := o["recorded_from"].(string); ok {
			o["recorded_from"], _, _ = strings.Cut(made, " by ")
		}
		r.items = append(r.items, o)
	}
	r.items = append(r.items, strings.ReplaceAll(s.Describe(), path, "PATH"))
	return nil
}

// each notes the items of a loop, until its error.
func each[T Described](r *run, items func(func(T, error) bool)) (failed error) {
	for item, err := range items {
		if err != nil {
			failed = err
		} else {
			r.take(item)
		}
	}
	return failed
}

// listed notes the items of a list.
func listed[T Described](r *run, items []T, err error) error {
	for _, item := range items {
		r.take(item)
	}
	return err
}

// single notes a single result.
func single[T Described](r *run, item T, err error) error {
	if err == nil {
		r.take(item)
	}
	return err
}

// yard plays a flow in simple mode.
func (r *run) yard(y *Yard) error {
	ctx, a := context.Background(), r.f.Args
	switch r.f.Call {
	case "about":
		got, err := y.About(ctx)
		return single(r, got, err)
	case "now":
		got, err := y.Now(ctx, &NowOptions{Place: a.Place, Kind: a.Kind})
		return single(r, got, err)
	case "at":
		got, err := y.At(ctx, a.Time, &NowOptions{Place: a.Place, Kind: a.Kind})
		return single(r, got, err)
	case "visits":
		got, err := y.Visits(ctx, &VisitsOptions{Place: a.Place, Stream: a.Stream, Kind: a.Kind, Since: a.Since,
			Until: a.Until, Last: a.Last, Day: a.Day, Type: a.Type, Load: a.Load, Zone: a.Zone, State: a.State,
			Complete: a.Complete, MinS: a.MinS, Limit: a.Limit})
		return listed(r, got, err)
	case "counts":
		got, err := y.Counts(ctx, &CountsOptions{Place: a.Place, Kind: a.Kind, Zone: a.Zone, MinS: a.MinS,
			Since: a.Since, Until: a.Until, Last: a.Last, Day: a.Day, Bucket: a.Bucket})
		return single(r, got, err)
	case "follow":
		return each(r, y.Follow(ctx, &FollowOptions{Place: a.Place, Stream: a.Stream, Kind: a.Kind, Zone: a.Zone,
			Since: a.Since}))
	case "watch":
		return each(r, y.Watch(ctx, &NowOptions{Place: a.Place, Kind: a.Kind}))
	case "save":
		path := filepath.Join(r.t.TempDir(), "x.ndjson")
		s, err := y.Save(ctx, path, &SaveOptions{Place: a.Place, Since: a.Since, Until: a.Until, Last: a.Last,
			Day: a.Day, Kinds: a.kinds()})
		return r.saved(path, s, err)
	}
	r.t.Fatalf("no call %s", r.f.Call)
	return nil
}

// client plays a flow in advanced mode (which follows everything unless told otherwise, simple mode only vehicles).
func (r *run) client(c *OutdoorsClient) error {
	ctx, a := context.Background(), r.f.Args
	noResume := !Or(a.Resume, true)
	switch r.f.Call {
	case "follow":
		return each(r, c.Follow(ctx, &FollowVisitsOptions{Place: a.Place, Stream: a.Stream,
			Kind: Or(some(a.Kind), "vehicle"), Zone: a.Zone, Since: a.Since, MaxReconnects: a.MaxReconnects}))
	case "watch":
		return each(r, c.Watch(ctx, a.Place, &WatchOptions{Kind: a.Kind}))
	case "live":
		return each(r, c.Live(ctx, &LiveOptions{Place: a.Place, Stream: a.Stream, Kinds: a.kinds(), Since: a.Since,
			LastID: a.LastID, NoResume: noResume, MaxReconnects: a.MaxReconnects}))
	case "frames":
		var failed error
		for f, err := range c.Streams.Frames(ctx, a.Stream, &FramesOptions{Since: a.Since, Every: a.Every,
			NoResume: noResume, MaxReconnects: a.MaxReconnects}) {
			if err != nil {
				failed = err
			} else {
				r.items = append(r.items, fmt.Sprintf("frame %d %s", f.G, f.Raw["time"]))
			}
		}
		return failed
	case "save":
		path := filepath.Join(r.t.TempDir(), "x.ndjson")
		s, err := c.Save(ctx, path, &ExportOptions{Place: a.Place, Since: a.Since, Until: a.Until, Kinds: a.kinds()})
		return r.saved(path, s, err)
	case "record":
		path := filepath.Join(r.t.TempDir(), "x.ndjson")
		s, err := c.Record(ctx, path, &RecordOptions{Messages: a.Messages, Place: a.Place, Stream: a.Stream,
			Kinds: a.kinds(), Since: a.Since})
		return r.saved(path, s, err)
	}
	r.t.Fatalf("no call %s", r.f.Call)
	return nil
}

func TestFlows(t *testing.T) {
	for _, f := range loadInner[[]flow](t, "vectors/flows.json") {
		t.Run(f.Name, func(t *testing.T) {
			switch f.Call {
			case "frames", "live", "record":
				sameData(t, "advanced mode", play(t, &f, true), f.Expect)
			case "follow", "watch", "save":
				sameData(t, "advanced mode", play(t, &f, true), f.Expect)
				sameData(t, "simple mode", play(t, &f, false), f.Expect)
			default:
				sameData(t, "simple mode", play(t, &f, false), f.Expect)
			}
		})
	}
}

func TestAScriptNotesWhatItDidNotExpect(t *testing.T) {
	f := &flow{Call: "about", Exchanges: []exchangeOf{{Request: map[string]any{"path": "/api/v3/x"}}}}
	f.Exchanges[0].Reply.JSON = json.RawMessage("{}")
	is(t, "wrong", len(play(t, f, false)["wrong"].([]string)), 1)
}

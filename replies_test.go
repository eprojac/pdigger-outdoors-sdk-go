package pdiggeroutdoors

import (
	"bytes"
	"context"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// roundTrip is a transport made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// answered is a reply of a test.
func answered(status int, header http.Header, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(body))}
}

func TestReplies(t *testing.T) {
	index := loadInner[struct {
		Replies []struct {
			Name, Operation, Path, File string
			Query                       map[string]string
			Status                      int
			ReplyHeaders                map[string]string `json:"reply_headers"`
		}
	}](t, "api/INDEX.json").Replies
	read := loadInner[map[string]any](t, "golden/api.json")
	is(t, "how many", len(index), len(read))
	for _, r := range index {
		t.Run(r.Name, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("fixtures", "api", r.File))
			if err != nil {
				t.Fatal(err)
			}
			header := http.Header{}
			for k, v := range r.ReplyHeaders {
				header.Set(k, v)
			}
			var asked *http.Request
			client, err := NewClient("http://unit", &Options{Retries: Ptr(0),
				Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
					asked = req
					return answered(r.Status, header, body), nil
				})})
			if err != nil {
				t.Fatal(err)
			}
			got := ask1(t, client, r.Operation, strings.Split(strings.Trim(r.Path, "/"), "/")[2:], body)
			sameData(t, r.Name, got, read[r.Name])
			if r.Status < 400 {
				is(t, "path", strings.TrimSuffix(asked.URL.Path, "/"), strings.TrimSuffix(r.Path, "/"))
			}
		})
	}
}

// ask1 calls an operation, and gives what the SDK reads in its reply as plain data.
func ask1(t *testing.T, client *OutdoorsClient, op string, parts []string, body []byte) any {
	ctx, api := context.Background(), client.API
	name := func(i int) string {
		if i >= len(parts) {
			return "x"
		}
		s, err := url.PathUnescape(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	var got any
	var err error
	switch op {
	case "getRoot":
		got, err = api.GetRoot(ctx)
	case "getOpenApi":
		got, err = api.GetOpenAPI(ctx)
	case "getHealth":
		got, err = api.GetHealth(ctx)
	case "getMetrics":
		got, err = api.GetMetrics(ctx)
	case "listStreams":
		got, err = api.ListStreams(ctx, nil)
	case "getStream":
		got, err = api.GetStream(ctx, name(1))
	case "listStreamFrames":
		got, err = api.ListStreamFrames(ctx, name(1), nil)
	case "getFrame":
		p := &GetFrameParams{}
		if g, bad := strconv.ParseInt(name(3), 10, 64); bad == nil {
			p.G = &g
		}
		got, err = api.GetFrame(ctx, name(1), p)
	case "getStreamPicture":
		got, err = api.GetStreamPicture(ctx, name(1), nil)
	case "listPlaces":
		got, err = api.ListPlaces(ctx)
	case "getPlace":
		got, err = api.GetPlace(ctx, name(1))
	case "getNow":
		got, err = api.GetNow(ctx, name(1), nil)
	case "getAlignment":
		got, err = api.GetAlignment(ctx, name(1))
	case "listVisits":
		got, err = api.ListVisits(ctx, nil)
	case "getVisit":
		got, err = api.GetVisit(ctx, name(1))
	case "getVisitPath":
		got, err = api.GetVisitPath(ctx, name(1), nil)
	case "getVisitPicture":
		got, err = api.GetVisitPicture(ctx, name(1), nil)
	case "listEvents":
		got, err = api.ListEvents(ctx, nil)
	case "getCounts":
		got, err = api.GetCounts(ctx, nil)
	case "live":
		for _, e := range api.Live(ctx, nil) {
			err = e
		}
		got = eventsIn(t, client.l, op, body)
	case "streamFrames":
		for _, e := range api.StreamFrames(ctx, name(1), nil) {
			err = e
		}
		got = eventsIn(t, client.l, op, body)
	case "exportLog":
		said := []string{}
		for line, e := range api.ExportLog(ctx, nil) {
			if err = e; e == nil {
				said = append(said, line)
			}
		}
		got = map[string]any{"lines": said}
	default:
		t.Fatalf("no operation %s", op)
	}
	if err != nil {
		e := AsError(err)
		var status, field any
		if e.Status != 0 {
			status = e.Status
		}
		if e.Field != "" {
			field = e.Field
		}
		return map[string]any{"error": map[string]any{"code": e.Code, "status": status, "field": field,
			"retry_ms": e.RetryMS, "retryable": e.IsRetryable()}}
	}
	return plainly(got)
}

// eventsIn are the events of a stream's body as plain data.
func eventsIn(t *testing.T, l *link, op string, body []byte) any {
	parser := newSSE()
	events, err := parser.feed(body)
	if err != nil {
		t.Fatal(err)
	}
	said := []any{}
	for _, e := range events {
		if op == "live" {
			if m := l.readEvent(e, nil); m != nil {
				said = append(said, map[string]any{"id": m.ID(), "describe": m.Describe()})
			} else {
				said = append(said, nil)
			}
		} else if f := l.readFrame(e); f != nil {
			said = append(said, plainly(f))
		} else {
			said = append(said, e.name)
		}
	}
	return map[string]any{"events": said, "comments": parser.comments}
}

// plainly is a result as the golden file writes it.
func plainly(v any) any {
	list := func(n int, item func(int) any) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = item(i)
		}
		return out
	}
	switch v := v.(type) {
	case map[string]any:
		if paths, ok := v["paths"].(map[string]any); ok {
			return map[string]any{"operations": len(paths)}
		}
		return v
	case *Health:
		return map[string]any{"status": v.Status, "boot": v.Boot, "uptime_s": v.UptimeS}
	case *Metrics:
		return map[string]any{"metrics": list(len(v.Items), func(i int) any {
			m := v.Items[i]
			if math.IsNaN(m.Value) || math.IsInf(m.Value, 0) {
				return []any{m.Name, m.Labels, nil}
			}
			return []any{m.Name, m.Labels, m.Value}
		})}
	case *Path:
		return map[string]any{"visit": v.Visit, "units": v.Units, "points": list(len(v.Points), func(i int) any {
			p := v.Points[i]
			return []any{iso(p.Time), p.X, p.Y, append([]string{}, p.Cameras...), p.Mode}
		})}
	case *Frame:
		return map[string]any{"frame": v.G, "run": v.Run, "time": iso(v.Time), "packet": v.Packet != nil,
			"objects": list(len(v.Objects), func(i int) any { return v.Objects[i].ID })}
	case *Page[Frame]:
		return pageOf(v.Base, v.Next, isoOrNil(v.Start), isoOrNil(v.End),
			list(len(v.Items), func(i int) any { return plainly(v.Items[i]) }))
	case *Page[Visit]:
		return pageOf(v.Base, v.Next, isoOrNil(v.Start), isoOrNil(v.End),
			list(len(v.Items), func(i int) any { return plainly(v.Items[i]) }))
	case *Page[Event]:
		return pageOf(v.Base, v.Next, isoOrNil(v.Start), isoOrNil(v.End),
			list(len(v.Items), func(i int) any { return plainly(v.Items[i]) }))
	case Results[*Stream]:
		return map[string]any{"items": list(len(v), func(i int) any { return plainly(v[i]) })}
	case Results[*Place]:
		return map[string]any{"items": list(len(v), func(i int) any { return plainly(v[i]) })}
	case *Picture:
		return map[string]any{"describe": v.Describe(), "to_dict": v.ToMap()}
	case Described:
		return map[string]any{"describe": v.Describe()}
	}
	return v
}

func pageOf(_ Base, next *string, from, to any, items []any) any {
	return map[string]any{"items": items, "next": next, "from": from, "to": to}
}

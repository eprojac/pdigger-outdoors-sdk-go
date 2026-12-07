package pdiggeroutdoors

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/halt"
)

// serve is a client of a server of a test, over the real network code.
func serve(t *testing.T, o Options, handler func(http.ResponseWriter, *http.Request)) *OutdoorsClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(handler))
	c, err := NewClient(server.URL, &o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		server.CloseClientConnections()
		server.Close()
	})
	return c
}

// say sends a piece of a body.
func say(w http.ResponseWriter, text string) {
	io.WriteString(w, text)
	w.(http.Flusher).Flush()
}

// codeOf is the code and the message of an error.
func codeOf(t *testing.T, err error) string {
	t.Helper()
	e := AsError(err)
	if e == nil {
		t.Fatalf("no error of the SDK: %v", err)
	}
	return string(e.Code) + " " + e.Message
}

func TestTimeLimits(t *testing.T) {
	limits := func(o *Options) string {
		l, err := newLink("", o)
		is(t, "error", err, nil)
		return fmt.Sprint(l.timeout, l.silence, l.retries)
	}
	is(t, "of a request, of a silent stream, and the retries", limits(nil), "10s 15s 3")
	is(t, "what is given", limits(&Options{Timeout: 60 * time.Second, StreamTimeout: 3500 * time.Millisecond,
		Retries: Ptr(1)}), "1m0s 3.5s 1")
	is(t, "none", limits(&Options{Timeout: -1, StreamTimeout: -1, Retries: Ptr(-1)}), "10s 15s 0")
	is(t, "to connect", dialer().Timeout, 5*time.Second)
	is(t, "of a recording", recordingTimeout, 30*time.Second)
}

// The limits of these tests are long, because the computer may have more to do than to run them.

func TestAUnitThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	var waits atomic.Int32
	c := serve(t, Options{Timeout: time.Second / 2, Retries: Ptr(2),
		Sleep: func(context.Context, time.Duration) error { waits.Add(1); return nil }},
		func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			<-r.Context().Done()
		})
	_, err := c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "transport getRoot: no news for 500ms")
	is(t, "retryable", AsError(err).IsRetryable(), true)
	is(t, "asked", asked.Load(), 3)
	is(t, "waits", waits.Load(), 2)
}

func TestABodyThatStops(t *testing.T) {
	t.Parallel()
	c := serve(t, Options{Timeout: time.Second / 2, Retries: Ptr(-1)}, func(w http.ResponseWriter, r *http.Request) {
		say(w, `{"api":`)
		<-r.Context().Done()
	})
	_, err := c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "transport getRoot: no news for 500ms")
}

func TestASlowUnitIsWaitedForAsLongAsThereIsNews(t *testing.T) {
	t.Parallel()
	const limit = 2 * time.Second
	c := serve(t, Options{Timeout: limit, Retries: Ptr(0)}, func(w http.ResponseWriter, r *http.Request) {
		for _, piece := range strings.SplitAfter(`{"api":"pdigger-outdoors","version":"3.0.0","boot":"b"}`, ",") {
			for _, b := range piece {
				say(w, string(b))
			}
			time.Sleep(limit / 2)
		}
	})
	started := time.Now()
	root, err := c.API.GetRoot(context.Background())
	is(t, "error", err, nil)
	is(t, "api", *root.API, "pdigger-outdoors")
	is(t, "longer than the limit", time.Since(started) > limit, true)
}

// TestOnlyWaitingForTheUnitCounts checks that a program may take as long as it likes between two pieces of a body.
func TestOnlyWaitingForTheUnitCounts(t *testing.T) {
	t.Parallel()
	const limit = time.Second / 4
	x := begin(context.Background(), context.Background(), "live", limit)
	defer x.end()
	req, err := http.NewRequest("GET", "http://x/", nil)
	is(t, "request", err, nil)
	is(t, "reply", x.send(req, func(*http.Request) (*http.Response, error) {
		return answered(200, http.Header{}, []byte("ab")), nil
	}), nil)
	for range 2 {
		time.Sleep(2 * limit)
		n, err := x.Read(make([]byte, 1))
		is(t, "a piece", n == 1 && err == nil && x.ctx.Err() == nil, true)
	}
}

func TestALiveStreamThatIsSilentIsOpenedAgain(t *testing.T) {
	t.Parallel()
	const limit = 2 * time.Second
	var connections atomic.Int32
	c := serve(t, Options{StreamTimeout: limit, Sleep: func(context.Context, time.Duration) error { return nil }},
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/live" {
				w.WriteHeader(404)
				return
			}
			n := int(connections.Add(1))
			w.Header().Set("Content-Type", "text/event-stream")
			say(w, helloOf(10*n)+closedVisit(10*n+1, fmt.Sprint("v", n, " after ", r.Header.Get("Last-Event-ID"))))
			if n == 1 { // signs of life keep a connection open
				for range 11 {
					time.Sleep(limit / 10)
					say(w, ": hb\n\n")
				}
				say(w, closedVisit(11, "again")+closedVisit(12, "late"))
			}
			<-r.Context().Done()
		})
	var got []string
	for m, err := range c.Live(context.Background(), nil) {
		is(t, "error", err, nil)
		got = append(got, m.(*VisitMessage).Visit.ID)
		if len(got) == 3 {
			break
		}
	}
	is(t, "visits", strings.Join(got, ", "), "v1 after , late, v2 after 12")
}

// blocked is a client whose unit never answers, and what it waits for. started is closed by the first request.
func blocked(t *testing.T) (c *OutdoorsClient, started chan struct{}) {
	started = make(chan struct{})
	var once atomic.Bool
	return serve(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/live") {
			w.Header().Set("Content-Type", "text/event-stream")
			say(w, helloOf(1))
		}
		if once.CompareAndSwap(false, true) {
			close(started)
		}
		<-r.Context().Done()
	}), started
}

func TestAContextEndsWhatIsWaitedFor(t *testing.T) {
	c, started := blocked(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	_, err := c.API.GetRoot(ctx)
	is(t, "error", codeOf(t, err), "transport getRoot: context canceled")
	is(t, "cause", errors.Is(err, context.Canceled) && !AsError(err).IsRetryable(), true)
	c, started = blocked(t)
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, err = range c.API.Live(ctx, nil) {
		if err != nil {
			break
		}
	}
	<-started
	is(t, "error", codeOf(t, err), "transport live: context deadline exceeded")
	is(t, "cause", errors.Is(err, context.DeadlineExceeded), true)
}

func TestClosingEndsWhatIsWaitedFor(t *testing.T) {
	c, started := blocked(t)
	go func() { <-started; c.Close() }()
	_, err := c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "stream_closed getRoot: the client is closed")
	is(t, "retryable", AsError(err).IsRetryable(), false)
	c, _ = blocked(t)
	for m, err := range c.API.Live(context.Background(), nil) {
		if err != nil {
			is(t, "error", codeOf(t, err), "stream_closed live: the client is closed")
			break
		}
		is(t, "message", m.Kind(), "hello")
		c.Close()
	}
	is(t, "closed twice", func() bool { c.Close(); return true }(), true)
}

func TestWaitsBetweenTriesEnd(t *testing.T) {
	failing := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }
	waiting := make(chan struct{})
	slow := func(ctx context.Context, d time.Duration) error { close(waiting); return sleep(ctx, time.Hour) }
	c := serve(t, Options{Sleep: slow}, failing)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-waiting; cancel() }()
	_, err := c.API.GetRoot(ctx)
	is(t, "error", codeOf(t, err), "transport getRoot: context canceled")
	waiting = make(chan struct{})
	c = serve(t, Options{Sleep: slow}, failing)
	go func() { <-waiting; c.Close() }()
	_, err = c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "stream_closed getRoot: the client is closed")
	own := errors.New("no more waits")
	c = serve(t, Options{Sleep: func(context.Context, time.Duration) error { return own }}, failing)
	_, err = c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "transport getRoot: no more waits")
	is(t, "cause", errors.Is(err, own), true)
	n := 0
	c = serve(t, Options{Sleep: func(context.Context, time.Duration) error { return own }},
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			say(w, helloOf(1))
		})
	for _, err = range c.Live(context.Background(), nil) {
		n++
	}
	is(t, "error", codeOf(t, err), "transport live: no more waits")
	is(t, "how many", n, 1)
}

func TestTheClock(t *testing.T) {
	const moment = 20 * time.Millisecond
	started := time.Now()
	is(t, "error", sleep(context.Background(), moment), nil)
	is(t, "waited", time.Since(started) >= moment, true)
	ctx, cancel := context.WithTimeout(context.Background(), moment)
	defer cancel()
	is(t, "ended", errors.Is(sleep(ctx, time.Hour), context.DeadlineExceeded), true)
	is(t, "no time", sleep(context.Background(), -1), nil)
}

func TestARealWaitAndARealTry(t *testing.T) {
	var asked atomic.Int32
	c := serve(t, Options{Seed: 7}, func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			w.WriteHeader(502)
			return
		}
		say(w, `{"api":"x"}`)
	})
	root, err := c.API.GetRoot(context.Background())
	is(t, "error", err, nil)
	is(t, "api", *root.API, "x")
	is(t, "asked", asked.Load(), 2)
}

func TestRandomWaits(t *testing.T) {
	a, b, other := randomOf(0, 7), randomOf(7, 9), randomOf(8)
	same, different := true, false
	for range 5 {
		x := a()
		same = same && x == b() && x >= 0 && x < 1
		different = different || x != other()
	}
	is(t, "the same seed", same, true)
	is(t, "another seed", different, true)
	x := randomOf(0, 0)()
	is(t, "without a seed", x >= 0 && x < 1, true)
}

func TestDelays(t *testing.T) {
	l := &link{random: func() float64 { return 1 }}
	var said []string
	for attempt := range 7 {
		said = append(said, fmt.Sprint(l.delay(attempt, nil)))
	}
	is(t, "the longest waits", strings.Join(said, " "), "0.25 0.5 1 2 4 5 5")
	is(t, "what the unit asks for comes on top", l.delay(0, &Error{RetryMS: Ptr(int64(1500))}), 1.75)
	l.random = func() float64 { return 0 }
	is(t, "the shortest wait", l.delay(6, &Error{}), 0)
}

func TestNoConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	c, err := NewClient(address, &Options{Retries: Ptr(0)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.API.GetRoot(context.Background())
	is(t, "error", strings.HasPrefix(codeOf(t, err), "transport getRoot: dial tcp"), true)
	var down *net.OpError
	is(t, "cause", errors.As(err, &down), true)
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var asked atomic.Int32
	c := serve(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	_, err := c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "decode getRoot: this is no reply of the API")
	is(t, "status", AsError(err).Status, 302)
	is(t, "asked", asked.Load(), 1)
}

func TestConnectionsAreUsedAgain(t *testing.T) {
	var connections atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/health" {
			w.WriteHeader(404)
		}
		say(w, `{}`)
	}))
	server.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			connections.Add(1)
		}
	}
	server.Start()
	defer server.Close()
	y, err := NewYard(server.URL, nil)
	is(t, "error", err, nil)
	defer y.Close()
	for range 5 {
		_, err = y.About(context.Background())
		is(t, "error", err, nil)
		_, err = getRootOf(y.l, "/health")
		is(t, "error", codeOf(t, err), "not_found {}")
	}
	is(t, "connections", connections.Load(), 1)
}

func getRootOf(l *link, path string) (*Root, error) {
	return get(context.Background(), l, simple("getRoot", path), readRoot)
}

func TestNothingIsLeftRunning(t *testing.T) {
	c := serve(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/live" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for n := 2; r.Context().Err() == nil; n++ {
			say(w, closedVisit(n, fmt.Sprint("v", n)))
			time.Sleep(time.Millisecond)
		}
	})
	before := runtime.NumGoroutine()
	for range 5 {
		for _, err := range c.Live(context.Background(), nil) {
			is(t, "error", err, nil)
			break
		}
	}
	for range 200 {
		if runtime.NumGoroutine() <= before+4 { // the server's, which end with their connections
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("%d goroutines before, %d after", before, runtime.NumGoroutine())
}

// packed is a client whose unit sends this with Content-Encoding: gzip, through a transport that leaves it as it is.
func packed(t *testing.T, status int, body io.Reader) *OutdoorsClient {
	t.Helper()
	c, err := NewClient("http://x", &Options{Retries: Ptr(0), Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Encoding": {"GZIP"}},
			Body: io.NopCloser(body)}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// gzipped is gzip data.
func gzipped(t *testing.T, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	io.WriteString(w, text)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestRepliesThatArePacked(t *testing.T) {
	data := gzipped(t, `{"api": "`+strings.Repeat("x", 100_000)+`"}`)
	root, err := packed(t, 200, bytes.NewReader(data)).API.GetRoot(context.Background())
	is(t, "error", err, nil)
	is(t, "length", len(*root.API), 100_000)
	_, err = packed(t, 404, bytes.NewReader(gzipped(t, `{"error": {"code": "no_data"}}`))).API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "no_data no_data")
	for what, broken := range map[string][]byte{
		"decode getRoot: gzip: invalid header":        []byte("no gzip data"),
		"decode getRoot: gzip: invalid checksum":      append(bytes.Clone(data[:len(data)-8]), 1, 2, 3, 4, 5, 6, 7, 8),
		"transport getRoot: unexpected EOF":           data[:len(data)-9],
		"decode getRoot: the reply is not JSON (EOF)": {},
	} {
		_, err = packed(t, 200, bytes.NewReader(broken)).API.GetRoot(context.Background())
		is(t, what, codeOf(t, err), what)
	}
	odd := bytes.Clone(data)
	for i := 20; i < len(odd)-8; i++ {
		odd[i] = 0xff
	}
	_, err = packed(t, 200, bytes.NewReader(odd)).API.GetRoot(context.Background())
	is(t, "corrupt", AsError(err).Code, CodeDecode)
}

func TestTheRealTransportUnpacks(t *testing.T) {
	c := serve(t, Options{Retries: Ptr(0)}, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "gzip" {
			w.WriteHeader(400)
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(gzipped(t, `{"api": "packed"}`))
	})
	root, err := c.API.GetRoot(context.Background())
	is(t, "error", err, nil)
	is(t, "api", *root.API, "packed")
}

func TestAReplyWithoutABody(t *testing.T) {
	c, err := NewClient("http://x", &Options{Retries: Ptr(0), Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200}, nil
	})})
	is(t, "error", err, nil)
	_, err = c.API.GetRoot(context.Background())
	is(t, "error", codeOf(t, err), "decode getRoot: the reply is not JSON (EOF)")
}

func TestTheEndOfATestIsNotTriedAgain(t *testing.T) {
	var waits int
	c, err := NewClient("http://x", &Options{
		Sleep:     func(context.Context, time.Duration) error { waits++; return nil },
		Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("over: %w", halt.Err) })})
	is(t, "error", err, nil)
	_, err = c.API.GetRoot(context.Background())
	is(t, "error", errors.Is(err, halt.Err) && AsError(err) == nil, true)
	is(t, "waits", waits, 0)
}

// TestARequestLeavesNothingBehind checks that the link does not remember a request that is over.
func TestARequestLeavesNothingBehind(t *testing.T) {
	link, cancel := context.WithCancel(context.Background())
	defer cancel()
	x := begin(context.Background(), link, "x", time.Hour)
	x.end()
	is(t, "ended", errors.Is(x.ctx.Err(), context.Canceled), true)
	is(t, "still linked", x.unlink(), false)
	is(t, "still timed", x.timer.Stop(), false)
}

func TestARequestIsNotChangedByTheNext(t *testing.T) {
	c := call{op: "x", query: ask().text("a", "1").values}
	other := c.with("b", "2").with("a", "3")
	is(t, "the first", c.query.Encode(), "a=1")
	is(t, "the other", other.query.Encode(), "a=3&b=2")
}

func TestNamesInPaths(t *testing.T) {
	var asked string
	c, err := NewClient("http://x/behind", &Options{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.EscapedPath() + "?" + r.URL.RawQuery
		return answered(200, http.Header{}, []byte("{}")), nil
	})})
	is(t, "error", err, nil)
	c.API.GetVisit(context.Background(), "../a b/ä%?#~_.-Z9")
	is(t, "path", asked, "/behind/api/v3/visits/..%2Fa%20b%2F%C3%A4%25%3F%23~_.-Z9?")
	c.API.ListVisits(context.Background(), &ListVisitsParams{Type: "a&b=ä +", From: " now ", MinS: Ptr(1e-7), Limit: Ptr(7)})
	is(t, "query", asked, "/behind/api/v3/visits?from=now&limit=7&min_s=0.0000001&type=a%26b%3D%C3%A4+%2B")
}

func TestMetrics(t *testing.T) {
	inf := metricValue("inf")
	for _, c := range []struct {
		line, name string
		labels     map[string]string
		value      float64
	}{
		{`x{path="C:\\new"} 1`, "x", map[string]string{"path": `C:\new`}, 1},
		{`x{path="a\nb\"c\t"} 1`, "x", map[string]string{"path": "a\nb\"c\\t"}, 1},
		{`x{a="} 1"} 2`, "x", map[string]string{"a": "} 1"}, 2},
		{"x{a=\"\u2028\", b=\"2\",}\t1.5e3\r", "x", map[string]string{"a": "\u2028", "b": "2"}, 1500},
		{"x{} .5", "x", nil, 0.5},
		{" x:y_Z9 +5. ", "x:y_Z9", nil, 5},
		{"x {a=\"\"} -1E-2", "x", map[string]string{"a": ""}, -0.01},
		{"x -Inf", "x", nil, -inf},
		{"x +infinity", "x", nil, inf},
		{"x 1e999", "x", nil, inf},
		{"x 1 1700000000", "", nil, 0},
		{"not a metric 5", "", nil, 0},
		{"x 1_0", "", nil, 0},
		{"x 0x10", "", nil, 0},
		{"x \u0661", "", nil, 0},
		{"x . ", "", nil, 0},
		{"x", "", nil, 0},
		{`x{a="1"}1`, "", nil, 0},
		{`x{1a="1"} 1`, "", nil, 0},
		{`x{a=1} 1`, "", nil, 0},
		{`x{a="1" 1`, "", nil, 0},
		{"x\v1", "", nil, 0},
		{"# HELP x y", "", nil, 0},
		{"", "", nil, 0},
	} {
		m := readMetrics(c.line + "\n")
		is(t, c.line, m.Text, c.line+"\n")
		if c.name == "" {
			is(t, c.line, len(m.Items), 0)
			continue
		}
		if len(m.Items) != 1 {
			t.Errorf("%s: %v", c.line, m.Items)
			continue
		}
		is(t, c.line, m.Items[0].Name, c.name)
		is(t, c.line, m.Items[0].Value, c.value)
		sameData(t, c.line, m.Items[0].Labels, func() map[string]string {
			if c.labels == nil {
				return map[string]string{}
			}
			return c.labels
		}())
	}
	for _, line := range []string{"x NaN", "x -nan", "x +nAn"} {
		x := readMetrics(line).Items[0].Value
		is(t, line, x != x, true)
	}
	is(t, "two lines", len(readMetrics("a 1\nb 2").Items), 2)
}

// bigBody is a body of 3 MiB; it counts the bytes that were read of it.
type bigBody struct{ read int }

func (b *bigBody) Read(p []byte) (int, error) {
	n := min(len(p), 3<<20-b.read)
	if n == 0 {
		return 0, io.EOF
	}
	b.read += n
	return n, nil
}

func (b *bigBody) Close() error { return nil }

// TestOfAnErrorOnlyAMebibyteIsRead: of the body of an error reply at most 2^20 bytes are read, from the unit and from a
// recording's address.
func TestOfAnErrorOnlyAMebibyteIsRead(t *testing.T) {
	var body *bigBody
	transport := roundTrip(func(*http.Request) (*http.Response, error) {
		body = &bigBody{}
		return &http.Response{StatusCode: 404, Header: http.Header{}, Body: body}, nil
	})
	c, err := NewClient("http://x", &Options{Transport: transport})
	is(t, "error", err, nil)
	_, err = c.API.GetHealth(context.Background())
	is(t, "the unit's", AsError(err).Code, CodeNotFound)
	is(t, "read of it", body.read, maxErrorBody)
	_, err = ReadRecording(context.Background(), "http://files/x", &OpenOptions{Transport: transport})
	is(t, "the recording's", AsError(err).Code, CodeNotFound)
	is(t, "read of it", body.read, maxErrorBody)
}

// stopping is a body that ends what reads it: it calls stop, and fails when the request's context has ended.
type stopping struct {
	ctx  context.Context
	stop func()
}

func (s *stopping) Read([]byte) (int, error) {
	s.stop()
	<-s.ctx.Done()
	return 0, context.Cause(s.ctx)
}

func (s *stopping) Close() error { return nil }

// TestAnErrorReplyThatIsNotReadToItsEnd: when the caller's context ends, or the client is closed, while the body of an
// error reply is read, that is the error, and not the reply's status (which would be tried again).
func TestAnErrorReplyThatIsNotReadToItsEnd(t *testing.T) {
	var stop func()
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Header: http.Header{}, Body: &stopping{r.Context(), stop}}, nil
	})
	c, err := NewClient("http://x", &Options{Transport: transport, Retries: Ptr(0)}) // no wait that the end could end
	is(t, "error", err, nil)
	ctx, cancel := context.WithCancel(context.Background())
	stop = cancel
	_, err = c.API.GetHealth(ctx)
	is(t, "ended", AsError(err) != nil && AsError(err).ended && errors.Is(err, context.Canceled), true)
	stop = c.Close
	_, err = c.API.GetHealth(context.Background())
	is(t, "closed", AsError(err) != nil && AsError(err).Code == CodeStreamClosed, true)
}

// TestATypedNilDefaultTransport: a program that put a nil *http.Transport into http.DefaultTransport still gets one.
func TestATypedNilDefaultTransport(t *testing.T) {
	before := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = before })
	http.DefaultTransport = (*http.Transport)(nil)
	is(t, "a transport", newTransport() != nil, true)
}

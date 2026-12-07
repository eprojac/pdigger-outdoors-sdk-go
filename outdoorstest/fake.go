package outdoorstest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/bridge"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/defaults"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/halt"
)

// ErrExhausted says that a live stream of a FakeUnit has nothing left to send (use errors.Is).
var ErrExhausted = halt.Err

// FakeTime is a clock for the code under test: its waits take no time.
type FakeTime struct {
	mu    sync.Mutex
	slept []time.Duration
}

// Sleep only notes the wait. It is for Options.Sleep.
func (t *FakeTime) Sleep(ctx context.Context, d time.Duration) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.slept = append(t.slept, d)
	return ctx.Err()
}

// Slept is every wait that was asked for.
func (t *FakeTime) Slept() []time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.slept)
}

// Seen is a request that came.
type Seen struct {
	// Operation is the API's name of it, such as listVisits; "" for a path the unit does not have.
	Operation string
	Path      string
	Params    map[string]string
	Header    http.Header
}

// Options say what a FakeUnit has. Nil is no options: all the recording's messages are there, and there are no frames.
type Options struct {
	// Recording says what there is, and what happens. Without one, the unit is empty: it has one place (weighbridge) with
	// the cameras cam-a and cam-b, the zone scale and the gate barrier.
	Recording *outdoors.Recording
	// Stored is how many of the recording's messages the unit has already when the test begins; the others come live, one
	// by one, as streams read on. Nil is all.
	Stored *int
	// Frames are frames by stream, as the API sends them.
	Frames map[string][]map[string]any
	// StoredFrames is how many frames of each stream are stored already; the others come live. Nil is all.
	StoredFrames *int
	// Paths are the points of visits' paths, by visit.
	Paths map[string][]map[string]any
	// Chunk: bodies of streams come in pieces of so many bytes (to test readers). 0 is an event at a time.
	Chunk int
}

// history is what the unit knows: the SDK's own.
type history interface {
	Add(outdoors.Message)
	AddVisit(*outdoors.Visit)
	Places() []*outdoors.Place
	Streams() []*outdoors.Stream
	Place(id string) (*outdoors.Place, error)
	Stream(id string) (*outdoors.Stream, error)
	Visit(id string) (*outdoors.Visit, error)
	Bounds(place, stream string) (first, newest time.Time, err error)
	Time(text, role, place, stream string) (time.Time, error)
	Holds(kind string) error
	Visits(ask bridge.VisitAsk) []*outdoors.Visit
	Events(ask bridge.EventAsk) []*outdoors.Event
	At(place string, t time.Time, kind, stream string) (*outdoors.Now, error)
	Now(place, kind, stream string) (*outdoors.Now, error)
	Alignment(place string) (*outdoors.Alignment, error)
	Counts(ask bridge.VisitAsk, start, end *time.Time, bucket string) (*outdoors.Counts, error)
}

// entry is a message of the log.
type entry struct {
	id   int64
	at   time.Time
	kind string
	data map[string]any
}

// frame is a frame of a stream.
type frame struct {
	ms  int64
	g   int64
	raw map[string]any
}

// faults are what goes wrong with the next requests of an operation.
type faults struct {
	replies []func() (*http.Response, error)
	breaks  []ending
	extra   []injected
}

// ending ends a stream after so many events, with a last event, or (without one) with an error.
type ending struct {
	after int
	last  []byte
}

// injected is a text that a stream sends after so many events.
type injected struct {
	after int
	text  []byte
}

// FakeUnit is a unit inside your process. It may be used from several goroutines.
type FakeUnit struct {
	// Time has the waits of the code under test.
	Time *FakeTime

	mu       sync.Mutex
	header   *outdoors.RecordingHeader
	boot     string
	chunk    int
	history  history
	log      []entry
	lastID   int64
	low      int64
	nows     []map[string]any
	future   []outdoors.Message
	frames   map[string][]frame
	head     map[string]int // how many frames of each stream are there
	paths    map[string][]map[string]any
	faults   map[string]*faults
	requests []Seen
	open     int
	onIdle   func() error
}

// New makes a fake unit.
func New(o *Options) *FakeUnit {
	if o == nil {
		o = &Options{}
	}
	f := &FakeUnit{Time: &FakeTime{}, boot: "fake-boot-1", chunk: o.Chunk, frames: map[string][]frame{},
		head: map[string]int{}, paths: map[string][]map[string]any{}, faults: map[string]*faults{}}
	if o.Recording != nil {
		f.header, f.future = o.Recording.Header, slices.Clone(o.Recording.Messages)
	}
	if f.header == nil {
		f.header = defaultHeader()
	}
	f.boot = outdoors.Or(f.header.Boot, f.boot)
	f.history = newHistory(f.header)
	for stream, frames := range o.Frames {
		for _, sent := range frames {
			f.frames[stream] = append(f.frames[stream], readFrame(sent))
		}
		f.head[stream] = min(outdoors.Or(o.StoredFrames, len(frames)), len(frames))
	}
	for visit, points := range o.Paths {
		for _, p := range points {
			f.paths[visit] = append(f.paths[visit], plain(p))
		}
	}
	for range min(outdoors.Or(o.Stored, len(f.future)), len(f.future)) {
		f.advance()
	}
	return f
}

// Open makes a fake unit from a recording in a file.
func Open(path string, o *Options) (*FakeUnit, error) {
	recording, err := outdoors.ReadRecording(context.Background(), path, nil)
	if err != nil {
		return nil, err
	}
	with := Options{}
	if o != nil {
		with = *o
	}
	with.Recording = recording
	return New(&with), nil
}

// UseFake makes every Yard, OutdoorsClient and Replay that is made without a transport from now on use the fake: for code
// that makes its own. What it gives ends that:
//
//	defer outdoorstest.UseFake(fake)()
func UseFake(fake *FakeUnit) (end func()) {
	before := defaults.Use(&defaults.Set{Transport: fake, Sleep: fake.Time.Sleep, Seed: 1})
	return func() { defaults.Use(before) }
}

// Options are options for a Yard or an OutdoorsClient that reach the fake, and whose waits take no time.
func (f *FakeUnit) Options() *outdoors.Options {
	return &outdoors.Options{Transport: f, Sleep: f.Time.Sleep, Seed: 1}
}

// newHistory is what is known when nothing has happened yet.
func newHistory(header *outdoors.RecordingHeader) history {
	return bridge.NewHistory(header, false).(history)
}

// plain is a value as JSON has it.
func plain(v map[string]any) map[string]any {
	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(encode(v)))
	dec.UseNumber()
	must(dec.Decode(&out))
	return out
}

// encode writes a value as JSON on one line.
func encode(v any) []byte {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	must(enc.Encode(v))
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// must panics: what a test gave the fake cannot be used.
func must(err error) {
	if err != nil {
		panic(fmt.Errorf("outdoorstest: %w", err))
	}
}

// read reads a model from what a test gave.
func read[T any](sent map[string]any) *T {
	out := new(T)
	must(json.Unmarshal(encode(sent), out))
	return out
}

func readFrame(sent map[string]any) frame {
	f := read[outdoors.Frame](sent)
	return frame{f.Time.UnixMilli(), f.G, f.Raw}
}

// defaultHeader has one place with two cameras, one zone and one gate.
func defaultHeader() *outdoors.RecordingHeader {
	var streams []any
	for _, s := range [][2]string{{"cam-a", "Gatehouse"}, {"cam-b", "Scale house"}} {
		streams = append(streams, map[string]any{"id": s[0], "name": s[1], "place": "weighbridge", "kind": "camera",
			"state": "live", "fps": 5.0, "clock": map[string]any{"source": "received", "verified": true},
			"calibrated": true, "picture": true, "model": "fake-model"})
	}
	place := map[string]any{
		"id": "weighbridge", "name": "Weighbridge", "units": "m", "streams": []any{"cam-a", "cam-b"}, "live": true,
		"zones": []any{map[string]any{"id": "scale", "name": "Scale",
			"polygon": [][]float64{{4, -1.5}, {19, -1.5}, {19, 1.5}, {4, 1.5}}}},
		"gates":     []any{map[string]any{"id": "barrier", "name": "Barrier", "line": [][]float64{{20, -3}, {20, 3}}}},
		"cameras":   []any{},
		"alignment": map[string]any{"state": "aligned", "text": "2 cameras agree within 0.6 m."},
	}
	return read[outdoors.RecordingHeader](map[string]any{"schema": outdoors.Schema,
		"unit": map[string]any{"id": "yard-unit", "name": "Yard unit"}, "places": []any{place}, "streams": streams})
}

// ---- what the unit comes to know ------------------------------------------------------------------------------------

// Boot is the unit's present boot.
func (f *FakeUnit) Boot() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.boot
}

// Advance makes the next of the recording's messages come; false when there is none left.
func (f *FakeUnit) Advance() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.advance()
}

func (f *FakeUnit) advance() bool {
	if len(f.future) == 0 {
		return false
	}
	m := f.future[0]
	f.future = f.future[1:]
	f.publish(m.Kind(), m.Data(), m.Time())
	return true
}

// Publish makes a message come: into the log, and to the live streams. It gives the message's number in the log; 0 when
// its kind is not kept there. It panics when data is not what the kind needs.
func (f *FakeUnit) Publish(kind string, data map[string]any) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.publish(kind, plain(data), nil)
}

// PublishAt is Publish for a message that the log has another time for than the unit's newest one.
func (f *FakeUnit) PublishAt(at time.Time, kind string, data map[string]any) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.publish(kind, plain(data), &at)
}

// loggedKinds are the kinds the log keeps.
var loggedKinds = []string{"visit", "event", "alignment", "stream"}

func (f *FakeUnit) publish(kind string, data map[string]any, at *time.Time) int64 {
	m, err := bridge.ReadMessage(kind, data)
	must(err)
	f.history.Add(m.(outdoors.Message))
	if kind == "now" {
		f.nows = append(f.nows, data)
	}
	if !slices.Contains(loggedKinds, kind) {
		return 0
	}
	f.lastID++
	f.log = append(f.log, entry{f.lastID, outdoors.Or(at, f.newest()), kind, data})
	return f.lastID
}

// CloseVisit makes a visit close (a visit message in the log).
func (f *FakeUnit) CloseVisit(visit map[string]any) int64 {
	return f.Publish("visit", map[string]any{"change": "closed", "visit": visit})
}

// AddVisit adds a visit that the unit has in its history, but not in its log, as it has those of imported days.
func (f *FakeUnit) AddVisit(visit map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.history.AddVisit(read[outdoors.Visit](visit))
}

// AddFrame makes a frame come, as the API sends it.
func (f *FakeUnit) AddFrame(stream string, sent map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frames[stream] = slices.Insert(f.frames[stream], f.head[stream], readFrame(sent))
	f.head[stream]++
}

// ---- what goes wrong ------------------------------------------------------------------------------------------------

func (f *FakeUnit) fault(operation string) *faults {
	if operation == "" {
		operation = "live"
	}
	if _, ok := operations[operation]; !ok {
		panic(fmt.Sprintf("outdoorstest: no operation %q", operation))
	}
	known := f.faults[operation]
	if known == nil {
		known = &faults{}
		f.faults[operation] = known
	}
	return known
}

// several repeats something (0 is once).
func several(times int, do func()) {
	for range max(1, times) {
		do()
	}
}

// Failure says how a request is refused. What is left out is: HTTP 503 not_ready, "the unit is starting", once.
type Failure struct {
	Status  int
	Code    string
	Message string
	// RetryMS is how long the unit asks to wait.
	RetryMS *int64
	// Times is how many requests are refused (0 is one).
	Times int
}

// Fail refuses the next requests of an operation.
func (f *FakeUnit) Fail(operation string, how Failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := &outdoors.Error{
		Status:  cmp.Or(how.Status, http.StatusServiceUnavailable),
		Code:    outdoors.ErrorCode(cmp.Or(how.Code, "not_ready")),
		Message: cmp.Or(how.Message, "the unit is starting"),
		RetryMS: how.RetryMS,
	}
	known := f.fault(operation)
	several(how.Times, func() {
		known.replies = append(known.replies, func() (*http.Response, error) { return refusal(e), nil })
	})
}

// Reply gives the next request of an operation this reply.
func (f *FakeUnit) Reply(operation string, reply *http.Response) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := f.fault(operation)
	known.replies = append(known.replies, func() (*http.Response, error) { return reply, nil })
}

// JSONReply is a reply with a JSON body.
func JSONReply(status int, v any) *http.Response {
	return response(status, http.Header{"Content-Type": {"application/json"}}, io.NopCloser(bytes.NewReader(encode(v))))
}

// response is a reply.
func response(status int, header http.Header, body io.ReadCloser) *http.Response {
	return &http.Response{Status: strconv.Itoa(status) + " " + http.StatusText(status), StatusCode: status,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: header, Body: body, ContentLength: -1}
}

// Disconnect lets the next requests of an operation find no unit (0 times is once).
func (f *FakeUnit) Disconnect(operation string, times int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := f.fault(operation)
	several(times, func() {
		known.replies = append(known.replies, func() (*http.Response, error) { return nil, errRefused })
	})
}

// BreakAfter breaks the next streams of an operation ("" is live) after so many events (0 times is once).
func (f *FakeUnit) BreakAfter(events int, operation string, times int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := f.fault(operation)
	several(times, func() { known.breaks = append(known.breaks, ending{events, nil}) })
}

// ByeAfter makes the unit end the next streams of an operation ("" is live) after so many events, with a reason ("" is
// max_s; 0 times is once).
func (f *FakeUnit) ByeAfter(events int, operation, reason string, times int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := f.fault(operation)
	last := sse("bye", map[string]any{"reason": cmp.Or(reason, "max_s")}, 0)
	several(times, func() { known.breaks = append(known.breaks, ending{events, last}) })
}

// Inject makes the next stream of an operation ("" is live) send a text (in the format of event streams) after so many
// events.
func (f *FakeUnit) Inject(text string, after int, operation string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := f.fault(operation)
	known.extra = append(known.extra, injected{after, []byte(text)})
}

// Forget makes the log lose its oldest messages.
func (f *FakeUnit) Forget(messages int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.log[:min(messages, len(f.log))] {
		f.low = max(f.low, e.id)
	}
	f.log = slices.Delete(f.log, 0, min(messages, len(f.log)))
}

// Restart makes the unit start anew, with another boot. When it was wiped, it has also lost its log and its history, and
// numbers start over.
func (f *FakeUnit) Restart(wiped bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at := strings.LastIndexByte(f.boot, '-')
	if n, err := strconv.ParseUint(f.boot[at+1:], 10, 31); err == nil && at > 0 {
		f.boot = f.boot[:at+1] + strconv.FormatUint(n+1, 10)
	} else {
		f.boot += "-2"
	}
	if wiped {
		f.log, f.lastID, f.low = nil, 0, 0
		f.history = newHistory(f.header)
	}
}

// ---- what came ------------------------------------------------------------------------------------------------------

// Requests are all requests that came.
func (f *FakeUnit) Requests() []Seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// OpenStreams is how many live streams are open now.
func (f *FakeUnit) OpenStreams() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open
}

// OnIdle is called when a live stream has nothing left to send; it may make something happen. An error of it breaks the
// stream.
func (f *FakeUnit) OnIdle(call func() error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onIdle = call
}

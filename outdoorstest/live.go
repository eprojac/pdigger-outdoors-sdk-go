package outdoorstest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"slices"
	"strconv"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

var errBroke = errors.New("the connection broke")

// sse is an event of an event stream (id 0 is none).
func sse(event string, data map[string]any, id int64) []byte {
	out := ""
	if id != 0 {
		out = "id: " + strconv.FormatInt(id, 10) + "\n"
	}
	return []byte(out + "event: " + event + "\ndata: " + string(encode(data)) + "\n\n")
}

// body is a body that is made as it is read.
type body struct {
	ctx   context.Context
	next  func() ([]byte, error, bool)
	stop  func()
	chunk int
	rest  []byte
	err   error
}

func newBody(parts iter.Seq2[[]byte, error], chunk int) *body {
	next, stop := iter.Pull2(parts)
	return &body{next: next, stop: stop, chunk: chunk}
}

// Read gives the next piece.
func (b *body) Read(p []byte) (int, error) {
	if len(b.rest) == 0 && b.err == nil {
		b.err = b.ctx.Err()
	}
	for len(b.rest) == 0 && b.err == nil {
		var more bool
		if b.rest, b.err, more = b.next(); !more {
			b.err = io.EOF
		}
	}
	if len(b.rest) == 0 {
		return 0, b.err
	}
	size := len(b.rest)
	if b.chunk > 0 {
		size = min(size, b.chunk)
	}
	n := copy(p, b.rest[:size])
	b.rest = b.rest[n:]
	return n, nil
}

// Close ends the stream.
func (b *body) Close() error {
	b.stop()
	b.rest, b.err = nil, http.ErrBodyReadAfterClose
	return nil
}

// eventStream is the reply of a stream.
func (f *FakeUnit) eventStream(operation string, events iter.Seq2[[]byte, error]) (*http.Response, error) {
	var stop *ending
	var extra []injected
	if known := f.faults[operation]; known != nil {
		if len(known.breaks) > 0 {
			stop = &known.breaks[0]
			known.breaks = known.breaks[1:]
		}
		extra, known.extra = known.extra, nil
	}
	parts := func(yield func([]byte, error) bool) { f.streamBody(events, stop, extra, yield) }
	return response(http.StatusOK, http.Header{"Content-Type": {"text/event-stream"}}, newBody(parts, f.chunk)), nil
}

func (f *FakeUnit) streamBody(events iter.Seq2[[]byte, error], stop *ending, extra []injected,
	yield func([]byte, error) bool) {
	f.count(1)
	defer f.count(-1)
	next, end := iter.Pull2(events)
	defer end()
	if !yield([]byte("retry: 3000\n\n"), nil) {
		return
	}
	for sent := 0; ; sent++ {
		for _, more := range extra {
			if more.after == sent && !yield(more.text, nil) {
				return
			}
		}
		if stop != nil && sent >= stop.after {
			if stop.last == nil {
				yield(nil, errBroke)
			} else {
				yield(stop.last, nil)
			}
			return
		}
		event, err, _ := next()
		if !yield(event, err) || err != nil {
			return
		}
	}
}

// count counts the open streams.
func (f *FakeUnit) count(by int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open += by
}

// idle: nothing is left to send. What OnIdle was given may change that. The mutex is not held.
func (f *FakeUnit) idle(what string) error {
	f.mu.Lock()
	before, call := f.state(), f.onIdle
	f.mu.Unlock()
	if call != nil {
		if err := call(); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if before == f.state() {
		return fmt.Errorf("%s: %w", what, ErrExhausted)
	}
	return nil
}

// state changes when there is something new to send.
func (f *FakeUnit) state() [4]int64 {
	frames := 0
	for _, n := range f.head {
		frames += n
	}
	return [4]int64{f.lastID, int64(len(f.nows)), int64(frames), int64(len(f.future))}
}

// ---- frames ---------------------------------------------------------------------------------------------------------

func (f *FakeUnit) streamFrames(q query, args []string) (*http.Response, error) {
	s, err := f.history.Stream(args[0])
	if err != nil {
		return nil, err
	}
	layers, err := q.layers()
	if err != nil {
		return nil, err
	}
	if _, err := q.whole("max_s", 900, 3600); err != nil {
		return nil, err
	}
	return f.eventStream("streamFrames", func(yield func([]byte, error) bool) {
		f.frameEvents(s, layers, yield)
	})
}

func (f *FakeUnit) frameEvents(s *outdoors.Stream, layers []string, yield func([]byte, error) bool) {
	if !yield(sse("stream", s.Raw, 0), nil) {
		return
	}
	f.mu.Lock()
	at := f.head[s.ID]
	f.mu.Unlock()
	for {
		raw, ready := f.frameAt(s.ID, at)
		if ready {
			at++
			if !yield(sse("frame", withLayers(raw, layers), 0), nil) {
				return
			}
		} else if err := f.idle("the live frames of " + s.ID); err != nil {
			yield(nil, err)
			return
		}
	}
}

// frameAt is a frame of a stream; when it has not come yet, it comes now. ready is false when there is none.
func (f *FakeUnit) frameAt(stream string, at int) (raw map[string]any, ready bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	frames := f.frames[stream]
	if at >= len(frames) {
		return nil, false
	}
	f.head[stream] = max(f.head[stream], at+1)
	return frames[at].raw, true
}

// ---- messages -------------------------------------------------------------------------------------------------------

// wants says which messages a stream of the unit is asked for.
type wants func(kind string, data map[string]any) bool

// wantsOf is what a request asks for; at is the place of its stream.
func wantsOf(place, stream string, kinds []string, at *string) wants {
	inList := func(list any, key string) bool {
		items, _ := list.([]any)
		return slices.ContainsFunc(items, func(item any) bool {
			o, _ := item.(map[string]any)
			return o[key] == stream
		})
	}
	return func(kind string, data map[string]any) bool {
		about := data
		if kind == "visit" {
			about, _ = data["visit"].(map[string]any)
		}
		if !slices.Contains(kinds, kind) || place != "" && about["place"] != place {
			return false
		}
		if stream == "" {
			return true
		}
		switch kind {
		case "visit":
			return inList(about["cameras"], "stream")
		case "alignment":
			return inList(data["streams"], "stream")
		case "now":
			return at != nil && data["place"] == *at
		case "stream":
			return data["id"] == stream
		}
		return data["stream"] == stream
	}
}

func (f *FakeUnit) live(q query, _ []string) (*http.Response, error) {
	place, stream, err := f.about(q)
	if err != nil {
		return nil, err
	}
	kinds, err := q.list("kinds", messageKinds...)
	if err != nil {
		return nil, err
	}
	if _, err := q.whole("max_s", 900, 3600); err != nil {
		return nil, err
	}
	since, err := f.time(q, "since", place, stream)
	if err != nil {
		return nil, err
	}
	var last *int64
	if text, ok := q["Last-Event-ID"]; ok {
		n, _ := strconv.ParseInt(text, 10, 64)
		if last = &n; !idPattern.MatchString(text) {
			return nil, bad("Last-Event-ID", "Last-Event-ID is the id of a message of this stream")
		}
	}
	wanted := wantsOf(place, stream, kinds, f.placeOf(stream))
	return f.eventStream("live", func(yield func([]byte, error) bool) { f.liveEvents(wanted, since, last, yield) })
}

func (f *FakeUnit) liveEvents(wanted wants, since *time.Time, last *int64, yield func([]byte, error) bool) {
	f.mu.Lock()
	first, cursor, head := f.welcome(wanted, since, last)
	nows := len(f.nows)
	f.mu.Unlock()
	for _, event := range first {
		if !yield(event, nil) {
			return
		}
	}
	for {
		f.mu.Lock()
		var ready []entry
		for _, e := range f.log {
			if e.id > cursor {
				ready = append(ready, e)
			}
		}
		f.mu.Unlock()
		for _, e := range ready {
			cursor = e.id
			fresh := since == nil || last != nil || e.id > head || !e.at.Before(*since)
			if fresh && wanted(e.kind, e.data) && !yield(sse(e.kind, e.data, e.id), nil) {
				return
			}
		}
		f.mu.Lock()
		pictures := slices.Clone(f.nows[nows:])
		f.mu.Unlock()
		for _, data := range pictures {
			nows++
			if wanted("now", data) && !yield(sse("now", data, 0), nil) {
				return
			}
		}
		f.mu.Lock()
		more := len(ready) > 0 || nows < len(f.nows) || f.advance()
		f.mu.Unlock()
		if more {
			continue
		}
		if err := f.idle("the live stream"); err != nil {
			yield(nil, err)
			return
		}
	}
}

// welcome is what a connection begins with, after which message of the log it goes on, and the log's newest number.
func (f *FakeUnit) welcome(wanted wants, since *time.Time, last *int64) (first [][]byte, cursor, head int64) {
	head = f.lastID
	cursor = head
	hello := map[string]any{"boot": f.boot, "id": head, "time": isoTime(f.newest()), "replayed_from": nil}
	if last != nil || since != nil {
		hello["replayed_from"] = isoTime(outdoors.Or(since, f.newest()))
	}
	first = append(first, sse("hello", hello, 0))
	gap := func(missed any) { first = append(first, sse("gap", map[string]any{"missed": missed}, 0)) }
	switch {
	case last != nil && *last > head:
		gap(nil)
	case last != nil:
		if *last < f.low {
			gap(f.low - *last)
		}
		cursor = max(*last, f.low)
	case since != nil:
		if f.low > 0 && (len(f.log) == 0 || f.log[0].at.After(*since)) {
			gap(nil)
		}
		for _, e := range f.log {
			if !e.at.Before(*since) {
				cursor = e.id - 1
				break
			}
		}
	}
	for _, p := range f.history.Places() {
		if now := f.now(p.ID, ""); now["time"] != nil && wanted("now", now) {
			first = append(first, sse("now", now, 0))
		}
	}
	return first, cursor, head
}

// ---- recordings -----------------------------------------------------------------------------------------------------

func (f *FakeUnit) exportLog(q query, _ []string) (*http.Response, error) {
	place, err := f.placeParam(q)
	if err != nil {
		return nil, err
	}
	kinds, err := q.list("kinds", loggedKinds...)
	if err != nil {
		return nil, err
	}
	lo, hi, err := f.interval(q, place, "")
	if err != nil {
		return nil, err
	}
	header := map[string]any{"schema": outdoors.Schema, "unit": f.unit(), "boot": f.boot, "time": isoTime(f.newest()),
		"place": nil, "from": nil, "to": nil, "kinds": kinds}
	if place != "" {
		header["place"] = place
	}
	if lo != nil {
		header["from"] = isoTime(*lo)
	}
	if hi != nil {
		header["to"] = isoTime(*hi)
	}
	lines := []map[string]any{header}
	wanted := wantsOf(place, "", kinds, nil)
	for _, e := range f.log {
		if wanted(e.kind, e.data) && between(e.at, lo, hi) {
			lines = append(lines, map[string]any{"id": e.id, "time": isoTime(e.at), "kind": e.kind, "data": e.data})
		}
	}
	parts := func(yield func([]byte, error) bool) {
		for _, line := range lines {
			if !yield(append(encode(line), '\n'), nil) {
				return
			}
		}
	}
	return response(http.StatusOK, http.Header{"Content-Type": {"application/x-ndjson"}}, newBody(parts, f.chunk)), nil
}

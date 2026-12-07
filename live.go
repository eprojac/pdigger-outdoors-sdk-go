package pdiggeroutdoors

import (
	"bufio"
	"bytes"
	"container/list"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// refill: after a gap, the history is read from this long before the newest data seen.
	refill = 600_000 // ms
	// closes: a visit closes at most this long after it was last seen.
	closes = 60_000 // ms
	// remembered is how many visits are remembered, so that none comes twice.
	remembered = 100_000
	// backInTime: a live frame this much older than the last one starts a new timeline (the camera's clock was set back).
	backInTime = 60 * time.Second
	// mostEveryS is the most seconds between frames that can be asked for: a day.
	mostEveryS = 86400
)

// ---- lists ----------------------------------------------------------------------------------------------------------

// pages gives every item of a list, page by page (at most limit, when there is one); used: the cursors already used for
// it.
func pages[T any](ctx context.Context, l *link, c call, read func(any) (*T, error), limit *int,
	emit func(*T) error, used ...string) error {
	left := Or(limit, pageSize)
	known := map[string]bool{}
	for _, cursor := range used {
		known[cursor] = true
	}
	for {
		page, err := getPage(ctx, l, c.with("limit", strconv.Itoa(min(pageSize, left))), read)
		if err != nil {
			return err
		}
		items := page.Items
		if limit != nil {
			items = items[:min(left, len(items))]
			left -= len(page.Items)
		}
		for _, item := range items {
			if err := emit(item); err != nil {
				return err
			}
		}
		if page.Next == nil || left <= 0 {
			return nil
		}
		if known[*page.Next] {
			return decodeError("%s: the unit gives the same page again", c.op)
		}
		known[*page.Next] = true
		c = c.with("cursor", *page.Next)
	}
}

// collect gives every item of a list (at most limit, when there is one); used: the cursors already used for it.
func collect[T any](ctx context.Context, l *link, c call, read func(any) (*T, error), limit *int,
	used ...string) ([]*T, error) {
	var out []*T
	err := pages(ctx, l, c, read, limit, func(item *T) error {
		out = append(out, item)
		return nil
	}, used...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// wholeList gives every item of a list, and the stretch of time it is of.
func wholeList[T any](ctx context.Context, l *link, c call, read func(any) (*T, error)) (*Page[T], error) {
	first, err := getPage(ctx, l, c.with("limit", strconv.Itoa(pageSize)), read)
	if err != nil || first.Next == nil {
		return first, err
	}
	more, err := collect(ctx, l, c.with("cursor", *first.Next), read, nil, *first.Next)
	if err != nil {
		return nil, err
	}
	first.Items = append(first.Items, more...)
	return first, nil
}

// passable says whether an error is the unit's or the connection's, and not the end of the call itself: what only looks
// nicer can do without.
func passable(err error) bool {
	e := AsError(err)
	return e != nil && !e.ended
}

// readNames gives what zones and gates are called. Reports only look nicer with it, so a unit that cannot tell is no
// error: there are no names then (nil).
func (l *link) readNames(ctx context.Context) (*Names, error) {
	places, err := getPlaces(ctx, l)
	var streams Results[*Stream]
	if err == nil {
		streams, err = getStreams(ctx, l, "", "")
	}
	if err == nil {
		return NamesOf(places, streams), nil
	}
	if passable(err) {
		l.log.Debug("no names", "error", err)
		return nil, nil
	}
	return nil, err
}

// namesOnce gives the names, read once (and again while the unit does not say).
func (l *link) namesOnce(ctx context.Context) (*Names, error) {
	if names := l.names.Load(); names != nil {
		return names, nil
	}
	names, err := l.readNames(ctx)
	if names != nil {
		l.names.Store(names)
	}
	return names, err
}

// ---- event streams --------------------------------------------------------------------------------------------------

// streamAsk is a stream that is read, and what is done with its events.
type streamAsk struct {
	// call is made anew for every connection.
	call func() (call, error)
	// quiet are the events that every connection has.
	quiet []string
	// resume: the stream is opened again whenever it ends, at most maxReconnects times in a row that bring nothing.
	resume        bool
	maxReconnects *int
	// connected is told of every connection, before its events. An error of it, or of event, counts as an error of the
	// stream.
	connected func() error
	event     func(sseEvent) error
}

// events reads a stream: the first connection must work, then it is opened again when it ends, unless the unit asks
// to wait over maxWaitS. Waits grow with each connection in a row with no comment line and no event but quiet ones.
func (l *link) events(ctx context.Context, s streamAsk) error {
	first, failed := true, 0
	for {
		op, err := l.connection(ctx, s, &first, &failed)
		e := AsError(err)
		if err != nil && (e == nil || first || !s.resume || !e.IsRetryable() || askedWait(e) > maxWaitS) {
			return err
		}
		if !s.resume {
			return nil
		}
		if s.maxReconnects != nil && failed >= *s.maxReconnects {
			why := "the unit ends every connection at once"
			if err != nil {
				why = err.Error()
			}
			gaveUp := failure(CodeStreamClosed, "gave up after %d reconnects: %s", failed, why)
			gaveUp.Err = err
			return gaveUp
		}
		wait := l.delay(failed, e)
		failed++
		if err != nil {
			l.log.Warn("the stream broke; connecting again", "error", err, "wait_s", wait)
		}
		if err := l.wait(ctx, op, wait); err != nil {
			return err
		}
	}
}

// connection reads one connection of a stream to its end. first is false once it worked; failed becomes 0 when it brings
// a sign of life.
func (l *link) connection(ctx context.Context, s streamAsk, first *bool, failed *int) (op string, err error) {
	c, err := s.call()
	if err != nil {
		return c.op, err
	}
	retries := 0
	if *first {
		retries = l.retries
	}
	x, err := l.connect(ctx, c, retries)
	if err != nil {
		return c.op, err
	}
	defer x.end()
	*first = false
	if s.connected != nil {
		if err := s.connected(); err != nil {
			return c.op, err
		}
	}
	parser := newSSE()
	return c.op, pieces(x, func(piece []byte) (bool, error) {
		events, err := parser.feed(piece)
		if err != nil {
			return false, err
		}
		done := false
		for _, e := range events {
			if !slices.Contains(s.quiet, e.name) {
				*failed = 0
			}
			if err := s.event(e); err != nil {
				return false, err
			}
			done = done || e.name == "bye"
		}
		if parser.comments > 0 {
			*failed = 0
		}
		return done, nil
	})
}

// pieces reads a body piece by piece, to its end or until handle is done.
func pieces(x io.Reader, handle func(piece []byte) (done bool, err error)) error {
	buffer := make([]byte, 1<<16)
	for {
		n, err := x.Read(buffer)
		if n > 0 {
			if done, err := handle(buffer[:n]); done || err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// readEvent is the message of an event; nil (and a line in the log) when it does not decode.
func (l *link) readEvent(e sseEvent, names *Names) Message {
	data, err := parseJSON(e.data)
	if err == nil {
		var m Message
		if m, err = readMessage(e.name, data, e.number(), nil, names); err == nil {
			return m
		}
	}
	l.log.Warn("a message was skipped", "kind", e.name, "error", err)
	return nil
}

// number is the log's number of an event of a kind that is in the log.
func (e sseEvent) number() *int64 {
	if e.id == nil || !loggedKinds[e.name] {
		return nil
	}
	id := *e.id
	if id == "" || len(id) > 18 || strings.Trim(id, "0123456789") != "" {
		return nil
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	return &n
}

// readFrame is the frame of an event; nil when it is of another kind, or (with a line in the log) does not decode.
func (l *link) readFrame(e sseEvent) *Frame {
	if e.name != "frame" {
		return nil
	}
	data, err := parseJSON(e.data)
	if err == nil {
		var f *Frame
		if f, err = readFrame(data); err == nil {
			return f
		}
	}
	l.log.Warn("a frame was skipped", "error", err)
	return nil
}

// recent remembers the newest so many keys.
type recent[V any] struct {
	of    map[string]*list.Element
	order *list.List
}

type kept[V any] struct {
	key   string
	value V
}

func (r *recent[V]) clear() { r.of, r.order = nil, nil }

func (r *recent[V]) get(key string) (v V, ok bool) {
	e, ok := r.of[key]
	if ok {
		v = e.Value.(kept[V]).value
	}
	return v, ok
}

// set remembers a key as the newest.
func (r *recent[V]) set(key string, value V, most int) {
	if r.of == nil {
		r.of, r.order = map[string]*list.Element{}, list.New()
	}
	if e, ok := r.of[key]; ok {
		r.order.Remove(e)
	}
	r.of[key] = r.order.PushBack(kept[V]{key, value})
	if r.order.Len() > most {
		delete(r.of, r.order.Remove(r.order.Front()).(kept[V]).key)
	}
}

// logCursor is where a reader of the log is, and what it has seen: nothing is handed on twice. last is the newest message
// handed on, top the highest number the unit told.
type logCursor struct {
	last        *int64
	top         *int64
	replayScope string
	seen        recent[version]
}

// hello: a connection was made. Without stored messages to replay, what comes is newer than the newest then. A log below
// the highest number told is another log, whose numbers start over.
func (c *logCursor) hello(m *HelloMessage, replaying bool) {
	// A new hello describes this connection's replay window. An older unit omits it.
	c.replayScope, _ = m.data["replay_scope"].(string)
	if m.NewestID == nil {
		return
	}
	newest := *m.NewestID
	if c.top != nil && newest < *c.top {
		c.seen.clear()
		if c.last != nil && newest < *c.last {
			c.last = Ptr(newest)
		}
	}
	if c.last == nil && !replaying {
		c.last = Ptr(newest)
	}
	c.top = Ptr(newest)
}

// isNew says whether a message was not handed on before.
func (c *logCursor) isNew(m Message) bool {
	if id := m.ID(); id != nil {
		if c.last != nil && *id <= *c.last {
			return false
		}
		c.last = Ptr(*id)
		if c.top == nil || *id > *c.top {
			c.top = Ptr(*id)
		}
	}
	v, ok := m.(*VisitMessage)
	return !ok || c.isNewer(v.Visit)
}

// isNewer says whether this is another, later version of a visit than the last one (a unit that sends no rev always
// sends later ones).
func (c *logCursor) isNewer(v *Visit) bool {
	if v.Rev == nil {
		return true
	}
	known, ok := c.seen.get(v.ID)
	if !ok {
		known = noVersion
	}
	if versionOf(v).compare(known) <= 0 {
		return false
	}
	c.seen.set(v.ID, versionOf(v), remembered)
	return true
}

// liveCall is the call of a live stream. last takes the place of since.
func liveCall(place, stream string, kinds []string, since When, maxS *int, last *int64) (call, error) {
	p := ask().text("place", place).text("stream", stream).list("kinds", kinds).time("since", since).whole("max_s", maxS)
	c := p.call("live", "/live")
	c.accept, c.last = acceptEvents, last
	return c, p.err
}

var quietMessages = []string{"hello", "bye"}

// allMessages gives every message, hello and bye of every connection too, each once.
func (l *link) allMessages(ctx context.Context, q LiveOptions, names *Names, emit func(Message) error) error {
	cursor := logCursor{last: q.LastID, top: q.LastID}
	return l.events(ctx, streamAsk{
		call: func() (call, error) {
			since := q.Since
			if cursor.last != nil || cursor.replayScope != "" {
				since = ""
			}
			c, err := liveCall(q.Place, q.Stream, q.Kinds, since, nil, cursor.last)
			if cursor.replayScope != "" {
				c = c.with("replay_scope", cursor.replayScope)
			}
			return c, err
		},
		quiet:         quietMessages,
		resume:        !q.NoResume,
		maxReconnects: q.MaxReconnects,
		event: func(e sseEvent) error {
			m := l.readEvent(e, names)
			if m == nil {
				return nil
			}
			if hello, ok := m.(*HelloMessage); ok {
				cursor.hello(hello, q.Since != "")
			} else if !cursor.isNew(m) {
				return nil
			}
			return emit(m)
		},
	})
}

// live gives the messages of the live stream: visit, event, alignment, stream, now, gap, and kinds not known.
func (l *link) live(ctx context.Context, q LiveOptions, emit func(Message) error) error {
	if _, err := q.Since.param("since"); err != nil {
		return err
	}
	names, err := l.readNames(ctx)
	if err != nil {
		return err
	}
	return l.allMessages(ctx, q, names, func(m Message) error {
		switch m.(type) {
		case *HelloMessage, *ByeMessage:
			return nil
		}
		return emit(m)
	})
}

// watch gives the newest picture of a place, again and again.
func (l *link) watch(ctx context.Context, place, kind, stream string, emit func(*Now) error) error {
	names, err := l.readNames(ctx)
	if err != nil {
		return err
	}
	return l.allMessages(ctx, LiveOptions{Place: place, Kinds: []string{"now"}}, names, func(m Message) error {
		if m, ok := m.(*NowMessage); ok {
			return emit(narrowed(m.Now, kind, stream))
		}
		return nil
	})
}

// ---- history, then live ---------------------------------------------------------------------------------------------

// followAsk says which visits are followed.
type followAsk struct {
	place, stream, kind, zone string
	since                     When
	maxReconnects             *int
}

// wants says whether a closed visit is one of them.
func (q *followAsk) wants(v *Visit) bool {
	return v.State == "closed" &&
		asked(q.kind, v.Kind) &&
		(v.Place == nil || asked(q.place, v.Place)) &&
		(q.stream == "" || len(v.Cameras) == 0 || slices.Contains(visitCameras(v), q.stream)) &&
		(q.zone == "" || inZone(v, q.zone))
}

// follower reports every closed visit once.
type follower struct {
	l      *link
	ask    followAsk
	emit   func(*VisitReport) error
	names  *Names
	boot   *string
	logID  int64
	newest *time.Time
	// begin: what ended before this is not followed.
	begin *time.Time
	seen  recent[bool]
}

func (f *follower) report(v *Visit) error {
	if t := lastSeen(v); f.newest == nil || t.After(*f.newest) {
		f.newest = &t
	}
	if _, seen := f.seen.get(v.ID); seen || !f.ask.wants(v) {
		return nil
	}
	f.seen.set(v.ID, true, remembered)
	return f.emit(&VisitReport{v, f.names})
}

// history reports the stored visits that closed since then, in the order they ended.
func (f *follower) history(ctx context.Context, since *string) error {
	q := visitQuery{place: f.ask.place, stream: f.ask.stream, kind: f.ask.kind, state: "closed", zone: f.ask.zone,
		from: since, order: "asc"}
	page, err := wholeList(ctx, f.l, q.call(), readVisit)
	if err != nil {
		return err
	}
	if f.begin == nil {
		f.begin = page.Start
	}
	for _, v := range sorted(page.Items, func(*Visit) bool { return true }, ended) {
		if err := f.report(v); err != nil {
			return err
		}
	}
	return nil
}

// hello: a connection was made. The names are read again when the unit has started anew; a log that starts over tells of
// other visits under the same ids.
func (f *follower) hello(ctx context.Context, m *HelloMessage) error {
	if m.NewestID != nil {
		if *m.NewestID < f.logID {
			f.seen.clear()
		}
		f.logID = *m.NewestID
	}
	if f.names == nil || f.boot == nil || m.Boot == nil || *f.boot != *m.Boot {
		f.boot = m.Boot
		names, err := f.l.readNames(ctx)
		if err != nil {
			return err
		}
		f.names = names
	}
	if f.newest == nil {
		f.newest = m.UnitTime
	}
	if f.begin == nil && f.ask.since == "" && m.UnitTime != nil {
		f.begin = Ptr(shifted(*m.UnitTime, -closes))
	}
	return nil
}

func (f *follower) message(ctx context.Context, m Message) error {
	if id := m.ID(); id != nil {
		f.logID = max(f.logID, *id)
	}
	switch m := m.(type) {
	case *HelloMessage:
		return f.hello(ctx, m)
	case *VisitMessage:
		return f.report(m.Visit)
	case *GapMessage:
		if f.newest != nil { // the log no longer holds what came: the history does
			since := shifted(*f.newest, -refill)
			if f.begin != nil && f.begin.After(since) {
				since = *f.begin
			}
			return f.history(ctx, Ptr(iso(since)))
		}
	}
	return nil
}

// follow gives a report of every visit as it closes; with since the stored ones first, none missing and none twice. The
// log's newest number is noted before the history is read, and the live stream goes on from that number: what closes
// while the history is read comes in both, and is reported once.
func (l *link) follow(ctx context.Context, q followAsk, emit func(*VisitReport) error) error {
	f := &follower{l: l, ask: q, emit: emit}
	ask := LiveOptions{Place: q.place, Stream: q.stream, Kinds: []string{"visit"}, Since: q.since,
		MaxReconnects: q.maxReconnects}
	since, err := timeParam(some(q.since), "since")
	if err != nil {
		return err
	}
	if since != nil {
		c, _ := liveCall(ask.Place, ask.Stream, ask.Kinds, "", nil, nil)
		hello, err := l.firstHello(ctx, c)
		if err != nil {
			return err
		}
		if hello == nil {
			f.names, err = l.readNames(ctx)
		} else {
			err = f.hello(ctx, hello)
			ask.LastID = hello.NewestID
			f.newest = nil
		}
		if err != nil {
			return err
		}
		if err := f.history(ctx, since); err != nil {
			return err
		}
	}
	return l.allMessages(ctx, ask, nil, func(m Message) error { return f.message(ctx, m) })
}

// firstHello is the first message of a connection, which is closed again; nil when it is another one, or none comes.
func (l *link) firstHello(ctx context.Context, c call) (*HelloMessage, error) {
	x, err := l.connect(ctx, c, l.retries)
	if err != nil {
		return nil, err
	}
	defer x.end()
	parser := newSSE()
	var hello *HelloMessage
	err = pieces(x, func(piece []byte) (bool, error) {
		events, err := parser.feed(piece)
		if err != nil || len(events) == 0 {
			return false, err
		}
		hello, _ = l.readEvent(events[0], nil).(*HelloMessage)
		return true, nil
	})
	if err != nil && !passable(err) {
		return nil, err
	}
	return hello, nil
}

// ---- frames ---------------------------------------------------------------------------------------------------------

// framesAsk is what a stream's frames are asked for.
type framesAsk struct {
	stream        string
	layers        []string
	every         *float64
	since         string // as the API reads it, or none
	noResume      bool
	maxReconnects *int
}

// historyCall is the call of a stream's stored frames.
func historyCall(stream string, from, to *string, layers []string, every *float64) call {
	p := ask().given("from", from).given("to", to).list("layers", layers).num("every", every)
	return p.call("listStreamFrames", "/streams/"+escaped(stream)+"/frames")
}

// frameCall is the call of a stream's live frames.
func frameCall(stream string, layers []string, maxS *int) call {
	c := ask().list("layers", layers).whole("max_s", maxS).call("streamFrames", "/streams/"+escaped(stream)+"/live")
	c.accept = acceptEvents
	return c
}

// framer hands on every frame of a stream once, in the order of their times.
type framer struct {
	l      *link
	ask    framesAsk
	emit   func(*Frame) error
	newest *time.Time
	given  *time.Time
}

func (f *framer) history(ctx context.Context, since string) error {
	c := historyCall(f.ask.stream, &since, nil, f.ask.layers, f.ask.every)
	return pages(ctx, f.l, c, readFrame, nil, f.stored)
}

func (f *framer) stored(frame *Frame) error {
	if f.newest != nil && !frame.Time.After(*f.newest) {
		return nil
	}
	f.newest = &frame.Time
	if f.given != nil && f.ask.every != nil {
		due := float64(f.given.UnixMilli()) + float64(*f.ask.every*1000) - 1
		if float64(frame.Time.UnixMilli()) < due {
			return nil
		}
	}
	f.given = &frame.Time
	return f.emit(frame)
}

func (f *framer) connected(ctx context.Context) error {
	since := f.ask.since
	if f.newest != nil {
		since = iso(*f.newest)
	}
	if since == "" {
		return nil
	}
	return f.history(ctx, since)
}

func (f *framer) event(e sseEvent) error {
	frame := f.l.readFrame(e)
	if frame == nil {
		return nil
	}
	if f.newest != nil && frame.Time.Before(f.newest.Add(-backInTime)) {
		f.newest, f.given = nil, nil
	}
	return f.stored(frame)
}

// frames gives a stream's frames: the stored ones from since on, then the live ones; after a break, those in between are
// read from the history.
func (l *link) frames(ctx context.Context, q framesAsk, emit func(*Frame) error) error {
	if q.every != nil && !(*q.every >= 0 && *q.every <= mostEveryS) { // NaN too
		return badParam("every", "every is a number of seconds from 0 to %d", mostEveryS)
	}
	f := &framer{l: l, ask: q, emit: emit}
	if q.since != "" {
		if err := f.history(ctx, q.since); err != nil {
			return err
		}
	}
	return l.events(ctx, streamAsk{
		call:          func() (call, error) { return frameCall(q.stream, q.layers, nil), nil },
		quiet:         []string{"stream", "bye"},
		resume:        !q.noResume,
		maxReconnects: q.maxReconnects,
		connected:     func() error { return f.connected(ctx) },
		event:         f.event,
	})
}

// ---- recordings -----------------------------------------------------------------------------------------------------

// exportCall is the call of an export.
func exportCall(place string, from, to *string, kinds []string) call {
	c := ask().text("place", place).given("from", from).given("to", to).list("kinds", kinds).call("exportLog", "/export")
	c.accept = "application/x-ndjson"
	return c
}

// export gives the lines of an export as those of a file are read: without blanks and byte order marks at their ends,
// and without the blank ones.
func (l *link) export(ctx context.Context, c call, emit func(string) error) error {
	x, err := l.connect(ctx, c, l.retries)
	if err != nil {
		return err
	}
	defer x.end()
	lines := bufio.NewReaderSize(x, 1<<16)
	for ended := false; !ended; {
		b, err := readLine(lines, maxLine, c.op)
		if err != nil && err != io.EOF {
			return err
		}
		ended = err == io.EOF
		if line := strings.Trim(decodeUTF8(b), " \t\r\n\ufeff"); line != "" {
			if err := emit(line); err != nil {
				return err
			}
		}
	}
	return nil
}

// readLine reads a line, with its line feed when it has one. A line of more than most bytes is a decode error.
func readLine(r *bufio.Reader, most int, what string) ([]byte, error) {
	var line []byte
	for {
		piece, err := r.ReadSlice('\n')
		line = append(line, piece...)
		if len(bytes.TrimSuffix(line, []byte("\n"))) > most {
			return nil, decodeError("%s: a line is longer than %d bytes", what, most)
		}
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

// saveAsk is what is saved.
type saveAsk struct {
	place    string
	from, to *string
	kinds    []string
}

// saver writes the lines of a recording: the unit's export, its header with the places and streams added; then the
// visits and events of that time as the unit has them now, where the export lacks them (days imported from earlier
// analysis are not in the unit's log) or has only an older version (a visit that went on after that time).
type saver struct {
	l      *link
	ask    saveAsk
	emit   func(map[string]any) error
	first  bool
	logged ordered[version]
	listed map[string]bool
	events map[string]bool
}

func (l *link) save(ctx context.Context, q saveAsk, emit func(map[string]any) error) error {
	s := &saver{l: l, ask: q, emit: emit, first: true, listed: map[string]bool{}, events: map[string]bool{}}
	c := exportCall(q.place, q.from, q.to, q.kinds)
	if err := l.export(ctx, c, func(text string) error { return s.line(ctx, text) }); err != nil {
		return err
	}
	if s.first { // not one line came
		if err := s.header(ctx, map[string]any{"schema": Schema}); err != nil {
			return err
		}
	}
	if slices.Contains(q.kinds, "visit") {
		if err := s.visits(ctx); err != nil {
			return err
		}
	}
	if slices.Contains(q.kinds, "event") {
		return s.moreEvents(ctx)
	}
	return nil
}

// line takes a line of the export.
func (s *saver) line(ctx context.Context, text string) error {
	data, err := parseJSON(text)
	if err != nil {
		return decodeError("exportLog: a line is not JSON (%s)", err)
	}
	o, ok := data.(map[string]any)
	if !ok {
		return decodeError("exportLog: a line is not a JSON object")
	}
	if s.first {
		s.first = false
		if schema, isHeader := o["schema"]; isHeader {
			if schema != Schema {
				return decodeError("exportLog: not an %s recording (its schema is %s)", Schema, shown(schema))
			}
			s.ask.from, s.ask.to = toldTime(o["from"], s.ask.from), toldTime(o["to"], s.ask.to) // as the unit worked them out
			return s.header(ctx, o)
		}
		if err := s.header(ctx, map[string]any{"schema": Schema}); err != nil {
			return err
		}
	}
	switch m := lineMessage(o, nil).(type) {
	case *VisitMessage:
		known, _ := s.known(m.Visit)
		if v := versionOf(m.Visit); v.compare(known) > 0 {
			known = v
		}
		s.logged.set(m.Visit.ID, known)
	case *EventMessage:
		s.events[eventKey(m.Event)] = true
	}
	return s.emit(o)
}

// toldTime is a time the export's header tells, when it is one; else the one that was asked for.
func toldTime(value any, asked *string) *string {
	if text, ok := value.(string); ok && parseTime(text) != nil {
		return &text
	}
	return asked
}

// header writes the header, with the places and streams added.
func (s *saver) header(ctx context.Context, o map[string]any) error {
	there, err := s.l.whatThereIs(ctx, s.ask.place)
	if err != nil {
		return err
	}
	return s.emit(merged(o, there))
}

// known is the highest version of a visit in the export; ok is false when it has none.
func (s *saver) known(v *Visit) (known version, ok bool) {
	if known, ok = s.logged.get(v.ID); !ok {
		known = noVersion
	}
	return known, ok
}

// asItIsNow writes a visit that the export lacks, or has only an older version of.
func (s *saver) asItIsNow(v *Visit) error {
	known, ok := s.known(v)
	if versionOf(v).compare(known) <= 0 {
		return nil
	}
	change := v.State
	if change == "open" {
		change = "opened"
		if ok {
			change = "updated"
		}
	}
	return s.emit(recordLine(nil, Ptr(lastSeen(v)), "visit", map[string]any{"change": change, "visit": v.Raw}))
}

func (s *saver) visits(ctx context.Context) error {
	for _, state := range []string{"", "merged"} {
		q := visitQuery{place: s.ask.place, state: state, from: s.ask.from, to: s.ask.to, order: "asc"}
		err := pages(ctx, s.l, q.call(), readVisit, nil, func(v *Visit) error { // each page is written before the next
			s.listed[v.ID] = true
			return s.asItIsNow(v)
		})
		if err != nil {
			return err
		}
	}
	for _, id := range s.logged.keys {
		if s.logged.of[id].rank != 0 || s.listed[id] {
			continue
		}
		v, err := getVisit(ctx, s.l, id) // open in the log, and now it turns out that it ended before that time
		if err == nil {
			err = s.asItIsNow(v)
		} else if e := AsError(err); e != nil && e.Code == CodeNotFound {
			err = nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *saver) moreEvents(ctx context.Context) error {
	q := eventQuery{place: s.ask.place, from: s.ask.from, to: s.ask.to, order: "asc"}
	return pages(ctx, s.l, q.call(), eventsNamed(nil), nil, func(e *Event) error {
		if s.events[eventKey(e)] {
			return nil
		}
		return s.emit(recordLine(nil, &e.Time, "event", e.Raw))
	})
}

// recordLine is a line of a recording; what was not in the unit's log has no number.
func recordLine(id *int64, t *time.Time, kind string, data map[string]any) map[string]any {
	return map[string]any{"id": orNil(id), "time": isoOrNil(t), "kind": kind, "data": data}
}

// eventKey is what tells an event from the others: its id when it has one, else its time, kind, place, stream and visit
// (with prefixes of their own, so that an id is never taken for the others).
func eventKey(e *Event) string {
	if e.ID != nil && *e.ID != "" {
		return "id:" + *e.ID
	}
	told, _ := writeJSON([]any{e.Kind, orNil(e.Place), orNil(e.Stream), orNil(e.Visit)})
	return "no id:" + iso(e.Time) + string(told)
}

// merged is an object with what another one adds.
func merged(o, more map[string]any) map[string]any {
	out := copyMap(o)
	for k, v := range more {
		out[k] = v
	}
	return out
}

// whatThereIs are the places, streams and alignments that a recording's header keeps.
func (l *link) whatThereIs(ctx context.Context, place string) (map[string]any, error) {
	allPlaces, err := getPlaces(ctx, l)
	if err != nil {
		return nil, err
	}
	allStreams, err := getStreams(ctx, l, "", "")
	if err != nil {
		return nil, err
	}
	places, streams, alignments := []any{}, []any{}, []any{}
	for _, p := range allPlaces {
		if place == "" || place == p.ID {
			places = append(places, p.Raw)
		}
	}
	for _, s := range allStreams {
		if asked(place, s.Place) {
			streams = append(streams, s.Raw)
		}
	}
	for _, p := range allPlaces {
		if place != "" && place != p.ID {
			continue
		}
		a, err := getAlignment(ctx, l, p.ID)
		switch {
		case err == nil:
			alignments = append(alignments, a.Raw)
		case passable(err):
			l.log.Debug("no alignment", "place", p.ID, "error", err)
		default:
			return nil, err
		}
	}
	return map[string]any{"places": places, "streams": streams, "alignments": alignments}, nil
}

// recordHeader is the header of a recording that the SDK makes itself.
func (l *link) recordHeader(ctx context.Context, place string, kinds []string, made string) (map[string]any, error) {
	root, err := get(ctx, l, simple("getRoot", "/"), readRoot)
	if err != nil {
		return nil, err
	}
	there, err := l.whatThereIs(ctx, place)
	if err != nil {
		return nil, err
	}
	return merged(map[string]any{
		"schema":        Schema,
		"unit":          map[string]any{"id": orNil(root.UnitID), "name": orNil(root.UnitName)},
		"boot":          orNil(root.Boot),
		"time":          isoOrNil(root.Time),
		"place":         orNil(someText(place)),
		"from":          nil,
		"to":            nil,
		"kinds":         kinds,
		"recorded_from": made,
	}, there), nil
}

// messageTime is the time a message tells of (the live stream does not say when it was logged).
func messageTime(m Message) *time.Time {
	switch m := m.(type) {
	case *VisitMessage:
		return Ptr(lastSeen(m.Visit))
	case *EventMessage:
		return &m.Event.Time
	case *AlignmentMessage:
		return m.Alignment.Updated
	case *StreamMessage:
		return m.Stream.StateSince
	case *NowMessage:
		return m.Now.Time
	}
	return nil
}

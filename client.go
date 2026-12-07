package pdiggeroutdoors

import (
	"context"
	"iter"
	"slices"
	"strconv"
	"time"
)

// OutdoorsClient is advanced mode: everything the unit's API gives. It may be used from several goroutines.
type OutdoorsClient struct {
	// API has one method per operation of the API.
	API *API
	// Streams are what single cameras and recordings see.
	Streams *Streams
	l       *link
}

// NewClient makes a client for a unit. With "" the address is that of the environment variable PDIGGER_OUTDOORS_URL,
// else http://outdoors-orin.local:8130. Nothing is sent yet.
func NewClient(address string, o *Options) (*OutdoorsClient, error) {
	l, err := newLink(address, o)
	if err != nil {
		return nil, err
	}
	return &OutdoorsClient{API: &API{l}, Streams: &Streams{l}, l: l}, nil
}

// URL is the unit's address.
func (c *OutdoorsClient) URL() string { return c.l.base }

// Close ends everything that is open. Later calls fail with stream_closed.
func (c *OutdoorsClient) Close() { c.l.close() }

// Names gives what zones and gates are called (read once; nil while the unit does not say).
func (c *OutdoorsClient) Names(ctx context.Context) (*Names, error) { return c.l.namesOnce(ctx) }

// ---- live -----------------------------------------------------------------------------------------------------------

// LiveOptions say what Live gives. Nil is no options.
type LiveOptions struct {
	Place  string
	Stream string
	// Kinds are visit, event, alignment, stream and now (all of them by default).
	Kinds []string
	// Since: the stored ones from then on come first.
	Since When
	// LastID is the number of the last message you have: what is newer comes first.
	LastID *int64
	// NoResume: the connection is not opened again when it ends.
	NoResume bool
	// MaxReconnects is how often in a row it is opened again without anything coming; nil is without end.
	MaxReconnects *int
}

// Live gives the unit's messages as they come: visits, events, alignments, stream states, and "now" pictures. With Since
// (or LastID) the stored ones come first. When the connection ends it is opened again where it was: none is missing and
// none comes twice. A *GapMessage says that the unit's log no longer holds what was asked for.
func (c *OutdoorsClient) Live(ctx context.Context, o *LiveOptions) iter.Seq2[Message, error] {
	return loop(func(emit func(Message) error) error { return c.l.live(ctx, or(o), emit) })
}

// FollowVisitsOptions say which visits the client follows. Nil is no options.
type FollowVisitsOptions struct {
	Place  string
	Stream string
	// Kind is vehicle, person or all (the default).
	Kind string
	// Zone: only those that were in this zone of the place.
	Zone string
	// Since: the stored ones that ended from this time on come first.
	Since When
	// MaxReconnects is how often in a row the stream is opened again without anything coming; nil is without end.
	MaxReconnects *int
}

// Follow gives a report of every visit as it closes; with Since the stored ones first, none missing and none twice.
func (c *OutdoorsClient) Follow(ctx context.Context, o *FollowVisitsOptions) iter.Seq2[*VisitReport, error] {
	q := or(o)
	return loop(func(emit func(*VisitReport) error) error {
		kind, err := readKind(q.Kind)
		if err != nil {
			return err
		}
		return c.l.follow(ctx, followAsk{q.Place, q.Stream, kind, q.Zone, q.Since, q.MaxReconnects}, emit)
	})
}

// WatchOptions say what the client watches. Nil is no options.
type WatchOptions struct {
	// Kind is vehicle, person or all (the default).
	Kind string
	// Stream: only what this camera sees.
	Stream string
}

// Watch gives what is at a place, about once a second.
func (c *OutdoorsClient) Watch(ctx context.Context, place string, o *WatchOptions) iter.Seq2[*Now, error] {
	q := or(o)
	return loop(func(emit func(*Now) error) error {
		kind, err := readKind(q.Kind)
		if err != nil {
			return err
		}
		return c.l.watch(ctx, place, kind, q.Stream, emit)
	})
}

// WaitOptions say where WaitFor looks, and how long. Nil is no options.
type WaitOptions struct {
	Place  string
	Stream string
	// Kinds are the kinds of messages that are read (by default what fits).
	Kinds []string
	Since When
	// Timeout is how long to wait; 0 is without end.
	Timeout time.Duration
}

// messageKinds are what a live stream can be asked for.
var messageKinds = []string{"visit", "event", "alignment", "stream", "now"}

// savedKinds are what a recording of the history has.
var savedKinds = messageKinds[:4]

// WaitFor gives the first message of a kind (visit, event, alignment, stream, now), or the first event of a kind (such
// as stopped). Without one in time the error is timeout.
func (c *OutdoorsClient) WaitFor(ctx context.Context, what string, o *WaitOptions) (Message, error) {
	q := or(o)
	if slices.Contains(messageKinds, what) {
		if len(q.Kinds) == 0 {
			q.Kinds = []string{what}
		}
		return c.waitFor(ctx, "a "+what+" message", q, func(m Message) bool { return m.Kind() == what })
	}
	if len(q.Kinds) == 0 {
		q.Kinds = []string{"event"}
	}
	return c.waitFor(ctx, "a "+quoted(what)+" event", q, func(m Message) bool {
		e, ok := m.(*EventMessage)
		return ok && e.Event.Kind == what
	})
}

// WaitForFunc gives the first message that fits. Without one in time the error is timeout.
func (c *OutdoorsClient) WaitForFunc(ctx context.Context, fits func(Message) bool, o *WaitOptions) (Message, error) {
	return c.waitFor(ctx, "a message that fits", or(o), fits)
}

func (c *OutdoorsClient) waitFor(ctx context.Context, label string, q WaitOptions,
	fits func(Message) bool) (Message, error) {
	own, cancel := limited(ctx, q.Timeout)
	defer cancel()
	ask := LiveOptions{Place: q.Place, Stream: q.Stream, Kinds: q.Kinds, Since: q.Since}
	var found Message
	err := c.l.live(own, ask, func(m Message) error {
		if !fits(m) {
			return nil
		}
		found = m
		return errLeft
	})
	switch {
	case found != nil:
		return found, nil
	case isOver(ctx, err):
		seconds := strconv.FormatFloat(q.Timeout.Seconds(), 'f', -1, 64)
		return nil, failure(CodeTimeout, "waited %s s for %s", seconds, label)
	}
	return nil, err
}

// isOver says whether an error is the end of a limited context, and not that of the context it is made of.
func isOver(ctx context.Context, err error) bool {
	e := AsError(err)
	return e != nil && e.ended && ctx.Err() == nil
}

// limited is a context that ends after some time (0 is without end).
func limited(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

// ---- history --------------------------------------------------------------------------------------------------------

// VisitFilter says which visits the client's Visits gives. Nil is all.
type VisitFilter struct {
	Place  string
	Stream string
	// Kind is vehicle, person or all (the default).
	Kind     string
	Type     string
	Load     string
	State    string
	Zone     string
	Complete *bool
	MinS     *float64
	Since    When
	Until    When
	// Order is asc or desc.
	Order string
	// Limit is how many in all.
	Limit *int
}

// Visits gives the visits of the unit's history, page by page.
func (c *OutdoorsClient) Visits(ctx context.Context, f *VisitFilter) iter.Seq2[*Visit, error] {
	q := or(f)
	return loop(func(emit func(*Visit) error) error {
		kind, err := readKind(q.Kind)
		if err == nil {
			err = checkLimit(q.Limit)
		}
		if err != nil {
			return err
		}
		from, to, err := sinceUntil(q.Since, q.Until)
		if err != nil {
			return err
		}
		query := visitQuery{place: q.Place, stream: q.Stream, kind: kind, typ: q.Type, load: q.Load, state: q.State,
			zone: q.Zone, complete: q.Complete, minS: q.MinS, from: from, to: to, order: q.Order}
		return pages(ctx, c.l, query.call(), readVisit, q.Limit, emit)
	})
}

// EventFilter says which events the client's Events gives. Nil is all.
type EventFilter struct {
	Place  string
	Stream string
	Visit  string
	// Kind is arrived, stopped, crossed, ...
	Kind  string
	Since When
	Until When
	// Order is asc or desc.
	Order string
	// Limit is how many in all.
	Limit *int
}

// Events gives the events of the unit's history, page by page.
func (c *OutdoorsClient) Events(ctx context.Context, f *EventFilter) iter.Seq2[*Event, error] {
	q := or(f)
	return loop(func(emit func(*Event) error) error {
		from, to, err := sinceUntil(q.Since, q.Until)
		if err == nil {
			err = checkLimit(q.Limit)
		}
		if err != nil {
			return err
		}
		names, err := c.l.readNames(ctx)
		if err != nil {
			return err
		}
		query := eventQuery{place: q.Place, stream: q.Stream, visit: q.Visit, kind: q.Kind, from: from, to: to,
			order: q.Order}
		return pages(ctx, c.l, query.call(), eventsNamed(names), q.Limit, emit)
	})
}

// Path gives the way a visit's object took.
func (c *OutdoorsClient) Path(ctx context.Context, visit string, p *GetVisitPathParams) (*Path, error) {
	return c.API.GetVisitPath(ctx, visit, p)
}

// ExportOptions say what Export gives. Nil is no options.
type ExportOptions struct {
	Place string
	Since When
	Until When
	// Kinds are visit, event, alignment and stream (all of them by default).
	Kinds []string
}

// Export gives the lines of the unit's own recording, as ExportLog does. Save writes one that is complete by itself.
func (c *OutdoorsClient) Export(ctx context.Context, o *ExportOptions) iter.Seq2[string, error] {
	q := or(o)
	if _, _, err := sinceUntil(q.Since, q.Until); err != nil {
		return loop(func(func(string) error) error { return err })
	}
	return c.API.ExportLog(ctx, &ExportLogParams{q.Place, q.Since, q.Until, q.Kinds})
}

// ---- recordings -----------------------------------------------------------------------------------------------------

// Save writes the history of a stretch of time to a file that OpenReplay reads (gzip when its name ends in .gz). After
// an error nothing is left.
func (c *OutdoorsClient) Save(ctx context.Context, path string, o *ExportOptions) (*Saved, error) {
	q := or(o)
	from, to, err := sinceUntil(q.Since, q.Until)
	if err != nil {
		return nil, err
	}
	return c.l.saveFile(ctx, path, saveAsk{q.Place, from, to, q.Kinds})
}

// saveFile writes a recording to a file.
func (l *link) saveFile(ctx context.Context, path string, q saveAsk) (*Saved, error) {
	if len(q.kinds) == 0 {
		q.kinds = savedKinds
	}
	w, err := newWriter(path, false)
	if err != nil {
		return nil, err
	}
	if err := l.save(ctx, q, w.write); err != nil {
		w.abort()
		return nil, err
	}
	return w.finish()
}

// RecordOptions say what Record writes, and how long. Nil is no options: everything, until ctx ends.
type RecordOptions struct {
	// Duration is how long; 0 is without end.
	Duration time.Duration
	// Messages is how many; nil is without end.
	Messages *int
	Place    string
	Stream   string
	// Kinds are visit, event, alignment, stream and now (all of them by default).
	Kinds []string
	// Since: the stored messages from then on come first.
	Since When
}

// Record writes the live messages to a file as they come, "now" pictures too: for some time, until there are that many,
// or until ctx ends. What is written stays readable: when Record ends with an error, it also gives what it has written.
// But a .gz file that is not ended (the process was killed, the power failed) can only be rescued with gzip -dc.
func (c *OutdoorsClient) Record(ctx context.Context, path string, o *RecordOptions) (*Saved, error) {
	q := or(o)
	if len(q.Kinds) == 0 {
		q.Kinds = messageKinds
	}
	if _, err := q.Since.param("since"); err != nil {
		return nil, err
	}
	made := "recorded from the live stream by " + c.l.header.Get("User-Agent")
	header, err := c.l.recordHeader(ctx, q.Place, q.Kinds, made)
	if err != nil {
		return nil, err
	}
	w, err := newWriter(path, true)
	if err != nil {
		return nil, err
	}
	put := func(line map[string]any) error {
		if err := w.write(line); err != nil {
			return err
		}
		return w.flush()
	}
	own, cancel := limited(ctx, q.Duration)
	defer cancel()
	ask := LiveOptions{Place: q.Place, Stream: q.Stream, Kinds: q.Kinds, Since: q.Since}
	enough := func() bool { return q.Messages != nil && w.saved.Messages >= *q.Messages }
	err = put(header)
	if err == nil && !enough() {
		err = c.l.live(own, ask, func(m Message) error {
			err := put(recordLine(m.ID(), messageTime(m), m.Kind(), m.Data()))
			if err == nil && enough() {
				err = errLeft
			}
			return err
		})
	}
	if err == errLeft || isOver(ctx, err) {
		err = nil
	}
	saved, failed := w.finish()
	if err == nil {
		err = failed
	}
	return saved, err
}

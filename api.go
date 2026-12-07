package pdiggeroutdoors

import (
	"context"
	"iter"
	"strconv"
)

// API has one method for each of the 22 operations of the unit's API, named like the operation, with the API's own
// parameters. Each sends one request (and again when that may help). Their results know ids only: the client's own
// methods (Live, Visits, ...) also know what zones and gates are called, go through all pages, and connect again when a
// stream ends.
type API struct{ l *link }

// ---- the unit -------------------------------------------------------------------------------------------------------

// GetRoot gives what the unit is.
func (a *API) GetRoot(ctx context.Context) (*Root, error) {
	return get(ctx, a.l, simple("getRoot", "/"), readRoot)
}

// GetOpenAPI gives the API's own description (OpenAPI), as a JSON object.
func (a *API) GetOpenAPI(ctx context.Context) (map[string]any, error) {
	o, err := get(ctx, a.l, simple("getOpenApi", "/openapi.json"), readObject)
	if err != nil {
		return nil, err
	}
	return *o, nil
}

func readObject(data any) (*map[string]any, error) {
	r := open(data, "getOpenApi")
	return done(r, &r.o)
}

// GetHealth says whether the unit works.
func (a *API) GetHealth(ctx context.Context) (*Health, error) {
	return get(ctx, a.l, simple("getHealth", "/health"), readHealth)
}

// GetMetrics gives the unit's numbers for a monitoring system.
func (a *API) GetMetrics(ctx context.Context) (*Metrics, error) { return getMetrics(ctx, a.l) }

// ---- streams --------------------------------------------------------------------------------------------------------

// ListStreamsParams are the parameters of ListStreams. Nil is none.
type ListStreamsParams struct {
	Place string
	// Kind is camera or recording.
	Kind string
}

// ListStreams gives the cameras and recordings.
func (a *API) ListStreams(ctx context.Context, p *ListStreamsParams) (Results[*Stream], error) {
	q := or(p)
	return getStreams(ctx, a.l, q.Place, q.Kind)
}

// GetStream gives one stream.
func (a *API) GetStream(ctx context.Context, stream string) (*Stream, error) {
	return getStream(ctx, a.l, stream)
}

// ListStreamFramesParams are the parameters of ListStreamFrames. Nil is none.
type ListStreamFramesParams struct {
	From When
	To   When
	// Limit is how many a page has (1 to 200).
	Limit *int
	// Cursor is Page.Next of the page before.
	Cursor string
	// Layers are clean and raw.
	Layers []string
	// Every keeps at least that many seconds between frames.
	Every *float64
}

// ListStreamFrames gives a page of a stream's stored frames.
func (a *API) ListStreamFrames(ctx context.Context, stream string, p *ListStreamFramesParams) (*Page[Frame], error) {
	q := or(p)
	from, to, err := fromTo(q.From, q.To)
	if err != nil {
		return nil, err
	}
	c := historyCall(stream, from, to, q.Layers, q.Every)
	if q.Limit != nil {
		c = c.with("limit", strconv.Itoa(*q.Limit))
	}
	if q.Cursor != "" {
		c = c.with("cursor", q.Cursor)
	}
	return getPage(ctx, a.l, c, readFrame)
}

// GetFrameParams are the parameters of GetFrame. Nil is none.
type GetFrameParams struct {
	// G is the frame's number; nil is the newest.
	G *int64
	// Layers are clean and raw.
	Layers []string
}

// GetFrame gives one frame: its number, or the newest.
func (a *API) GetFrame(ctx context.Context, stream string, p *GetFrameParams) (*Frame, error) {
	q := or(p)
	g := "latest"
	if q.G != nil {
		g = strconv.FormatInt(*q.G, 10)
	}
	c := ask().list("layers", q.Layers).call("getFrame", "/streams/"+escaped(stream)+"/frames/"+g)
	return get(ctx, a.l, c, readFrame)
}

// StreamFramesParams are the parameters of StreamFrames. Nil is none.
type StreamFramesParams struct {
	// Layers are clean and raw.
	Layers []string
	// MaxS ends the connection after so many seconds.
	MaxS *int
}

// StreamFrames gives a stream's frames as they are interpreted, over one connection. Streams.Frames of the client
// connects again and fills the holes.
func (a *API) StreamFrames(ctx context.Context, stream string, p *StreamFramesParams) iter.Seq2[*Frame, error] {
	q := or(p)
	return loop(func(emit func(*Frame) error) error {
		return a.l.events(ctx, streamAsk{
			call: func() (call, error) { return frameCall(stream, q.Layers, q.MaxS), nil },
			event: func(e sseEvent) error {
				if f := a.l.readFrame(e); f != nil {
					return emit(f)
				}
				return nil
			},
		})
	})
}

// GetStreamPictureParams are the parameters of GetStreamPicture. Nil is none.
type GetStreamPictureParams struct{ At When }

// GetStreamPicture gives a picture of a stream: the newest, or the one nearest to a time.
func (a *API) GetStreamPicture(ctx context.Context, stream string, p *GetStreamPictureParams) (*Picture, error) {
	return getStreamPicture(ctx, a.l, stream, or(p).At)
}

// ---- places ---------------------------------------------------------------------------------------------------------

// ListPlaces gives the places.
func (a *API) ListPlaces(ctx context.Context) (Results[*Place], error) { return getPlaces(ctx, a.l) }

// GetPlace gives one place.
func (a *API) GetPlace(ctx context.Context, place string) (*Place, error) {
	return get(ctx, a.l, simple("getPlace", "/places/"+escaped(place)), readPlace)
}

// GetNowParams are the parameters of GetNow. Nil is none.
type GetNowParams struct {
	At When
	// Kind is vehicle or person.
	Kind string
}

// GetNow gives what is at a place, now or at a time.
func (a *API) GetNow(ctx context.Context, place string, p *GetNowParams) (*Now, error) {
	q := or(p)
	at, err := timeParam(some(q.At), "at")
	if err != nil {
		return nil, err
	}
	return get(ctx, a.l, nowCall(place, at, q.Kind), nowNamed(nil))
}

// nowNamed reads a picture of a place with the names of zones.
func nowNamed(names *Names) func(any) (*Now, error) {
	return func(data any) (*Now, error) { return readNow(data, names) }
}

// GetAlignment gives how a place's cameras are tied together.
func (a *API) GetAlignment(ctx context.Context, place string) (*Alignment, error) {
	return getAlignment(ctx, a.l, place)
}

// ---- history --------------------------------------------------------------------------------------------------------

// ListVisitsParams are the parameters of ListVisits. Nil is none.
type ListVisitsParams struct {
	Place  string
	Stream string
	// Kind is vehicle or person.
	Kind     string
	Type     string
	Load     string
	State    string
	Zone     string
	Complete *bool
	MinS     *float64
	From     When
	To       When
	// Order is asc or desc.
	Order string
	// Limit is how many a page has (1 to 200).
	Limit *int
	// Cursor is Page.Next of the page before.
	Cursor string
}

// ListVisits gives a page of visits. Visits of the client reads all pages.
func (a *API) ListVisits(ctx context.Context, p *ListVisitsParams) (*Page[Visit], error) {
	q := or(p)
	from, to, err := fromTo(q.From, q.To)
	if err != nil {
		return nil, err
	}
	c := visitQuery{place: q.Place, stream: q.Stream, kind: q.Kind, typ: q.Type, load: q.Load, state: q.State,
		zone: q.Zone, complete: q.Complete, minS: q.MinS, from: from, to: to, order: q.Order, limit: q.Limit,
		cursor: q.Cursor}.call()
	return getPage(ctx, a.l, c, readVisit)
}

// GetVisit gives one visit.
func (a *API) GetVisit(ctx context.Context, visit string) (*Visit, error) {
	return getVisit(ctx, a.l, visit)
}

// GetVisitPathParams are the parameters of GetVisitPath. Nil is none.
type GetVisitPathParams struct {
	// Step is at least this many seconds between points.
	Step *float64
}

// GetVisitPath gives the way a visit's object took.
func (a *API) GetVisitPath(ctx context.Context, visit string, p *GetVisitPathParams) (*Path, error) {
	c := ask().num("step", or(p).Step).call("getVisitPath", "/visits/"+escaped(visit)+"/path")
	return get(ctx, a.l, c, readPath)
}

// GetVisitPictureParams are the parameters of GetVisitPicture. Nil is none.
type GetVisitPictureParams struct {
	// When is best, arrived or left.
	When string
}

// GetVisitPicture gives a picture of a visit.
func (a *API) GetVisitPicture(ctx context.Context, visit string, p *GetVisitPictureParams) (*Picture, error) {
	return getVisitPicture(ctx, a.l, visit, or(p).When)
}

// ListEventsParams are the parameters of ListEvents. Nil is none.
type ListEventsParams struct {
	Place  string
	Stream string
	Visit  string
	Kind   string
	From   When
	To     When
	// Order is asc or desc.
	Order string
	// Limit is how many a page has (1 to 200).
	Limit *int
	// Cursor is Page.Next of the page before.
	Cursor string
}

// ListEvents gives a page of events. Events of the client reads all pages.
func (a *API) ListEvents(ctx context.Context, p *ListEventsParams) (*Page[Event], error) {
	q := or(p)
	from, to, err := fromTo(q.From, q.To)
	if err != nil {
		return nil, err
	}
	c := eventQuery{place: q.Place, stream: q.Stream, visit: q.Visit, kind: q.Kind, from: from, to: to,
		order: q.Order, limit: q.Limit, cursor: q.Cursor}.call()
	return getPage(ctx, a.l, c, eventsNamed(nil))
}

// GetCountsParams are the parameters of GetCounts. Nil is none.
type GetCountsParams struct {
	Place string
	// Kind is vehicle or person.
	Kind string
	Zone string
	MinS *float64
	From When
	To   When
	// Bucket is hour or day.
	Bucket string
}

// GetCounts gives how many came and left.
func (a *API) GetCounts(ctx context.Context, p *GetCountsParams) (*Counts, error) {
	q := or(p)
	from, to, err := fromTo(q.From, q.To)
	if err != nil {
		return nil, err
	}
	return getCounts(ctx, a.l, q.Place, q.Kind, q.Zone, q.MinS, from, to, q.Bucket)
}

func getCounts(ctx context.Context, l *link, place, kind, zone string, minS *float64, from, to *string,
	bucket string) (*Counts, error) {
	c := ask().text("place", place).text("kind", kind).text("zone", zone).num("min_s", minS).given("from", from).
		given("to", to).text("bucket", bucket).call("getCounts", "/counts")
	return get(ctx, l, c, readCounts)
}

// ---- live -----------------------------------------------------------------------------------------------------------

// LiveParams are the parameters of Live. Nil is none.
type LiveParams struct {
	Place  string
	Stream string
	// Kinds are visit, event, alignment, stream and now.
	Kinds []string
	Since When
	// MaxS ends the connection after so many seconds.
	MaxS *int
	// LastEventID is the number of the last message you have.
	LastEventID *int64
}

// Live gives the unit's messages as they come, over one connection, hello and bye too. Live of the client connects again
// and gives every message once.
func (a *API) Live(ctx context.Context, p *LiveParams) iter.Seq2[Message, error] {
	q := or(p)
	return loop(func(emit func(Message) error) error {
		return a.l.events(ctx, streamAsk{
			call: func() (call, error) { return liveCall(q.Place, q.Stream, q.Kinds, q.Since, q.MaxS, q.LastEventID) },
			event: func(e sseEvent) error {
				if m := a.l.readEvent(e, nil); m != nil {
					return emit(m)
				}
				return nil
			},
		})
	})
}

// ExportLogParams are the parameters of ExportLog. Nil is none.
type ExportLogParams struct {
	Place string
	From  When
	To    When
	// Kinds are visit, event, alignment and stream.
	Kinds []string
}

// ExportLog gives the lines of the unit's own recording, read as those of a file: without blanks and byte order marks
// at their ends, and without the blank ones.
func (a *API) ExportLog(ctx context.Context, p *ExportLogParams) iter.Seq2[string, error] {
	q := or(p)
	return loop(func(emit func(string) error) error {
		from, to, err := fromTo(q.From, q.To)
		if err != nil {
			return err
		}
		return a.l.export(ctx, exportCall(q.Place, from, to, q.Kinds), emit)
	})
}

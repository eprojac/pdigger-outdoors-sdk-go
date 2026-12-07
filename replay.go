package pdiggeroutdoors

import (
	"context"
	"encoding/json"
	"iter"
	"slices"
	"time"
)

// Replay is a recording, with the calls of a Yard.
//
//	replay, err := pdiggeroutdoors.OpenReplay(ctx, "yard.ndjson", nil)
//	if err != nil {
//		log.Fatal(err)
//	}
//	visits, err := replay.Visits(ctx, nil)
//	fmt.Println(visits.Describe())
type Replay struct {
	// Source is where it was read from.
	Source    string
	recording *Recording
	history   *history
	place     string
	stream    string
}

var _ Source = (*Replay)(nil)

// String names the replay: by its file, or by its address without a user, a password, and what follows ? or #.
func (r *Replay) String() string {
	if isAddress(r.Source) {
		return "Replay(" + withoutSecrets(r.Source) + ")"
	}
	return "Replay(" + r.Source + ")"
}

// GoString is what %#v prints: the same as String.
func (r *Replay) GoString() string { return r.String() }

// OpenReplay reads a recording in a file, or at an http(s) address, plain or gzip.
func OpenReplay(ctx context.Context, source string, o *OpenOptions) (*Replay, error) {
	recording, err := ReadRecording(ctx, source, o)
	if err != nil {
		return nil, err
	}
	r := NewReplay(recording)
	r.Source = source
	return r, nil
}

// NewReplay answers from a recording that was read.
func NewReplay(recording *Recording) *Replay {
	r := &Replay{Source: "recording", recording: recording, history: newHistory(recording.Header, true)}
	for _, m := range recording.Messages {
		r.history.Add(m)
	}
	return r
}

// Header is the recording's first line; nil when it has none.
func (r *Replay) Header() *RecordingHeader { return r.recording.Header }

// Messages are all its messages, in the order of the log.
func (r *Replay) Messages() []Message { return r.recording.Messages }

// Skipped is how many lines were no message.
func (r *Replay) Skipped() int { return r.recording.Skipped }

func (r *Replay) facts() recordingFacts {
	f := recordingFacts{
		places:   len(r.history.Places()),
		streams:  len(r.history.Streams()),
		messages: len(r.recording.Messages),
		visits:   0,
	}
	for _, v := range r.history.visits.values() {
		if v.State != "merged" {
			f.visits++
		}
	}
	if h := r.recording.Header; h != nil {
		f.unitID, f.unitName = h.UnitID, h.UnitName
	}
	if start, end, err := r.history.Bounds("", ""); err == nil {
		f.start, f.end = &start, &end
	}
	return f
}

// Describe is one line of plain English.
func (r *Replay) Describe() string { return describeRecording(r.facts()) }

// ToMap is the same as data.
func (r *Replay) ToMap() map[string]any {
	f := r.facts()
	return map[string]any{"unit_id": orNil(f.unitID), "unit_name": orNil(f.unitName), "places": f.places,
		"streams": f.streams, "messages": f.messages, "visits": f.visits, "start": isoOrNil(f.start),
		"end": isoOrNil(f.end)}
}

// MarshalJSON writes ToMap.
func (r *Replay) MarshalJSON() ([]byte, error) { return json.Marshal(r.ToMap()) }

// ---- narrowing ------------------------------------------------------------------------------------------------------

func (r *Replay) narrow(place, stream string) *Replay {
	other := *r
	other.place, other.stream = place, stream
	return &other
}

// Place is the same recording, narrowed to one place: every call is about it.
func (r *Replay) Place(id string) (*Replay, error) {
	if _, err := r.history.Place(id); err != nil {
		return nil, err
	}
	return r.narrow(id, ""), nil
}

// Stream is the same recording, narrowed to one camera: every call is about what it saw.
func (r *Replay) Stream(id string) (*Replay, error) {
	if _, err := r.history.Stream(id); err != nil {
		return nil, err
	}
	return r.narrow("", id), nil
}

// where is what a call is about: its own place and stream, else what this replay is narrowed to (as a Yard; nothing is
// looked up yet: the arguments are checked first, in the order a Yard checks them).
func (r *Replay) where(place, stream string) (string, string) {
	return narrowTo(place, stream, r.place, r.stream)
}

// narrowTo is the place and the stream of a call, of which something is narrowed to a place or a stream.
func narrowTo(place, stream, narrowPlace, narrowStream string) (string, string) {
	switch {
	case place != "":
		return place, stream
	case stream != "":
		return narrowPlace, stream
	}
	return narrowPlace, narrowStream
}

// onePlace is the one place a call is about.
func (r *Replay) onePlace(place, stream string) (string, error) {
	if place != "" {
		return place, nil
	}
	if s, err := r.history.Stream(stream); err == nil && s.Place != nil {
		return *s.Place, nil
	}
	return onlyPlace(r.history.Places())
}

// here is the one place a call is about, looked up.
func (r *Replay) here(place, stream string) (string, error) {
	place, err := r.onePlace(place, stream)
	if err == nil {
		_, err = r.history.Place(place)
	}
	return place, err
}

// time is what a time means here.
func (r *Replay) time(text *string, role, place, stream string) (*time.Time, error) {
	if text == nil {
		return nil, nil
	}
	t, err := r.history.Time(*text, role, place, stream)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// interval is what the times of a window (checked already) are here, as the unit works them out.
func (r *Replay) interval(from, to *string, place, stream string) (start, end *time.Time, err error) {
	if start, err = r.time(from, "from", place, stream); err != nil {
		return nil, nil, err
	}
	if end, err = r.time(to, "to", place, stream); err != nil {
		return nil, nil, err
	}
	if start != nil && end != nil && start.After(*end) {
		return nil, nil, badParam("from", "from (%s) is after to (%s)", iso(*start), iso(*end))
	}
	return start, end, nil
}

// ---- what there is --------------------------------------------------------------------------------------------------

// Places are the places.
func (r *Replay) Places(ctx context.Context) (Results[*Place], error) {
	return keptPlaces(r.history.Places(), r.place, r.stream), nil
}

// Streams are the cameras and recordings.
func (r *Replay) Streams(ctx context.Context) (Results[*Stream], error) {
	var out Results[*Stream]
	for _, s := range r.history.Streams() {
		if asked(r.place, s.Place) && (r.stream == "" || r.stream == s.ID) {
			out = append(out, s)
		}
	}
	return out, nil
}

// keptPlaces are the places that something is narrowed to.
func keptPlaces(places []*Place, place, stream string) Results[*Place] {
	var out Results[*Place]
	for _, p := range places {
		if (place == "" || place == p.ID) && (stream == "" || slices.Contains(p.Streams, stream)) {
			out = append(out, p)
		}
	}
	return out
}

// Alignment is how a place's cameras were tied together at the end.
func (r *Replay) Alignment(ctx context.Context, o *AlignmentOptions) (*Alignment, error) {
	place, err := r.here(r.where(or(o).Place, ""))
	if err != nil {
		return nil, err
	}
	return r.history.Alignment(place)
}

// ---- one moment -----------------------------------------------------------------------------------------------------

// Now is what was at a place at the end of the recording.
func (r *Replay) Now(ctx context.Context, o *NowOptions) (*Now, error) {
	place, stream := r.where(or(o).Place, "")
	kind, err := readKind(or(o).Kind)
	if err != nil {
		return nil, err
	}
	if place, err = r.onePlace(place, stream); err != nil {
		return nil, err
	}
	return r.history.Now(place, kind, stream)
}

// At is what was at a place at a time ("-15m" counts from the end of the recording).
func (r *Replay) At(ctx context.Context, at When, o *NowOptions) (*Now, error) {
	place, stream := r.where(or(o).Place, "")
	kind, err := readKind(or(o).Kind)
	if err != nil {
		return nil, err
	}
	text, err := at.param("at")
	if err != nil {
		return nil, err
	}
	if place, err = r.here(place, stream); err != nil {
		return nil, err
	}
	t, err := r.history.Time(text, "at", place, "")
	if err != nil {
		return nil, err
	}
	return r.history.At(place, t, kind, stream)
}

// Watch gives the recorded Now pictures of a place, in their order (only a recording of live messages has them).
func (r *Replay) Watch(ctx context.Context, o *NowOptions) iter.Seq2[*Now, error] {
	return loop(func(emit func(*Now) error) error {
		place, camera := r.where(or(o).Place, "")
		kind, err := readKind(or(o).Kind)
		if err != nil {
			return err
		}
		if place, err = r.here(place, camera); err != nil {
			return err
		}
		for _, m := range r.recording.Messages {
			m, ok := m.(*NowMessage)
			if !ok || m.Now.Place != place {
				continue
			}
			if err := emitTo(ctx, emit, narrowed(m.Now, kind, camera)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- visits ---------------------------------------------------------------------------------------------------------

// Visits are the visits of a stretch of time, oldest first.
func (r *Replay) Visits(ctx context.Context, o *VisitsOptions) (Visits, error) {
	q := or(o)
	place, stream := r.where(q.Place, q.Stream)
	from, to, err := windowOf(q.Since, q.Until, q.Last, q.Day).params()
	if err != nil {
		return nil, err
	}
	if err := checkLimit(q.Limit); err != nil {
		return nil, err
	}
	kind, err := readVehicles(q.Kind)
	if err != nil {
		return nil, err
	}
	if err := r.history.check(place, stream); err != nil {
		return nil, err
	}
	if err := checkState(q.State); err != nil {
		return nil, err
	}
	if err := checkMinS(q.MinS); err != nil {
		return nil, err
	}
	start, end, err := r.interval(from, to, place, stream)
	if err != nil {
		return nil, err
	}
	if err := r.history.Holds("visit"); err != nil {
		return nil, err
	}
	visits := r.history.Visits(visitAsk{Place: place, Stream: stream, Kind: kind, Type: q.Type, Load: q.Load,
		State: q.State, Zone: q.Zone, Complete: q.Complete, MinS: q.MinS, Start: start, End: end})
	return r.reports(newestOf(visits, q.Limit)), nil
}

func (r *Replay) reports(visits []*Visit) Visits {
	out := make(Visits, len(visits))
	for i, v := range visits {
		out[i] = &VisitReport{v, r.history.names}
	}
	return out
}

// Visit is one visit.
func (r *Replay) Visit(ctx context.Context, id string) (*VisitReport, error) {
	v, err := r.history.Visit(id)
	if err != nil {
		return nil, err
	}
	return &VisitReport{v, r.history.names}, nil
}

// Follow gives a report of every visit that closed, in the order they ended; with Since only those that ended later.
func (r *Replay) Follow(ctx context.Context, o *FollowOptions) iter.Seq2[*VisitReport, error] {
	return loop(func(emit func(*VisitReport) error) error {
		q := or(o)
		place, camera := r.where(q.Place, q.Stream)
		since, err := timeParam(some(q.Since), "since")
		if err != nil {
			return err
		}
		kind, err := readVehicles(q.Kind)
		if err != nil {
			return err
		}
		if err := r.history.check(place, camera); err != nil {
			return err
		}
		start, err := r.time(since, "since", place, camera)
		if err != nil {
			return err
		}
		if err := r.history.Holds("visit"); err != nil {
			return err
		}
		ask := visitAsk{Place: place, Stream: camera, Kind: kind, Zone: q.Zone}
		for _, v := range r.history.closed() {
			if !wantsVisit(&ask, v) || start != nil && lastSeen(v).Before(*start) {
				continue
			}
			if err := emitTo(ctx, emit, &VisitReport{v, r.history.names}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Summary is all visits in a few lines; a no_data error when the recording was saved without visits.
func (r *Replay) Summary() (*Summary, error) {
	if err := r.history.Holds("visit"); err != nil {
		return nil, err
	}
	return r.reports(r.history.Visits(visitAsk{Place: r.place, Stream: r.stream})).Summary(), nil
}

// ---- events and counts ----------------------------------------------------------------------------------------------

// Events are what happened in a stretch of time, oldest first.
func (r *Replay) Events(ctx context.Context, o *EventsOptions) (Results[*Event], error) {
	q := or(o)
	place, stream := r.where(q.Place, q.Stream)
	from, to, err := windowOf(q.Since, q.Until, q.Last, q.Day).params()
	if err != nil {
		return nil, err
	}
	if err := checkLimit(q.Limit); err != nil {
		return nil, err
	}
	if err := r.history.check(place, stream); err != nil {
		return nil, err
	}
	start, end, err := r.interval(from, to, place, stream)
	if err != nil {
		return nil, err
	}
	if err := r.history.Holds("event"); err != nil {
		return nil, err
	}
	ask := eventAsk{Place: place, Stream: stream, Visit: q.Visit, Kind: q.Kind, Start: start, End: end}
	return newestOf(Results[*Event](r.history.Events(ask)), q.Limit), nil
}

// Counts are how many came and left, in all and by the hour (by the day when asked, or when there would be over 1000
// hours).
func (r *Replay) Counts(ctx context.Context, o *CountsOptions) (*Counts, error) {
	q := or(o)
	place, stream := r.where(q.Place, "")
	from, to, err := windowOf(q.Since, q.Until, q.Last, q.Day).params()
	if err != nil {
		return nil, err
	}
	kind, err := readVehicles(q.Kind)
	if err != nil {
		return nil, err
	}
	if err := r.history.check(place, stream); err != nil {
		return nil, err
	}
	start, end, err := r.interval(from, to, place, stream)
	if err != nil {
		return nil, err
	}
	ask := visitAsk{Place: place, Stream: stream, Kind: kind, Zone: q.Zone, MinS: q.MinS} // stream is "" with a place
	counts, err := r.history.Counts(ask, start, end, q.Bucket)
	if err == nil {
		err = checkMinS(q.MinS) // the unit looks at it last
	}
	if err != nil {
		return nil, err
	}
	if ask.Stream == "" {
		return counts, nil
	}
	if place, err = r.onePlace("", stream); err != nil {
		return nil, err
	}
	raw := copyMap(counts.Raw)
	raw["place"] = place
	return readCounts(raw)
}

// Picture is always a no_data error: a recording holds no pictures.
func (r *Replay) Picture(ctx context.Context, o *PictureOptions) (*Picture, error) {
	return nil, failure(CodeNoData, "a recording holds no pictures")
}

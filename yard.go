package pdiggeroutdoors

import (
	"context"
	"iter"
	"slices"
)

// Yard is a unit: what is in the yard now, and what was there before. It may be used from several goroutines.
//
//	yard, err := pdiggeroutdoors.NewYard("", nil)
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer yard.Close()
//	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2h"})
//	if err != nil {
//		log.Fatal(err)
//	}
//	fmt.Println(visits.Describe())
type Yard struct {
	l      *link
	place  string
	stream string
}

var _ Source = (*Yard)(nil)

// NewYard makes a yard for a unit. With "" the address is that of the environment variable PDIGGER_OUTDOORS_URL, else
// http://outdoors-orin.local:8130. Nothing is sent yet.
func NewYard(address string, o *Options) (*Yard, error) {
	l, err := newLink(address, o)
	if err != nil {
		return nil, err
	}
	return &Yard{l: l}, nil
}

// URL is the unit's address.
func (y *Yard) URL() string { return y.l.base }

// Close ends everything that is open. Later calls fail with stream_closed.
func (y *Yard) Close() { y.l.close() }

// Place is the same yard, narrowed to one place: every call is about it. The unit is not asked.
func (y *Yard) Place(id string) *Yard { return &Yard{l: y.l, place: id} }

// Stream is the same yard, narrowed to one camera or recording: every call is about what it saw. The unit is not asked.
func (y *Yard) Stream(id string) *Yard { return &Yard{l: y.l, stream: id} }

// where is what a call is about: its own place and stream, else what this yard is narrowed to.
func (y *Yard) where(place, stream string) (string, string) {
	return narrowTo(place, stream, y.place, y.stream)
}

// onePlace is the one place a call is about.
func (y *Yard) onePlace(ctx context.Context, place, stream string) (string, error) {
	if place != "" {
		return place, nil
	}
	if stream != "" {
		s, err := getStream(ctx, y.l, stream)
		if err != nil {
			return "", err
		}
		if s.Place != nil {
			return *s.Place, nil
		}
	}
	places, err := getPlaces(ctx, y.l)
	if err != nil {
		return "", err
	}
	return onlyPlace(places)
}

// ---- what there is --------------------------------------------------------------------------------------------------

// About gives what the unit is.
func (y *Yard) About(ctx context.Context) (*Root, error) {
	return get(ctx, y.l, simple("getRoot", "/"), readRoot)
}

// Places gives the places.
func (y *Yard) Places(ctx context.Context) (Results[*Place], error) {
	places, err := getPlaces(ctx, y.l)
	return keptPlaces(places, y.place, y.stream), err
}

// Streams gives the cameras and recordings.
func (y *Yard) Streams(ctx context.Context) (Results[*Stream], error) {
	streams, err := getStreams(ctx, y.l, y.place, "")
	return slices.DeleteFunc(streams, func(s *Stream) bool { return y.stream != "" && y.stream != s.ID }), err
}

// Alignment gives how a place's cameras are tied together.
func (y *Yard) Alignment(ctx context.Context, o *AlignmentOptions) (*Alignment, error) {
	place, stream := y.where(or(o).Place, "")
	place, err := y.onePlace(ctx, place, stream)
	if err != nil {
		return nil, err
	}
	return getAlignment(ctx, y.l, place)
}

// ---- one moment -----------------------------------------------------------------------------------------------------

// Now gives what is at a place now.
func (y *Yard) Now(ctx context.Context, o *NowOptions) (*Now, error) { return y.at(ctx, nil, or(o)) }

// At gives what was at a place at a time, such as "2026-11-06T09:30:00Z", "-15m" or Time(t).
func (y *Yard) At(ctx context.Context, at When, o *NowOptions) (*Now, error) {
	return y.at(ctx, &at, or(o))
}

func (y *Yard) at(ctx context.Context, at *When, q NowOptions) (*Now, error) {
	kind, err := readKind(q.Kind)
	if err != nil {
		return nil, err
	}
	when, err := timeParam(at, "at")
	if err != nil {
		return nil, err
	}
	place, stream := y.where(q.Place, "")
	if place, err = y.onePlace(ctx, place, stream); err != nil {
		return nil, err
	}
	names, err := y.l.namesOnce(ctx)
	if err != nil {
		return nil, err
	}
	n, err := get(ctx, y.l, nowCall(place, when, kind), nowNamed(names))
	return narrowed(n, "", stream), err
}

// Watch gives what is at a place, about once a second, for as long as you read on.
func (y *Yard) Watch(ctx context.Context, o *NowOptions) iter.Seq2[*Now, error] {
	q := or(o)
	return loop(func(emit func(*Now) error) error {
		kind, err := readKind(q.Kind)
		if err != nil {
			return err
		}
		place, stream := y.where(q.Place, "")
		if place, err = y.onePlace(ctx, place, stream); err != nil {
			return err
		}
		return y.l.watch(ctx, place, kind, stream, emit)
	})
}

// ---- visits ---------------------------------------------------------------------------------------------------------

// Visits gives the visits of a stretch of time, oldest first.
func (y *Yard) Visits(ctx context.Context, o *VisitsOptions) (Visits, error) {
	q := or(o)
	place, stream := y.where(q.Place, q.Stream)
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
	query := visitQuery{place: place, stream: stream, kind: kind, typ: q.Type, load: q.Load, state: q.State,
		zone: q.Zone, complete: q.Complete, minS: q.MinS, from: from, to: to, order: orderOf(q.Limit)}
	found, err := collect(ctx, y.l, query.call(), readVisit, q.Limit)
	if err != nil {
		return nil, err
	}
	oldestFirst(found, q.Limit)
	names, err := y.l.namesOnce(ctx)
	if err != nil {
		return nil, err
	}
	var out Visits
	for _, v := range found {
		if q.State != "" || v.State != "merged" {
			out = append(out, &VisitReport{v, names})
		}
	}
	return out, nil
}

// orderOf is the order in which a list is asked for: the newest so many come first.
func orderOf(limit *int) string {
	if limit == nil {
		return "asc"
	}
	return "desc"
}

// oldestFirst turns around what was asked for with a limit.
func oldestFirst[T any](items []T, limit *int) {
	if limit != nil {
		slices.Reverse(items)
	}
}

// Visit gives one visit.
func (y *Yard) Visit(ctx context.Context, id string) (*VisitReport, error) {
	v, err := getVisit(ctx, y.l, id)
	if err != nil {
		return nil, err
	}
	names, err := y.l.namesOnce(ctx)
	if err != nil {
		return nil, err
	}
	return &VisitReport{v, names}, nil
}

// Follow gives a report of every visit as it closes, for as long as you read on. With Since (a time, or "-2h") the
// stored ones come first, then live ones: none missing, none twice.
func (y *Yard) Follow(ctx context.Context, o *FollowOptions) iter.Seq2[*VisitReport, error] {
	q := or(o)
	return loop(func(emit func(*VisitReport) error) error {
		if _, err := timeParam(some(q.Since), "since"); err != nil { // since, then the kind, as in every language
			return err
		}
		kind, err := readVehicles(q.Kind)
		if err != nil {
			return err
		}
		place, stream := y.where(q.Place, q.Stream)
		return y.l.follow(ctx, followAsk{place, stream, kind, q.Zone, q.Since, nil}, emit)
	})
}

// ---- events and counts ----------------------------------------------------------------------------------------------

// Events gives what happened in a stretch of time, oldest first.
func (y *Yard) Events(ctx context.Context, o *EventsOptions) (Results[*Event], error) {
	q := or(o)
	place, stream := y.where(q.Place, q.Stream)
	from, to, err := windowOf(q.Since, q.Until, q.Last, q.Day).params()
	if err != nil {
		return nil, err
	}
	if err := checkLimit(q.Limit); err != nil {
		return nil, err
	}
	names, err := y.l.namesOnce(ctx)
	if err != nil {
		return nil, err
	}
	query := eventQuery{place: place, stream: stream, visit: q.Visit, kind: q.Kind, from: from, to: to,
		order: orderOf(q.Limit)}
	found, err := collect(ctx, y.l, query.call(), eventsNamed(names), q.Limit)
	if err != nil {
		return nil, err
	}
	oldestFirst(found, q.Limit)
	return found, nil
}

// Counts gives how many came and left, in all and by the hour (by the day when asked, or when there would be over 1000
// hours). Of a yard narrowed to a stream, the visits that stream saw.
func (y *Yard) Counts(ctx context.Context, o *CountsOptions) (*Counts, error) {
	q := or(o)
	place, stream := y.where(q.Place, "")
	from, to, err := windowOf(q.Since, q.Until, q.Last, q.Day).params()
	if err != nil {
		return nil, err
	}
	kind, err := readVehicles(q.Kind)
	if err != nil {
		return nil, err
	}
	if stream == "" {
		return getCounts(ctx, y.l, place, kind, q.Zone, q.MinS, from, to, q.Bucket)
	}
	query := visitQuery{stream: stream, kind: kind, zone: q.Zone, minS: q.MinS, from: from, to: to}
	page, err := wholeList(ctx, y.l, query.call(), readVisit)
	if err != nil {
		return nil, err
	}
	if page.Start == nil || page.End == nil {
		return nil, failure(CodeNoData, "stream %s has no data yet", quoted(stream))
	}
	if place, err = y.onePlace(ctx, "", stream); err != nil {
		return nil, err
	}
	return countVisits(page.Items, &place, kind, *page.Start, *page.End, q.Bucket)
}

// ---- pictures and recordings ----------------------------------------------------------------------------------------

// Picture gives a picture: of a stream, the newest or the one nearest to a time; or of a visit.
func (y *Yard) Picture(ctx context.Context, o *PictureOptions) (*Picture, error) {
	q := or(o)
	if err := q.check(); err != nil {
		return nil, err
	}
	if q.Visit != "" {
		return getVisitPicture(ctx, y.l, q.Visit, q.When)
	}
	if _, err := q.At.param("at"); err != nil {
		return nil, err
	}
	stream := q.Stream
	if stream == "" {
		stream = y.stream
	}
	if stream == "" {
		streams, err := y.Streams(ctx)
		if err != nil {
			return nil, err
		}
		if stream, err = onlyStream(streams); err != nil {
			return nil, err
		}
	}
	return getStreamPicture(ctx, y.l, stream, q.At)
}

// Save writes the history of a stretch of time to a file that OpenReplay reads (gzip when its name ends in .gz). After
// an error nothing is left.
func (y *Yard) Save(ctx context.Context, path string, o *SaveOptions) (*Saved, error) {
	q := or(o)
	from, to, err := windowOf(q.Since, q.Until, q.Last, q.Day).params()
	if err != nil {
		return nil, err
	}
	place, stream := y.where(q.Place, "")
	if place == "" && stream != "" {
		if place, err = y.onePlace(ctx, "", stream); err != nil {
			return nil, err
		}
	}
	return y.l.saveFile(ctx, path, saveAsk{place, from, to, q.Kinds})
}

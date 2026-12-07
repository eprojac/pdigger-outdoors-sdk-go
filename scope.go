package pdiggeroutdoors

import (
	"context"
	"iter"
	"slices"
	"strings"
)

// Source is what a Yard and a Replay both answer: a program that takes a Source works with a unit and with a recording.
type Source interface {
	// Places are the places.
	Places(ctx context.Context) (Results[*Place], error)
	// Streams are the cameras and recordings.
	Streams(ctx context.Context) (Results[*Stream], error)
	// Alignment is how a place's cameras are tied together.
	Alignment(ctx context.Context, o *AlignmentOptions) (*Alignment, error)
	// Now is what is at a place now (of a recording: at its end).
	Now(ctx context.Context, o *NowOptions) (*Now, error)
	// At is what was at a place at a time.
	At(ctx context.Context, at When, o *NowOptions) (*Now, error)
	// Watch is a Now about every second (of a recording: those that were recorded).
	Watch(ctx context.Context, o *NowOptions) iter.Seq2[*Now, error]
	// Visits are the visits of a stretch of time, oldest first.
	Visits(ctx context.Context, o *VisitsOptions) (Visits, error)
	// Visit is one visit.
	Visit(ctx context.Context, id string) (*VisitReport, error)
	// Follow is a report of every visit as it closes.
	Follow(ctx context.Context, o *FollowOptions) iter.Seq2[*VisitReport, error]
	// Events are what happened in a stretch of time, oldest first.
	Events(ctx context.Context, o *EventsOptions) (Results[*Event], error)
	// Counts are how many came and left.
	Counts(ctx context.Context, o *CountsOptions) (*Counts, error)
	// Picture is a picture of a stream or a visit (a recording holds none).
	Picture(ctx context.Context, o *PictureOptions) (*Picture, error)
}

// AlignmentOptions say which alignment is asked for. Nil is no options.
type AlignmentOptions struct {
	// Place is the place; "" is the only one there is.
	Place string
}

// NowOptions say what Now, At and Watch are about. Nil is no options.
type NowOptions struct {
	// Place is the place; "" is the only one there is.
	Place string
	// Kind is vehicle, person or all (the default).
	Kind string
}

// VisitsOptions say which visits are asked for: Since and Until, or Last, or Day; without any of them, all there are.
// Nil is no options.
type VisitsOptions struct {
	// Place: only of this place.
	Place string
	// Stream: only those this camera saw.
	Stream string
	// Kind is vehicle (the default), person or all.
	Kind string
	// Since: from this time on.
	Since When
	// Until: up to this time (it counts in, unless it is midnight UTC).
	Until When
	// Last: the last so many s, m, h or d, such as "2h".
	Last string
	// Day: one whole day (UTC), such as "2026-11-06".
	Day When
	// Type: only this type, such as semi_trailer (none: not known).
	Type string
	// Load: only with this load: loaded, empty, covered, hidden, or none (not known).
	Load string
	// Zone: only those that were in this zone of the place (its id, such as scale).
	Zone string
	// State: only open, closed or merged ones; without it, all but the merged ones.
	State string
	// Complete: only complete ones (true), or only the others (false).
	Complete *bool
	// MinS: only those at least that many seconds long.
	MinS *float64
	// Limit: only the newest so many. They still come oldest first.
	Limit *int
}

// FollowOptions say which visits are followed. Nil is no options.
type FollowOptions struct {
	// Place: only of this place.
	Place string
	// Stream: only those this camera saw.
	Stream string
	// Kind is vehicle (the default), person or all.
	Kind string
	// Zone: only those that were in this zone of the place.
	Zone string
	// Since: the stored ones that ended from this time on come first.
	Since When
}

// EventsOptions say which events are asked for: Since and Until, or Last, or Day; without any of them, all there are.
// Nil is no options.
type EventsOptions struct {
	Place  string
	Stream string
	Visit  string
	// Kind is arrived, stopped, crossed, ...
	Kind  string
	Since When
	Until When
	Last  string
	Day   When
	// Limit: only the newest so many. They still come oldest first.
	Limit *int
}

// CountsOptions say what is counted: Since and Until, or Last, or Day; without any of them, all there is. Nil is no
// options.
type CountsOptions struct {
	Place string
	// Kind is vehicle (the default), person or all.
	Kind string
	// Zone: only visits that were in this zone of the place.
	Zone string
	// MinS: only visits at least that many seconds long.
	MinS  *float64
	Since When
	Until When
	Last  string
	Day   When
	// Bucket is hour (the default) or day.
	Bucket string
}

// PictureOptions say which picture is asked for: of a stream, the newest or the one nearest to At; or of a visit. Nil is
// no options.
type PictureOptions struct {
	// Stream is the stream; "" is the only one there is.
	Stream string
	At     When
	// Visit is a visit's id, and When the moment: best (the default), arrived or left.
	Visit string
	When  string
}

// check refuses options of a stream's picture and of a visit's together.
func (o *PictureOptions) check() error {
	switch {
	case o.Visit != "" && o.Stream != "":
		return badParam("stream", "give a stream or a visit, not both")
	case o.Visit != "" && o.At != "":
		return badParam("at", "at is for the picture of a stream")
	case o.Visit == "" && o.When != "":
		return badParam("when", "when is for the picture of a visit")
	}
	return nil
}

// SaveOptions say what Yard.Save writes: Since and Until, or Last, or Day; without any of them, all there is. Nil is no
// options.
type SaveOptions struct {
	Place string
	Since When
	Until When
	Last  string
	Day   When
	// Kinds are visit, event, alignment and stream (all of them by default).
	Kinds []string
}

// or is the options, or none.
func or[T any](o *T) T {
	if o == nil {
		var none T
		return none
	}
	return *o
}

// windowOf is a stretch of time of options.
func windowOf(since, until When, last string, day When) window {
	return window{since: some(since), until: some(until), last: some(last), day: some(day)}
}

// some is a text that was given, or nil.
func some[T ~string](text T) *T {
	if text == "" {
		return nil
	}
	return &text
}

// readKind is vehicle, person, or "" for both (also written all).
func readKind(kind string) (string, error) {
	switch kind {
	case "", "all":
		return "", nil
	case "vehicle", "person":
		return kind, nil
	}
	return "", badParam("kind", "kind is vehicle, person or all, not %s", quoted(kind))
}

// readVehicles is readKind where vehicle is the default.
func readVehicles(kind string) (string, error) {
	if kind == "" {
		return "vehicle", nil
	}
	return readKind(kind)
}

// checkLimit refuses a limit that is not one or more.
func checkLimit(limit *int) error {
	if limit != nil && *limit < 1 {
		return badParam("limit", "limit is a whole number, 1 or more, not %d", *limit)
	}
	return nil
}

// onlyPlace is the one place there is; an error that names them when there are several.
func onlyPlace(places []*Place) (string, error) {
	ids := make([]string, len(places))
	for i, p := range places {
		ids[i] = p.ID
	}
	return only(ids, "place", CodeWhichPlace)
}

// onlyStream is the one stream there is; an error that names them when there are several.
func onlyStream(streams []*Stream) (string, error) {
	ids := make([]string, len(streams))
	for i, s := range streams {
		ids[i] = s.ID
	}
	return only(ids, "stream", CodeInvalidParam)
}

func only(ids []string, what string, several ErrorCode) (string, error) {
	switch len(ids) {
	case 0:
		return "", failure(CodeNoData, "there is no %s", what)
	case 1:
		return ids[0], nil
	}
	slices.Sort(ids)
	e := badParam(what, "there are several %ss, say which one: %s", what, strings.Join(ids, ", "))
	e.Code = several
	return "", e
}

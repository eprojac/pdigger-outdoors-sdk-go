package pdiggeroutdoors

import (
	"context"
	"iter"
)

// Streams are what single cameras and recordings see: their interpreted frames and raw packets, live and from history.
type Streams struct{ l *link }

// List gives the streams.
func (s *Streams) List(ctx context.Context, p *ListStreamsParams) (Results[*Stream], error) {
	q := or(p)
	return getStreams(ctx, s.l, q.Place, q.Kind)
}

// FramesOptions say which frames Frames gives. Nil is no options.
type FramesOptions struct {
	// Since: the stored ones from then on come first.
	Since When
	// Layers are clean (the default) and raw (the model's packets).
	Layers []string
	// Every keeps at least that many seconds between frames, from 0 (every frame) to 86400; another number is an
	// invalid_param error before anything is asked.
	Every *float64
	// NoResume: the connection is not opened again when it ends.
	NoResume bool
	// MaxReconnects is how often in a row it is opened again without anything coming; nil is without end.
	MaxReconnects *int
}

// Frames gives a stream's frames as they are interpreted, with Since the stored ones from then on first. When the
// connection breaks it is opened again, and the frames in between are read from the unit's history, so none is missing
// and none comes twice.
func (s *Streams) Frames(ctx context.Context, stream string, o *FramesOptions) iter.Seq2[*Frame, error] {
	q := or(o)
	return loop(func(emit func(*Frame) error) error {
		since, err := q.Since.param("since")
		if err != nil {
			return err
		}
		return s.l.frames(ctx, framesAsk{stream, q.Layers, q.Every, since, q.NoResume, q.MaxReconnects}, emit)
	})
}

// HistoryOptions say which frames History gives. Nil is no options.
type HistoryOptions struct {
	Since When
	Until When
	// Layers are clean (the default) and raw (the model's packets).
	Layers []string
	// Every keeps at least that many seconds between frames.
	Every *float64
	// Limit is how many in all.
	Limit *int
}

// History gives a stream's stored frames, oldest first, page by page.
func (s *Streams) History(ctx context.Context, stream string, o *HistoryOptions) iter.Seq2[*Frame, error] {
	q := or(o)
	return loop(func(emit func(*Frame) error) error {
		from, to, err := sinceUntil(q.Since, q.Until)
		if err == nil {
			err = checkLimit(q.Limit)
		}
		if err != nil {
			return err
		}
		return pages(ctx, s.l, historyCall(stream, from, to, q.Layers, q.Every), readFrame, q.Limit, emit)
	})
}

// PacketsOptions say which packets Packets gives. Nil is no options.
type PacketsOptions struct {
	// Since: the stored ones from then on come first.
	Since When
	// NoResume: the connection is not opened again when it ends.
	NoResume bool
	// MaxReconnects is how often in a row it is opened again without anything coming; nil is without end.
	MaxReconnects *int
}

// Packets gives the model's raw packets of a stream, like Frames.
func (s *Streams) Packets(ctx context.Context, stream string, o *PacketsOptions) iter.Seq2[map[string]any, error] {
	q := or(o)
	return loop(func(emit func(map[string]any) error) error {
		since, err := q.Since.param("since")
		if err != nil {
			return err
		}
		ask := framesAsk{stream, []string{"clean", "raw"}, nil, since, q.NoResume, q.MaxReconnects}
		return s.l.frames(ctx, ask, func(f *Frame) error {
			if f.Packet == nil {
				return nil
			}
			return emit(f.Packet)
		})
	})
}

// Picture gives a picture of a stream: the newest, or the one nearest to a time.
func (s *Streams) Picture(ctx context.Context, stream string, p *GetStreamPictureParams) (*Picture, error) {
	return getStreamPicture(ctx, s.l, stream, or(p).At)
}

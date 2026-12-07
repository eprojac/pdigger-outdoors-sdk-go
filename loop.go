package pdiggeroutdoors

import (
	"context"
	"errors"
	"iter"
)

// errLeft says that the reader left the loop. It is no error.
var errLeft = errors.New("the reader left the loop")

// loop makes a loop of something that emits its items one by one; an error comes last. Every loop begins anew.
func loop[T any](run func(emit func(T) error) error) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		err := run(func(item T) error {
			if !yield(item, nil) {
				return errLeft
			}
			return nil
		})
		if err != nil && err != errLeft {
			var none T
			yield(none, err)
		}
	}
}

// emitTo emits an item, unless ctx has ended.
func emitTo[T any](ctx context.Context, emit func(T) error, item T) error {
	if ctx.Err() != nil {
		return whyFailed(ctx, ctx, "replay", 0, ctx.Err())
	}
	return emit(item)
}

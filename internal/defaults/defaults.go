// Package defaults holds what the SDK uses where nothing else is given. outdoorstest.UseFake sets it, so that code which
// makes its own Yard, client or Replay can be tested.
package defaults

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"
)

// Set is what is used where nothing else is given.
type Set struct {
	Transport http.RoundTripper
	Sleep     func(ctx context.Context, d time.Duration) error
	Seed      int64
}

var now atomic.Pointer[Set]

// Now is what is set now; an empty Set when nothing is.
func Now() Set {
	if s := now.Load(); s != nil {
		return *s
	}
	return Set{}
}

// Use sets what is used, and gives what was before. Nil is nothing.
func Use(s *Set) (before *Set) { return now.Swap(s) }

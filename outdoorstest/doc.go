// Package outdoorstest is for tests without a unit: a FakeUnit answers the unit's API inside your process, from a
// recording or from what you give it.
//
//	fake := outdoorstest.New(nil)
//	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"type": "car"}))
//	yard, err := pdiggeroutdoors.NewYard("http://fake", fake.Options())
//	visits, err := yard.Visits(ctx, nil)
//	// visits[0].Type() is "car"
//
// A FakeUnit is an http.RoundTripper. It answers all 22 operations, checks parameters as the unit does, and can misbehave
// on request: refuse (Fail), drop connections (Disconnect, BreakAfter), end streams (ByeAfter), send nonsense (Inject),
// forget old messages (Forget) and start anew (Restart).
//
// A live stream never ends by itself. When it has nothing left to send, the fake calls what OnIdle was given; unless that
// brings something new, reading fails with ErrExhausted, which ends the test's loop.
package outdoorstest

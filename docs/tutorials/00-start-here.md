# Start here

## What a unit is

A yard unit is a small computer in the yard. It looks at its cameras, finds vehicles and people, follows them, and keeps
a record. It also reads recordings that were made earlier. You ask it over HTTP; this SDK does that for you.

Six words are enough:

| Word | Meaning |
|---|---|
| Stream | One camera's view over time: a live camera, or a recording made earlier. |
| Place | One location. One or more streams see it. |
| Visit | One vehicle's or person's stay at a place, from first to last seen. |
| Event | Something that happened: arrived, stopped, crossed a gate, left. |
| Zone, gate | An area (the scale) and a line (the barrier) that someone marked at a place. |
| Alignment | How the cameras of a place are tied together. The unit works this out by itself. |

## Install

```sh
go get github.com/eprojac/pdigger-outdoors-sdk-go@v0.1.0
```

## Say where the unit is

```sh
export PDIGGER_OUTDOORS_URL=http://outdoors-orin.local:8130
```

This is also the address the SDK uses when nothing is said. Or give it in the program:
`pdiggeroutdoors.NewYard("http://my-unit:8130", nil)`.

## Ask

```go
package main

import (
	"context"
	"fmt"
	"log"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	ctx := context.Background()
	yard := must(pdiggeroutdoors.NewYard("", nil))
	defer yard.Close()
	fmt.Println(must(yard.About(ctx)).Describe())
	fmt.Println(must(yard.Places(ctx)).Describe())
	fmt.Println(must(yard.Streams(ctx)).Describe())
}

// must ends the program when something went wrong. It keeps the tutorials short.
func must[T any](value T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return value
}
```

```text
yard-unit (Yard unit), pdigger-outdoors 3.0.0, model outdoor-model-1
weighbridge (Weighbridge): 3 streams (cam-a, cam-b, cam-c), aligned, zones Scale and Queue, gate Barrier
loading-yard (Loading yard, 27 October): 1 stream (yard-a)
north-gate (North gate): 2 streams (gate-a, gate-b), still learning how they fit together, zone Apron, gates Way in and Way out
cam-a (Gatehouse): camera at weighbridge, live, 5.0 pictures a second, data 2026-12-03 05:00:00Z to 07:00:00Z, 12 visits
cam-b (Scale house): camera at weighbridge, live, 5.0 pictures a second, data 2026-12-03 05:00:00Z to 07:00:00Z, 9 visits
cam-c (Office roof): camera at weighbridge, no signal, data 2026-12-03 05:00:00Z to 07:00:00Z, 1 visit
yard-a (Loading yard): recording at loading-yard, stored, data 2026-10-27 05:59:06Z to 17:59:06Z, 4 visits, times are nominal
gate-a (North gate, left): camera at north-gate, live, 5.0 pictures a second, data 2026-12-03 05:00:00Z to 07:00:00Z, 2 visits
gate-b (North gate, right): recording at north-gate, being replayed, data 2026-12-03 05:00:00Z to 07:00:00Z, 0 visits
```

You now know the places and the streams, and which of them are live. All times are UTC; the `Z` at the end says so.

From here on, the tutorials show only what goes into `main`. `ctx`, `yard` and `must` are those above.

## When it does not answer

Every problem with the unit is an `*Error` with a `Code` that stays the same. Decide on the code, not on the words.
(A file that cannot be opened or written gives the error of the package `os`.)

```go
_, err := yard.Visit(ctx, "weighbridge-V999999")
var e *pdiggeroutdoors.Error
if errors.As(err, &e) {
	fmt.Println(e.Code)
	fmt.Println(e)
}
```

```text
not_found
HTTP 404 not_found: no visit 'weighbridge-V999999' (field visit)
```

| Code | What to do |
|---|---|
| `CodeTransport` | No reply. Is the address right, and is the unit on? The SDK has tried four times. |
| `CodeNotReady` | The unit is starting. Wait a little. |
| `CodeInvalidParam` | Something you gave is wrong; `e.Field` says what. |
| `CodeNotFound`, `CodeNoData` | There is no such thing, or nothing is stored for that time. |
| `CodeWhichPlace` | The unit has several places. Name one. |
| `CodeForbidden` | The unit does not answer your address or token. |

When you end `ctx` yourself, the error is a `CodeTransport` too, and `errors.Is(err, context.Canceled)` says so.

Next: [simple mode](01-simple-mode.md).

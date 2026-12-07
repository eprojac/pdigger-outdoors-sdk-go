# pDigger Outdoors SDK for Go

Ask a yard unit what is in the yard now, and what was there before.

A yard unit is a small computer with one or more cameras. It sees vehicles and people, follows them, and keeps a record:
when each one came and left, where it stopped, how full it was. Several cameras that see the same place give one record.
It is a record of what the unit saw: a vehicle that it lost and found again can be in it as two visits.
This SDK reads that record. It needs Go 1.23 or newer and the standard library, nothing else.

```sh
go get github.com/eprojac/pdigger-outdoors-sdk-go@v0.1.0
```

## First steps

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
	yard, err := pdiggeroutdoors.NewYard("", nil) // PDIGGER_OUTDOORS_URL, or http://outdoors-orin.local:8130
	if err != nil {
		log.Fatal(err)
	}
	defer yard.Close()

	now, err := yard.Now(ctx, &pdiggeroutdoors.NowOptions{Place: "weighbridge"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(now.Describe())

	report, err := yard.Visit(ctx, "weighbridge-V000017")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(report.Describe())
}
```

```text
weighbridge, 2026-12-03 07:00:00Z, live: 1 vehicle, 1 person
  semi-trailer weighbridge-V000027, standing for 7 min 38 s, on Scale, 25-50 % full, about 12 block trays, seen by cam-a and cam-b
  person weighbridge-P000005, standing for 50 s, seen by cam-b
semi-trailer weighbridge-V000017, 2026-12-03 05:31:20Z to 05:34:02Z (2 min 42 s), complete
  looks: white cab, silver body, 2 trailers
  load: 50-75 % full when it came, empty when it left (unloaded here, 81 % sure)
  stopped 1 min 58 s on Scale, whole vehicle on it
  on Queue for 7 s, no stop there
  crossed Barrier at 05:33:50Z (left to right)
  seen by 2 cameras: cam-a, cam-b
```

Every result says what it is in plain English (`Describe`) and as data (`ToMap`, or `json.Marshal`). Options can be left
out: `nil` is none.

| Question | Call |
|---|---|
| What is there now? | `yard.Now(ctx, nil)` |
| What was there at 10:30? | `yard.At(ctx, "2026-12-03T10:30:00Z", nil)` |
| Who came in the last two hours? | `yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2h"})` |
| Who came that day? | `yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Day: "2026-11-06"})` |
| Tell me of every visit as it ends | `for report, err := range yard.Follow(ctx, nil) { ... }` |
| How many came and left, hour by hour? | `yard.Counts(ctx, &pdiggeroutdoors.CountsOptions{Day: "2026-11-06"})` |
| What happened, event by event? | `yard.Events(ctx, &pdiggeroutdoors.EventsOptions{Last: "1h"})` |
| Do the cameras agree? | `yard.Alignment(ctx, nil)` |
| Show me | `yard.Picture(ctx, &pdiggeroutdoors.PictureOptions{Stream: "cam-a"})` |
| Keep it in a file | `yard.Save(ctx, "friday.ndjson.gz", &pdiggeroutdoors.SaveOptions{Day: "2026-11-06"})` |

`yard.Place("weighbridge")` and `yard.Stream("cam-a")` have the same calls, narrowed to one place or one camera. With one
place only, you need not name it.

## Without a unit

A saved file answers the same questions. (From here on, the code goes into a `main` like the one above.)

```go
replay, err := pdiggeroutdoors.OpenReplay(ctx, "yard.ndjson", nil)
if err != nil {
	log.Fatal(err)
}
fmt.Println(replay.Describe())

visits, err := replay.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Place: "weighbridge", Type: "semi_trailer"})
if err != nil {
	log.Fatal(err)
}
fmt.Println(visits.Summary().Describe())
```

```text
recording of yard-unit (Yard unit): 3 places, 6 streams, 72 messages, 19 visits, 2026-10-27 08:15:00Z to 2026-12-03 07:00:00Z
4 visits (4 vehicles), 2026-12-03 05:31:20Z to 06:52:00Z
3 finished (2 complete, 1 not complete), 1 still here
types: 4 semi-trailers
loads: 3 loaded, 1 not known
load changes: 1 unloaded here, 1 no change, 1 not known
stay: 4 min 50 s on average, 6 min 45 s at most (weighbridge-V000018)
stops: 4, 18 min 35 s in all (4 on Scale)
cameras: cam-a 4, cam-b 4, cam-c 1
places: weighbridge 4
not complete: 1 because its load could not be read
```

## Advanced mode

`OutdoorsClient` gives everything else: live messages, frames, raw packets, recordings, and one method for each operation
of the API.

<!-- stored=66 -->
```go
unit, err := pdiggeroutdoors.NewClient("", nil)
if err != nil {
	log.Fatal(err)
}
defer unit.Close()
options := &pdiggeroutdoors.LiveOptions{Place: "weighbridge", Kinds: []string{"visit", "event"}, Since: "-20m"}
for message, err := range unit.Live(ctx, options) {
	if err != nil {
		log.Print(err) // it ends the loop
		break
	}
	fmt.Println(message.Describe())
}
```

```text
visit opened: forklift weighbridge-V000026, since 2026-12-03 06:40:00Z (1 s so far), still here
visit closed: forklift weighbridge-V000026, 2026-12-03 06:40:00Z to 06:40:59Z (1 min), complete
visit opened: semi-trailer weighbridge-V000027, since 2026-12-03 06:52:00Z (1 s so far), still here
visit opened: person weighbridge-P000005, since 2026-12-03 06:58:30Z (1 s so far), still here
visit closed: car weighbridge-V000021, 2026-12-03 06:05:00Z to 06:59:05Z (54 min 5 s), not complete
visit updated: person weighbridge-P000005, since 2026-12-03 06:58:30Z (1 min 25 s so far), still here
visit updated: semi-trailer weighbridge-V000027, since 2026-12-03 06:52:00Z (8 min so far), still here
```

When the connection breaks, it is opened again where it was: no message is missing and none comes twice.
When the unit itself no longer holds what came in between, a `gap` message says so. The loop goes on until you leave it or
`ctx` ends.

## Tests without a unit

```go
func TestCars(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"type": "car"}))
	yard, err := pdiggeroutdoors.NewYard("http://fake", fake.Options())
	if err != nil {
		t.Fatal(err)
	}
	visits, err := yard.Visits(context.Background(), nil)
	if err != nil || *visits[0].Type() != "car" {
		t.Error(visits, err)
	}
}
```

## Read on

| Page | What |
|---|---|
| [Start here](docs/tutorials/00-start-here.md) | the unit, its words, the first call |
| [Simple mode](docs/tutorials/01-simple-mode.md) | every call of `Yard` |
| [Advanced mode](docs/tutorials/02-advanced-mode.md) | the client |
| [Live and history](docs/tutorials/03-live-and-history.md) | none missing and none twice; files |
| [Several cameras](docs/tutorials/04-several-cameras.md) | one record from several views |
| [examples/](examples/README.md) | small programs to start from |
| [spec/SDK-DESIGN.md](spec/SDK-DESIGN.md) | the contract, the same in all four languages |
| [TESTING.md](TESTING.md) | how it is tested |

Apache-2.0 licence. The same SDK exists in Python, TypeScript and Rust, and writes the same words.

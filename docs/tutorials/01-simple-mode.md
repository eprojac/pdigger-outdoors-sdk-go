# Simple mode

One object, plain calls. Every call takes a context first and its options last; `nil` is no options. Every result has
`Describe()` and `ToMap()`.

## What is there

```go
ctx := context.Background()
yard := must(pdiggeroutdoors.NewYard("", nil)) // must is in "Start here"
defer yard.Close()

now := must(yard.Now(ctx, &pdiggeroutdoors.NowOptions{Place: "weighbridge"}))
fmt.Println(now.Vehicles, now.People)
then := must(yard.At(ctx, "2026-12-03T05:33:20Z", &pdiggeroutdoors.NowOptions{Place: "weighbridge"}))
fmt.Println(then.Describe())
```

```text
1 1
weighbridge, 2026-12-03 05:33:20Z, from history: 1 vehicle, 1 person
  person weighbridge-P000003, standing for 10 s, on Scale, seen by cam-a and cam-b
  semi-trailer weighbridge-V000017, standing for 1 min 40 s, on Scale, 50-75 % full, seen by cam-a and cam-b
```

With one place only, you need not name it. `At` takes a time, or words: `"-15m"` is 15 minutes before the newest data.

`Watch` tells you about once a second, for as long as you read. This waits until a person is there:

```go
for now, err := range yard.Watch(ctx, &pdiggeroutdoors.NowOptions{Place: "weighbridge"}) {
	if err != nil {
		log.Fatal(err)
	}
	if now.People > 0 {
		fmt.Println(now.Describe())
		break
	}
}
```

```text
weighbridge, 2026-12-03 07:00:00Z, live: 1 vehicle, 1 person
  semi-trailer weighbridge-V000027, standing for 7 min 38 s, on Scale, 25-50 % full, about 12 block trays, seen by cam-a and cam-b
  person weighbridge-P000005, standing for 50 s, seen by cam-b
```

## Visits

```go
latest := must(yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{
	Place: "weighbridge",
	Last:  "75m",
	Kind:  "all",
	Limit: pdiggeroutdoors.Ptr(3),
}))
for _, report := range latest {
	fmt.Println(report.Describe())
}
```

```text
forklift weighbridge-V000026, 2026-12-03 06:40:00Z to 06:40:59Z (1 min), complete
  load: covered when it came, not known when it left
  cargo: other cargo
  seen by 1 camera: cam-b
semi-trailer weighbridge-V000027, since 2026-12-03 06:52:00Z (8 min so far), still here
  looks: white cab, silver body, 1 trailer
  load: 25-50 % full when it came (84 % sure)
  cargo: about 12 block trays
  standing since 06:52:22Z on Scale, whole vehicle on it
  seen by 2 cameras: cam-a, cam-b
  so far in doubt: a camera that saw it did not fit the others
person weighbridge-P000005, since 2026-12-03 06:58:30Z (1 min 25 s so far), still here
  looks: no hard hat
  standing since 06:59:10Z
  seen by 1 camera: cam-b
```

`Visits` gives vehicles; ask for `Kind: "person"` or `Kind: "all"`. The stretch of time is one of these:

| Say | Means |
|---|---|
| `Last: "2h"` | the last two hours (`s`, `m`, `h`, `d`) |
| `Day: "2026-11-06"` | that day (UTC) |
| `Since: ...`, `Until: ...` | from a time, to a time |
| nothing | everything the unit has |

A time is a text (`"2026-11-06T09:00:00Z"`, `"2026-11-06"`, `"-2h"`), `pdiggeroutdoors.Time(t)` for a `time.Time`,
`pdiggeroutdoors.Date(t)` for its day, or `pdiggeroutdoors.Epoch(seconds)`. A text without a time zone counts as UTC. A
`time.Time` knows its zone: `pdiggeroutdoors.Time(time.Now())` is right as it is.

More filters: `Stream`, `Type` (`"semi_trailer"`, `"wheel_loader"`, ...), `Load` (`"loaded"`, `"empty"`, `"covered"`,
`"hidden"`), `Zone` (only those that were in that zone, such as `"scale"`), `State` (`"open"`, `"closed"`, `"merged"`),
`Complete`, `MinS` (at least so many seconds), and `Limit` (only the newest so many). `Type: "none"` and `Load: "none"`
mean: not known. An empty text means: not given. The visits come oldest first.

A report has the facts too:

```go
report := must(yard.Visit(ctx, "weighbridge-V000017"))
fmt.Println(report.Noun(), "|", report.Start(), "|", pdiggeroutdoors.Or(report.DurationS(), 0))
came, left := pdiggeroutdoors.Or(report.LoadCame(), "not known"), pdiggeroutdoors.Or(report.LoadLeft(), "not known")
change, sure := pdiggeroutdoors.Or(report.LoadChange(), "not known"), pdiggeroutdoors.Or(report.LoadSure(), 0)
fmt.Println(came, "->", left, "|", change, "|", sure)
fmt.Println(report.Cameras(), report.Complete(), report.Why())
```

```text
semi-trailer | 2026-12-03 05:31:20.25 +0000 UTC | 161.8
50-75 % full -> empty | unloaded_here | 0.81
[cam-a cam-b] true []
```

What may not be known is a pointer, and `nil` when it is not known. `pdiggeroutdoors.Or(report.LoadCame(), "not known")`
gives the value, or your words; `pdiggeroutdoors.Ptr(3)` makes a pointer for an option.

`ToMap()` is a flat row for a table; `report.Visit` is all the unit sent.

## Complete, or not

A visit is **complete** when it has ended and nothing about it is in doubt. Otherwise the report says why not. A `note` is
only good to know: a complete visit can have one.

```go
for _, id := range []string{"weighbridge-V000022", "weighbridge-V000019"} {
	report := must(yard.Visit(ctx, id))
	lines := strings.Split(report.Describe(), "\n")
	fmt.Println(report.Complete(), lines[len(lines)-1])
}
```

```text
false   not complete because: a camera that saw it did not fit the others; it was last seen inside, not at an edge of the view
true   note: only one camera saw it where two should
```

## Many in a few lines

```go
all := must(yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Place: "weighbridge"}))
fmt.Println(all.Summary().Describe())
```

```text
10 visits (10 vehicles), 2026-12-03 05:31:20Z to 06:59:05Z
9 finished (5 complete, 4 not complete), 1 still here
types: 4 semi-trailers, 1 car, 1 forklift, 1 pickup truck, 1 straight truck, 1 wheel loader, 1 not known
loads: 4 loaded, 1 covered, 1 not visible, 1 not known
load changes: 1 loaded here, 1 unloaded here, 1 no change, 3 not known
stay: 10 min 21 s on average, 54 min 5 s at most (weighbridge-V000021)
stops: 10, 31 min 5 s in all (6 on Scale, 2 on Queue)
cameras: cam-b 8, cam-a 6, cam-c 3
places: weighbridge 10
not complete: 2 because its type is not sure; 1 because a camera that saw it did not fit the others; 1 because it was already inside when it was first seen; 1 because it was out of sight for over 10 s; 1 because its load could not be read; 1 because it was last seen inside, not at an edge of the view; 1 because the stream ended while it was there
```

## Counts and events

```go
counts := must(yard.Counts(ctx, &pdiggeroutdoors.CountsOptions{
	Place: "weighbridge",
	Since: "2026-12-03T05:00:00Z",
	Until: "2026-12-03T07:00:00Z",
}))
fmt.Println(counts.Describe())
events := must(yard.Events(ctx, &pdiggeroutdoors.EventsOptions{
	Visit: "weighbridge-V000017",
	Limit: pdiggeroutdoors.Ptr(4),
}))
fmt.Println(events.Describe())
```

```text
weighbridge, vehicles, 2026-12-03 05:00:00Z to 07:00:00Z: 10 came, 9 left, stay 10 min 21 s on average, 54 min 5 s at most
  types: 4 semi-trailers, 1 car, 1 forklift, 1 pickup truck, 1 straight truck, 1 wheel loader, 1 not known
  loads: 4 loaded, 1 covered, 1 not visible, 1 not known
  2026-12-03 05:00:00Z to 06:00:00Z: 3 came, 2 left
  2026-12-03 06:00:00Z to 07:00:00Z: 7 came, 7 left
2026-12-03 05:33:50Z weighbridge-V000017 crossed Barrier (left to right)
2026-12-03 05:33:51Z weighbridge-V000017 crossed the line of cam-b (right to left)
2026-12-03 05:34:02Z weighbridge-V000017 was unloaded here
2026-12-03 05:34:02Z weighbridge-V000017 left after 2 min 42 s
```

`came` counts the visits that began in that time, `left` those that ended. That includes vehicles that were already there
at the start, were lost from view, or were still there when the recording or the unit stopped.

## One place, one camera

```go
scale := yard.Place("weighbridge")
roof := yard.Stream("cam-c")
there, seen := must(scale.Visits(ctx, nil)), must(roof.Visits(ctx, nil))
fmt.Println(len(there), "visits at the place,", len(seen), "of them seen by cam-c")
```

```text
10 visits at the place, 3 of them seen by cam-c
```

## Pictures and files

```go
picture := must(yard.Picture(ctx, &pdiggeroutdoors.PictureOptions{Stream: "cam-a"}))
if err := picture.Save("now.jpg"); err != nil {
	log.Fatal(err)
}
picture = must(yard.Picture(ctx, &pdiggeroutdoors.PictureOptions{Visit: "weighbridge-V000017", When: "arrived"}))
if err := picture.Save("truck.jpg"); err != nil {
	log.Fatal(err)
}
saved := must(yard.Save(ctx, "thursday.ndjson.gz", &pdiggeroutdoors.SaveOptions{Day: "2026-12-03"}))
fmt.Println(saved.Describe())
```

```text
saved 59 messages to thursday.ndjson.gz (visit 31, event 21, alignment 5, stream 2)
```

`pdiggeroutdoors.OpenReplay(ctx, "thursday.ndjson.gz", nil)` answers the same questions from the file, without the unit.

Next: [advanced mode](02-advanced-mode.md), or [live and history](03-live-and-history.md).

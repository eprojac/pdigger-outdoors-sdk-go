# Advanced mode

`OutdoorsClient` is for live messages, single cameras, raw data and recordings. It may be used from several goroutines at
the same time.

## Live messages

<!-- stored=63 -->
```go
ctx := context.Background()
unit := must(pdiggeroutdoors.NewClient("", nil)) // must is in "Start here"
defer unit.Close()
for message, err := range unit.Live(ctx, &pdiggeroutdoors.LiveOptions{Place: "weighbridge"}) {
	if err != nil {
		log.Print(err) // it ends the loop
		break
	}
	switch m := message.(type) {
	case *pdiggeroutdoors.VisitMessage:
		fmt.Println(pdiggeroutdoors.Or(m.Change, "told"), m.Visit.ID)
	case *pdiggeroutdoors.EventMessage:
		fmt.Println(m.Event.Kind, pdiggeroutdoors.Or(m.Event.Visit, ""))
	case *pdiggeroutdoors.NowMessage:
		fmt.Println(m.Now.Vehicles, "vehicles,", m.Now.People, "people")
	}
}
```

```text
2 vehicles, 0 people
2 vehicles, 1 people
1 vehicles, 0 people
0 vehicles, 0 people
opened weighbridge-P000005
1 vehicles, 0 people
closed weighbridge-V000021
updated weighbridge-P000005
updated weighbridge-V000027
1 vehicles, 1 people
```

| Message | When |
|---|---|
| `*VisitMessage` | a visit opened, changed, closed, or turned out to be part of another |
| `*EventMessage` | something happened |
| `*AlignmentMessage` | the cameras of a place fit together differently |
| `*StreamMessage` | a stream came up, went down or changed |
| `*NowMessage` | the newest picture of a place, about every second |
| `*GapMessage` | the unit no longer holds messages you asked for |

`Live` also takes `Stream`, `Kinds`, `Since` (stored messages from then on come first) and `LastID` (the number of the last
message you have). When the connection ends, it is opened again where it was.

A loop over live data goes on until you leave it, `ctx` ends, or the unit gives an error that trying again does not mend.
Such an error comes once, as the last of the loop.

## Wait for something

<!-- stored=20 -->
```go
message := must(unit.WaitFor(ctx, "left", &pdiggeroutdoors.WaitOptions{Place: "weighbridge", Timeout: time.Minute}))
fmt.Println(message.Describe())
```

```text
2026-12-03 05:34:02Z weighbridge-V000017 left after 2 min 42 s
```

`WaitFor` takes a kind of event or a kind of message. `WaitForFunc` takes a function that says whether a message fits.

## One camera

```go
options := &pdiggeroutdoors.FramesOptions{Since: "2026-12-03T06:57:00Z", Every: pdiggeroutdoors.Ptr(1.0)}
for frame, err := range unit.Streams.Frames(ctx, "cam-a", options) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(frame.G, frame.Time.Format(" 15:04:05.000"))
	for _, o := range frame.Objects {
		fmt.Print(", ", pdiggeroutdoors.Or(o.Label, "object"), " ", pdiggeroutdoors.Or(o.Mode, ""))
	}
	fmt.Println()
	if frame.G > 26350 {
		break
	}
}
newest := &pdiggeroutdoors.PacketsOptions{Since: "2026-12-03T06:57:03.5Z"}
for packet, err := range unit.Streams.Packets(ctx, "cam-a", newest) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(packet["schema"], packet["g"])
	break
}
```

```text
26341 06:57:00.040, Semi + trailer(s) held
26346 06:57:01.040, Semi + trailer(s) observed
26351 06:57:02.040, Semi + trailer(s) observed, Person observed
om1l1 26359
```

Stored frames come first, then the live ones. When the connection breaks, the frames in between are read from the unit's
history. Leaving the loop closes the connection.

## Every operation

`unit.API` has one method for each operation of the unit's API, with typed results:

```go
first := &pdiggeroutdoors.ListVisitsParams{Place: "weighbridge", Kind: "vehicle", Limit: pdiggeroutdoors.Ptr(2)}
page := must(unit.API.ListVisits(ctx, first))
for _, visit := range page.Items {
	fmt.Println(visit.ID)
}
fmt.Println("more pages:", page.Next != nil)

filter := &pdiggeroutdoors.VisitFilter{
	Place:    "weighbridge",
	Complete: pdiggeroutdoors.Ptr(true),
	Limit:    pdiggeroutdoors.Ptr(2),
}
for visit, err := range unit.Visits(ctx, filter) { // all pages
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(visit.ID, pdiggeroutdoors.Or(visit.Type, "not known"), pdiggeroutdoors.Or(visit.DurationS, 0))
}

path := must(unit.Path(ctx, "weighbridge-V000017", nil))
fmt.Print(pdiggeroutdoors.Or(path.Units, "no units"))
for _, p := range path.Points {
	if p.X != nil && p.Y != nil {
		fmt.Printf(" (%.1f, %.1f)", *p.X, *p.Y)
	}
}
fmt.Println()
```

```text
weighbridge-V000017
weighbridge-V000018
more pages: true
weighbridge-V000017 semi_trailer 161.8
weighbridge-P000003 human 64.4
m (0.0, 0.0) (1.0, 0.0)
```

Every object keeps what the unit sent in `Raw`, with fields this SDK does not know.

## Record

```go
saved := must(unit.Record(ctx, "live.ndjson", &pdiggeroutdoors.RecordOptions{
	Messages: pdiggeroutdoors.Ptr(5),
	Since:    "-1h",
}))
fmt.Println(saved.Describe())
```

```text
saved 5 messages to live.ndjson (now 3, event 1, visit 1)
```

`RecordOptions{Duration: time.Minute}` records for a minute. Unlike `Save`, it keeps the `now` pictures too.

## Several things at once

```go
places := must(unit.API.ListPlaces(ctx))
nows := make([]*pdiggeroutdoors.Now, len(places))
var all sync.WaitGroup
for i, place := range places {
	all.Add(1)
	go func() {
		defer all.Done()
		nows[i] = must(unit.API.GetNow(ctx, place.ID, nil))
	}()
}
all.Wait()
for _, now := range nows {
	fmt.Println(now.Place, now.Vehicles)
}
```

```text
weighbridge 1
loading-yard 1
north-gate 0
```

Options of `NewYard` and `NewClient`: `Token` (a bearer token), `Timeout`, `StreamTimeout`, `Retries`, `Headers`,
`Transport`, `Logger`.

Next: [live and history](03-live-and-history.md).

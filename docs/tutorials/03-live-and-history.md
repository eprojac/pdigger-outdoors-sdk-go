# Live and history

## One report for every visit

`Follow` gives a report when a visit has ended. It goes on for as long as you read.

<!-- stored=55 -->
```go
ctx := context.Background()
yard := must(pdiggeroutdoors.NewYard("", nil)) // must is in "Start here"
defer yard.Close()
for report, err := range yard.Follow(ctx, &pdiggeroutdoors.FollowOptions{Place: "weighbridge", Since: "-30m"}) {
	if err != nil {
		log.Print(err) // it ends the loop
		break
	}
	line, _, _ := strings.Cut(report.Describe(), "\n")
	fmt.Println(line)
}
```

```text
straight truck weighbridge-V000019, 2026-12-03 05:50:00Z to 06:00:40Z (10 min 40 s), complete
pickup truck weighbridge-V000020, 2026-12-03 06:02:30Z to 06:03:12Z (42 s), complete
wheel loader weighbridge-V000022, 2026-12-03 06:10:00Z to 06:22:00Z (12 min), not complete
vehicle weighbridge-V000023, 2026-12-03 06:25:00Z to 06:25:15Z (15 s), not complete
semi-trailer weighbridge-V000025, 2026-12-03 06:29:56Z to 06:35:00Z (5 min 4 s), not complete
forklift weighbridge-V000026, 2026-12-03 06:40:00Z to 06:40:59Z (1 min), complete
car weighbridge-V000021, 2026-12-03 06:05:00Z to 06:59:05Z (54 min 5 s), not complete
```

With `Since` the stored visits come first, then the live ones. **None is missing and none comes twice**, also when the
network breaks, the unit starts anew, or a visit ends in the very moment between stored and live:

1. The SDK notes the newest number of the unit's log.
2. It reads the stored visits.
3. It goes on live from that number. What ended meanwhile comes in both, and is reported once.
4. After a break it goes on from the last number it has. When the unit no longer holds those messages, the SDK reads
   the stored visits again.

There is one exception. A recording that was only partly played when the unit stopped is played again from its beginning:
its visits come again with new ids, and the old ids are gone. Live cameras are not affected.

After your own program starts anew, give as `Since` two minutes before the `End()` of the last report you had, and pass
over the ids you know. Visits do not close in the order they end: one that ended a little earlier can come later.

## A moment of the past

```go
then := must(yard.At(ctx, "2026-12-03T05:33:20Z", &pdiggeroutdoors.NowOptions{Place: "weighbridge"}))
fmt.Println(then.Describe())
```

```text
weighbridge, 2026-12-03 05:33:20Z, from history: 1 vehicle, 1 person
  person weighbridge-P000003, standing for 10 s, on Scale, seen by cam-a and cam-b
  semi-trailer weighbridge-V000017, standing for 1 min 40 s, on Scale, 50-75 % full, seen by cam-a and cam-b
```

`from history` says that this is what the unit stored, not what it sees now.

## Days that were recorded earlier

A unit can also hold days that were filmed before. They are streams of kind `recording`:

```go
old := yard.Stream("yard-a")
fmt.Println(must(old.Streams(ctx)).Describe())
day := &pdiggeroutdoors.VisitsOptions{Day: "2026-10-27", Limit: pdiggeroutdoors.Ptr(1)}
fmt.Println(must(old.Visits(ctx, day)).Describe())
```

```text
yard-a (Loading yard): recording at loading-yard, stored, data 2026-10-27 05:59:06Z to 17:59:06Z, 4 visits, times are nominal
skid-steer loading-yard-V000004, 2026-10-27 16:35:00Z to 16:35:03Z (3 s), complete
  load: 10 % full (66 % sure)
  seen by 1 camera: yard-a
  times are nominal: the clock of yard-a is not verified
```

**Times are nominal** means: nobody could check the camera's clock. Order and durations are right, the time of day may
be off.

A place whose streams are all recordings ends with its data: what is there "now" is what was there at its newest data,
and it says `from history`. A unit that plays recordings in place of cameras (for a test or a demo) says `from history`
too, even while they play: the pictures come from a file, not from a camera.

## Files

```go
saved := must(yard.Save(ctx, "weighbridge.ndjson.gz", &pdiggeroutdoors.SaveOptions{Place: "weighbridge"}))
fmt.Println(saved.Describe())
```

```text
saved 53 messages to weighbridge.ndjson.gz (visit 27, event 20, alignment 4, stream 2)
```

```go
replay := must(pdiggeroutdoors.OpenReplay(ctx, "weighbridge.ndjson.gz", nil))
fmt.Println(must(replay.Now(ctx, nil)).Describe())
fmt.Println(must(replay.Counts(ctx, &pdiggeroutdoors.CountsOptions{Bucket: "day"})).Describe())
```

```text
weighbridge, 2026-12-03 07:00:00Z, from history: 1 vehicle, 1 person
  person weighbridge-P000005, standing for 50 s, last seen 06:59:55Z
  semi-trailer weighbridge-V000027, standing for 7 min 38 s, on Scale, 25-50 % full, about 12 block trays, seen by cam-a and cam-b
all places, vehicles, 2026-12-03 05:00:09Z to 07:00:00Z: 10 came, 9 left, stay 10 min 21 s on average, 54 min 5 s at most
  types: 4 semi-trailers, 1 car, 1 forklift, 1 pickup truck, 1 straight truck, 1 wheel loader, 1 not known
  loads: 4 loaded, 1 covered, 1 not visible, 1 not known
```

In a recording, "now" is its end. `Save` takes every visit of the time you ask for as the unit has it now, also when the
visit went on after that time. A file of a stretch of time answers for that time; other times are `no_data`. A file that
was saved without one knows a place only from its first to its last visit or event.
A file also knows only when each camera first and last saw a visit, not when it lost sight of it in between. So narrowed to
one camera, a file can list a vehicle at a moment when the unit says that camera did not see it.

A file is lines of JSON (`om3-record-1`): a header, then a message a line. It can come from `Yard.Save`, from
`OutdoorsClient.Record`, or from the unit's own `/api/v3/export`.

A function that takes a `Source` works with both a `Yard` and a `Replay`.

Next: [several cameras](04-several-cameras.md).

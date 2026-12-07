package pdiggeroutdoors

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNames(t *testing.T) {
	place, err := readPlace(object(t, `{"id": "p", "zones": [{"id": "z", "name": "Zone"}, {"id": "y"}, {"id": "x", "name": ""}],
		"gates": [{"id": "g", "name": "Gate"}, {"id": "h"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var streams []*Stream
	for id, clock := range map[string]string{"a": `{"verified": true}`, "b": `{"verified": false}`, "c": `{}`, "d": "null"} {
		s, err := readStream(object(t, `{"id": "`+id+`", "clock": `+clock+`}`))
		if err != nil {
			t.Fatal(err)
		}
		streams = append(streams, s)
	}
	n := NamesOf([]*Place{place}, streams)
	p, q := "p", "q"
	is(t, "a zone", n.Zone(&p, "z"), "Zone")
	is(t, "without a name", n.Zone(&p, "y"), "y")
	is(t, "with an empty one", n.Zone(&p, "x"), "x")
	is(t, "of another place", n.Zone(&q, "z"), "z")
	is(t, "a gate", n.Gate(&p, "g"), "Gate")
	is(t, "without a name", n.Gate(&p, "h"), "h")
	is(t, "of no place", n.Gate(nil, "g"), "g")
	sameData(t, "clocks", slices.Collect(maps.Keys(n.Unverified)), []string{"b"})
	var none *Names
	is(t, "no names", none.Zone(&p, "z")+none.Gate(&p, "g"), "zg")
	is(t, "no names", none.nominal("b"), false)
}

func TestAStopTakesTheWholeVehicleFromTheLongestStay(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:00:00Z",
		"stops": [{"start": "2026-12-03T05:00:10Z", "end": "2026-12-03T05:00:50Z", "duration_s": 40, "zone": "z"}],
		"zones": [{"zone": "z", "start": "2026-12-03T05:00:00Z", "end": "2026-12-03T05:00:30Z", "whole": false},
			{"zone": "z", "start": "2026-12-03T05:00:35Z", "end": "2026-12-03T05:01:00Z", "whole": true}]}`)
	is(t, "whole", *wholeVehicle(v, &v.Stops[0]), false)
}

func codes(doubts []Doubt) string {
	var out []string
	for _, d := range doubts {
		out = append(out, d.Code)
	}
	return strings.Join(out, " ")
}

func TestDoubtsAndNotes(t *testing.T) {
	for _, c := range []struct{ state, complete, codes, why, notes string }{
		{"closed", "true", "gap stitched", "", "gap stitched"},
		{"closed", "false", "stitched gap merged load_not_sure", "gap load_not_sure", "stitched merged"},
		{"closed", "false", "one_camera merged", "one_camera merged", ""},
		{"closed", "false", "still_here", "still_here", ""},
		{"closed", "null", "one_camera", "", "one_camera"},
		{"closed", "null", "one_camera gap", "gap", "one_camera"},
		{"open", "false", "still_here stitched", "", "stitched"},
		{"open", "false", "still_here gap stitched", "gap", "stitched"},
		{"merged", "false", "merged", "merged", ""},
		{"closed", "null", "pieces", "", "pieces"},
		{"closed", "null", "lost_inside pieces", "lost_inside", "pieces"},
		{"open", "false", "still_here pieces", "", "pieces"},
	} {
		var doubts []map[string]string
		for _, code := range strings.Fields(c.codes) {
			doubts = append(doubts, map[string]string{"code": code})
		}
		sent, _ := json.Marshal(doubts)
		v := visitFrom(t, `{"id": "v", "state": "`+c.state+`", "start": "2026-12-03T05:31:20Z", "complete": `+c.complete+
			`, "doubts": `+string(sent)+`}`)
		why, notes := visitDoubts(v)
		is(t, c, codes(why), c.why)
		is(t, c, codes(notes), c.notes)
		r := &VisitReport{Visit: v}
		sameData(t, c, r.Notes(), doubtWords(notes))
		sameData(t, c, r.ToMap()["notes"], append([]string{}, r.Notes()...))
		is(t, c, r.Complete(), c.complete == "true" || c.complete == "null" && c.why == "")
		is(t, c, strings.Contains(r.Describe(), "note: "), c.notes != "" && c.state != "merged")
		is(t, c, strings.Contains(r.Describe(), "not complete because: "), c.why != "" && c.state == "closed")
	}
}

func TestNotesThatTheUnitSendsByThemselves(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:31:20Z",
		"doubts": [{"code": "gap"}, {"code": "stitched"}],
		"notes": [{"code": "stitched", "text": "again"}, {"code": "one_camera"}, {"text": "no code"}, "merged"]}`)
	r := &VisitReport{Visit: v}
	is(t, "notes", codes(v.Notes), "stitched one_camera")
	sameData(t, "why", r.Why(), []string{"it was out of sight for over 10 s"})
	sameData(t, "notes", r.Notes(),
		[]string{"two stretches were joined by place and look", "only one camera saw it where two should"})
	sameData(t, "doubts", r.ToMap()["doubts"], []string{"gap", "stitched"})
	is(t, "the same", codes(r.Doubts()), "gap stitched")
	r.Visit = visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:31:20Z",
		"notes": [{"code": "one_camera", "text": "its own words"}]}`)
	is(t, "complete", r.Complete() && len(r.Why()) == 0, true)
	sameData(t, "its own words", r.Notes(), []string{"its own words"})
}

func TestTheLoadOfEachTrailer(t *testing.T) {
	trailers := func(rows string) string { return `{"state": "loaded", "per_trailer": [` + rows + `]}` }
	for _, c := range []struct{ load, said string }{
		{"null", ""},
		{`{"state": "loaded", "band": [50, 75]}`, ""},
		{trailers(`{"position": "front", "state": "loaded", "band": [50, 75]}, {"position": "rear", "state": "loaded", "band": [50, 75]}`), ""},
		{trailers(`{"position": "front", "state": "empty", "band": [0, 10]}, {"position": "rear", "state": "empty"}`), ""},
		{trailers(`{"position": "front", "state": "loaded", "band": [50, 75]}`), ""},
		{trailers(`{"position": "front", "state": "hidden"}`), ""},
		{trailers(`{"position": "front", "state": "loaded", "band": [50, 75]}, {"position": "rear", "state": "hidden"}`),
			"front trailer 50-75 % full; rear trailer not visible"},
		{trailers(`{"position": "front", "state": "hidden"}, {"position": "rear", "state": "hidden"}`),
			"front trailer not visible; rear trailer not visible"},
		{trailers(`{"position": "front", "state": "loaded", "band": [75, 100]}, {"position": "rear", "state": "loaded", "band": [50, 75]}`),
			"front trailer 75-100 % full; rear trailer 50-75 % full"},
		{trailers(`{"position": "front", "state": "covered"}, {"position": "rear", "state": null}`),
			"front trailer covered; rear trailer not known"},
		{trailers(`{"position": "front", "state": ""}, {"position": "rear", "state": "empty"}`),
			"front trailer not known; rear trailer empty"},
		{trailers(`5, {"state": "loaded"}, {"position": "front", "state": "hidden"}, {"position": "rear", "state": "empty"}`),
			"front trailer not visible; rear trailer empty"},
	} {
		v := visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:31:20Z", "load": `+c.load+`}`)
		is(t, c.load, trailerWords(v.Load), c.said)
		want := []string{}
		if c.said != "" {
			want = []string{"  load by trailer: " + c.said}
		}
		got := []string{}
		for _, line := range strings.Split(v.Describe(), "\n") {
			if strings.HasPrefix(line, "  load by trailer: ") {
				got = append(got, line)
			}
		}
		sameData(t, c.load, got, want)
	}
}

func TestRigsInPieces(t *testing.T) {
	file := func(name string) map[string]any {
		b, err := os.ReadFile(filepath.Join("fixtures", "api", name))
		if err != nil {
			t.Fatal(err)
		}
		return object(t, string(b))
	}
	page := file("visits-pieces.json")
	var reports []*VisitReport
	for _, item := range page["items"].([]any) {
		v, err := readVisit(item)
		if err != nil {
			t.Fatal(err)
		}
		reports = append(reports, &VisitReport{Visit: v})
	}
	is(t, "how many", len(reports), 3)
	var rows [][]string
	for _, r := range reports {
		var row []string
		for _, l := range r.Visit.Load.PerTrailer {
			row = append(row, l.Position+" "+Or(l.State, "-")+" "+Or(l.Text, "-"))
		}
		rows = append(rows, row)
	}
	sameData(t, "each trailer", rows, [][]string{
		{"front empty empty", "rear empty empty"},
		{"front loaded loaded, about 50-75 % full", "rear hidden load not visible from here"},
		{"front covered covered", "rear - load not established"},
	})
	is(t, "a band", *reports[1].Visit.Load.PerTrailer[0].Band, [2]float64{50, 75})
	is(t, "no band", reports[1].Visit.Load.PerTrailer[1].Band == nil, true)
	sameData(t, "as sent", reports[1].Visit.Load.PerTrailer[1].ToMap(),
		page["items"].([]any)[1].(map[string]any)["load"].(map[string]any)["per_trailer"].([]any)[1])
	is(t, "complete", fmt.Sprint(reports[0].Complete(), reports[1].Complete(), reports[2].Complete()), "true false true")
	sameData(t, "its own words", reports[1].Notes(), []string{doubtText["pieces"]})
	sameData(t, "why", reports[1].Why(), []string{"it was last seen inside, not at an edge of the view"})
	sameData(t, "lines", strings.Split(reports[1].Describe(), "\n")[2:4], []string{
		"  load: 50-75 % full (no change, 88 % sure)",
		"  load by trailer: front trailer 50-75 % full; rear trailer not visible",
	})
	is(t, "a load", *reports[1].Load(), "50-75 % full")
	is(t, "no line", strings.Contains(reports[0].Describe(), "load by trailer"), false)
	older, err := readVisit(file("visit.json"))
	if err != nil {
		t.Fatal(err)
	}
	is(t, "an older unit", older.Load != nil && older.Load.PerTrailer == nil, true)
}

func TestTheLoadsOfASummary(t *testing.T) {
	n := 0
	report := func(load, change, more string) *VisitReport {
		n++
		return &VisitReport{Visit: visitFrom(t, fmt.Sprintf(`{"id": "v%d", "kind": "vehicle", "type": "semi_trailer",
			"state": "closed", "start": "2026-12-03T05:31:20Z", "load": %s, "load_change": %s %s}`, n, load, change, more))}
	}
	s := Summarize([]*VisitReport{
		report(`{"state": "loaded"}`, `"loaded_here"`, ""),
		report(`{"state": "empty"}`, `"unloaded_here"`, ""),
		report(`{"state": "loaded"}`, `"none"`, ""),
		report(`{"state": "hidden"}`, `"odd_change"`, ""),
		report("null", "null", ""), // a semi-trailer whose load nobody saw
		report(`{"state": ""}`, "null", ""),
		report(`{"state": "covered"}`, "null", `, "state": "open"`), // still here: nobody knows yet what changes
		report("null", "null", `, "type": "car"`),                   // no load to ask for
		report(`{"state": "empty"}`, "null", `, "type": "car"`),
		report(`{"state": "loaded"}`, "null", `, "type": null`),
		report("null", "null", `, "kind": "person", "type": "human"`),
		report(`{"state": "loaded"}`, `"loaded_here"`, `, "state": "merged"`),
	})
	sameData(t, "loads", s.Loads, map[string]int{"loaded": 3, "empty": 2, "hidden": 1, "unknown": 2, "covered": 1})
	changes := map[string]int{"loaded_here": 1, "unloaded_here": 1, "none": 1, "unknown": 5}
	sameData(t, "changes", s.LoadChanges, changes)
	said := strings.Split(s.Describe(), "\n")
	is(t, "loads", said[3], "loads: 3 loaded, 2 empty, 1 covered, 1 not visible, 2 not known")
	is(t, "changes", said[4], "load changes: 1 loaded here, 1 unloaded here, 1 no change, 5 not known")
	sameData(t, "as data", s.ToMap()["load_changes"], changes)
	sameData(t, "as JSON", s, s.ToMap())
}

// TestSumsAreMadeInOneWay checks that numbers are added one after the other: 61.049 and not 61.05, as in every language.
func TestSumsAreMadeInOneWay(t *testing.T) {
	lengths := []float64{7.781, 28.4343, 10.5093, 14.3249}
	var stops []string
	var stays []*VisitReport
	for n, s := range lengths {
		stops = append(stops, fmt.Sprintf(`{"start": "2026-12-03T05:32:00Z", "duration_s": %v}`, s))
		stays = append(stays, &VisitReport{Visit: visitFrom(t, fmt.Sprintf(`{"id": "v%d", "state": "closed",
			"start": "2026-12-03T05:00:00Z", "duration_s": %v}`, n, s))})
	}
	r := &VisitReport{Visit: visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:00:00Z",
		"stops": [`+strings.Join(stops, ", ")+`]}`)}
	is(t, "stops of a visit", r.StoppedS(), 61.049)
	is(t, "stops of all", Summarize([]*VisitReport{r}).StoppedS, 61.049)
	is(t, "the mean", *Summarize(stays).MeanS, 15.262)
}

func TestPicturesAndSummaries(t *testing.T) {
	is(t, "a picture", (&Picture{JPEG: []byte("x"), Source: "cam-a"}).Describe(), "picture of cam-a, 1 byte")
	is(t, "nothing", (&Summary{}).Describe(), "no visits")
	is(t, "kinds that are not known", (&Summary{Visits: 1, Closed: 1}).Describe(),
		"1 visit (kind not known)\n1 finished (0 complete, 1 not complete)")
}

func TestAVisitWithNamesOfZones(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "place": "p", "state": "closed", "start": "2026-12-03T05:00:00Z", "end": "2026-12-03T05:01:00Z",
		"gates": [{"gate": "g", "time": "2026-12-03T05:00:30Z"}]}`)
	names := &Names{Gates: map[NameKey]string{{"p", "g"}: "Barrier"}}
	is(t, "ids", strings.Contains(v.Describe(), "crossed g at"), true)
	is(t, "names", strings.Contains(v.DescribeWith(names), "crossed Barrier at"), true)
	row := (&VisitReport{v, names}).ToMap()["gates"].([]map[string]any)[0]
	is(t, "the row", fmt.Sprintln(row["gate"], row["gate_name"], row["time"], row["direction"]),
		"g Barrier 2026-12-03T05:00:30.000Z <nil>\n")
}

func TestTheRowOfAVisit(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "place": "p", "kind": "vehicle", "type": "straight_truck", "state": "closed",
		"start": "2026-12-03T05:00:00Z", "end": "2026-12-03T05:01:00Z", "trailers": 1, "colors": {"cab": "white", "body": "grey"},
		"cargo": {"kind": "block_trays", "count": 14, "fixed": true}, "person": {"hi_vis": true, "hard_hat": 0.2, "posture": "standing"},
		"stops": [{"start": "2026-12-03T05:00:10Z", "duration_s": 5, "zone": "scale"}, {"start": "2026-12-03T05:00:20Z"}],
		"zones": [{"zone": "scale", "start": "2026-12-03T05:00:05Z", "end": "2026-12-03T05:00:20Z", "whole": true},
			{"zone": "queue", "start": "2026-12-03T05:00:30Z", "end": "2026-12-03T05:00:40Z"}],
		"gates": [{"time": "2026-12-03T05:00:50Z", "direction": "left_to_right"}],
		"cameras": [{"stream": "cam-a"}, {"stream": "cam-b"}, {"stream": "cam-a"}]}`)
	names := &Names{Zones: map[NameKey]string{{"p", "scale"}: "Scale"}, Unverified: map[string]bool{"cam-b": true}}
	r := &VisitReport{v, names}
	row := r.ToMap()
	for key, want := range map[string]any{
		"trays": 14, "cab": "white", "body": "grey", "trailers": 1, "hi_vis": true, "hard_hat": false,
		"posture": "standing", "cargo": "14 block trays", "stopped_s": 5, "clock_verified": false,
		"cameras": []string{"cam-a", "cam-b"}, "noun": "straight truck", "end": "2026-12-03T05:01:00.000Z",
		"load": nil, "load_sure": nil, "text": r.Describe(), "duration_s": 60,
		"stops": []any{
			map[string]any{"start": "2026-12-03T05:00:10.000Z", "end": nil, "duration_s": 5, "zone": "scale",
				"zone_name": "Scale", "whole": true},
			map[string]any{"start": "2026-12-03T05:00:20.000Z", "end": nil, "duration_s": nil, "zone": nil,
				"zone_name": nil, "whole": nil},
		},
		"passes": []any{map[string]any{"start": "2026-12-03T05:00:30.000Z", "end": "2026-12-03T05:00:40.000Z",
			"duration_s": 10, "zone": "queue", "zone_name": "queue"}},
		"gates": []any{map[string]any{"gate": nil, "gate_name": nil, "time": "2026-12-03T05:00:50.000Z",
			"direction": "left_to_right"}},
	} {
		sameData(t, key, row[key], want)
	}
	sameData(t, "as JSON", r, row)
	sameData(t, "a list", Visits{r}, map[string]any{"items": []any{row}})
	sameData(t, "results", Results[*VisitReport]{r}, map[string]any{"items": []any{row}})
	is(t, "what it is", fmt.Sprintln(r.ID(), *r.Place(), *r.Kind(), *r.Type(), r.Noun(), r.State(), *r.DurationS(),
		r.StoppedS(), len(r.Stops()), len(r.Passes()), len(r.Gates()), r.Cameras(), r.ClockVerified(), *r.Cargo()),
		"v p vehicle straight_truck straight truck closed 60 5 2 1 1 [cam-a cam-b] false 14 block trays\n")
	is(t, "what is not known", r.Load() == nil && r.LoadCame() == nil && r.LoadLeft() == nil && r.LoadSure() == nil &&
		r.LoadChange() == nil, true)
	is(t, "times", iso(r.Start())+" "+iso(*r.End()), "2026-12-03T05:00:00.000Z 2026-12-03T05:01:00.000Z")
	other := &VisitReport{Visit: visitFrom(t, `{"id": "v", "state": "open", "start": "2026-12-03T05:00:00Z",
		"cargo": {"kind": "bulk", "count": 3}}`)}
	is(t, "no trays", other.ToMap()["trays"], nil)
	is(t, "no cargo", (&VisitReport{Visit: visitFrom(t, `{"id": "v", "state": "open", "start": "2026-12-03T05:00:00Z"}`)}).Cargo(), nil)
}

func TestStaysWithoutAnEnd(t *testing.T) {
	at := func(clock string) *time.Time { return parseTime("2026-12-03T" + clock + "Z") }
	stay := func(start, end string, whole bool) ZoneStay {
		z := ZoneStay{Zone: "scale", Start: *at(start), Whole: &whole}
		if end != "" {
			z.End = at(end)
		}
		return z
	}
	stop := func(start, end string) *Stop {
		s := &Stop{Start: *at(start), Zone: Ptr("scale")}
		if end != "" {
			s.End = at(end)
		}
		return s
	}
	for _, c := range []struct {
		zones []ZoneStay
		stop  *Stop
		want  bool
	}{
		// the one that overlaps the stop the longest
		{[]ZoneStay{stay("05:00:00", "05:00:10", false), stay("05:00:10", "05:01:00", true)}, stop("05:00:05", "05:00:30"), true},
		{[]ZoneStay{stay("05:00:00", "05:00:10", false), stay("05:00:10", "", true)}, stop("05:00:05", "05:00:30"), true},
		{[]ZoneStay{stay("05:00:00", "05:00:20", false), stay("05:00:20", "", true)}, stop("05:00:05", "05:00:30"), false},
		{[]ZoneStay{stay("05:00:00", "05:00:10", false), stay("05:00:10", "05:00:20", true)}, stop("05:00:08", ""), true},
		// two without an end overlap for longer than any other; of equal ones the first counts
		{[]ZoneStay{stay("05:00:00", "", true), stay("05:00:00", "", false)}, stop("05:00:08", ""), true},
		{[]ZoneStay{stay("05:00:00", "05:00:09", false), stay("05:00:00", "", true)}, stop("05:00:08", ""), true},
		{[]ZoneStay{stay("05:00:00", "05:30:00", false), stay("05:40:00", "", true)}, stop("05:10:00", ""), true},
		{[]ZoneStay{stay("05:00:00", "", true), stay("05:20:00", "05:50:00", false)}, stop("05:10:00", ""), true},
		{[]ZoneStay{stay("05:00:00", "05:30:00", true), stay("05:40:00", "05:59:00", false)}, stop("05:10:00", ""), true},
		{[]ZoneStay{stay("05:00:00", "05:10:00", true)}, stop("05:10:00", ""), true},
		{[]ZoneStay{stay("05:00:00", "05:15:00", false), stay("05:20:00", "", true)}, stop("05:10:00", "05:30:00"), true},
		{[]ZoneStay{stay("05:00:00", "05:21:00", false), stay("05:20:00", "", true)}, stop("05:10:00", "05:30:00"), false},
		{[]ZoneStay{stay("05:00:00", "05:20:00", false), stay("05:20:00", "", true)}, stop("05:10:00", "05:30:00"), false},
	} {
		is(t, c, *wholeVehicle(&Visit{Zones: c.zones}, c.stop), c.want)
	}
	is(t, "another zone", wholeVehicle(&Visit{Zones: []ZoneStay{stay("05:00:00", "", true)}},
		&Stop{Start: *at("05:00:00"), Zone: Ptr("queue")}) == nil, true)
	is(t, "before the stay", wholeVehicle(&Visit{Zones: []ZoneStay{stay("05:00:10", "", true)}},
		stop("05:00:00", "05:00:05")) == nil, true)
	is(t, "after the stay", wholeVehicle(&Visit{Zones: []ZoneStay{stay("05:00:00", "05:09:00", true)}},
		stop("05:10:00", "")) == nil, true)
}

func TestAZoneWithoutANameIsNone(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:00:00Z", "complete": true,
		"stops": [{"start": "2026-12-03T05:00:10Z", "end": "2026-12-03T05:00:50Z", "zone": ""}],
		"zones": [{"zone": "", "start": "2026-12-03T05:00:00Z", "end": "2026-12-03T05:00:30Z", "whole": true}]}`)
	_, rest, _ := strings.Cut(v.Describe(), "\n")
	is(t, "lines", rest, "  stopped 40 s")
	said := strings.Split(Summarize([]*VisitReport{{Visit: v}}).Describe(), "\n")
	is(t, "summary", strings.Join(said[2:], "\n"), "stops: 1, 40 s in all")
}

func TestWhatIsNowWithItsAge(t *testing.T) {
	for _, c := range []struct{ sent, want string }{
		{`"live": true`, "live"},
		{`"live": true, "age_s": 0.5`, "live"},
		{`"live": true, "age_s": 10`, "live"},
		{`"live": true, "age_s": 10.1`, "live, 10 s old"},
		{`"live": true, "age_s": 300`, "live, 5 min old"},
		{`"live": false, "age_s": 300`, "from history"},
		{`"live": false`, "from history"},
	} {
		n, err := readNow(object(t, `{"place": "p", "time": "2026-12-03T05:33:00Z", `+c.sent+`}`), nil)
		is(t, "error", err, nil)
		is(t, c.sent, n.Describe(), "p, 2026-12-03 05:33:00Z, "+c.want+": nothing there")
	}
}

// TestTypesThatAreNotKnown checks the keys that stand for "not known" among the types and loads that were counted.
func TestTypesThatAreNotKnown(t *testing.T) {
	for _, key := range []string{"", "null", "none", "None", "unknown"} {
		c, err := readCounts(object(t, `{"total": {"arrived": 3, "left": 0, "by_type": {"car": 2, "`+key+`": 1},
			"by_load": {"`+key+`": 2, "loaded": 1}}}`))
		is(t, "error", err, nil)
		said := strings.Split(c.Describe(), "\n")
		is(t, key, strings.Join(said[1:], ";"), "  types: 2 cars, 1 not known;  loads: 1 loaded, 2 not known")
	}
}

func TestTheEdgesOfTimes(t *testing.T) {
	for _, text := range []string{"2026-12-03T00:00:00+23:59", "2026-12-03T23:59:59-23:59", "2026-12-03T05:31:20-2300",
		"2026-12-03T05:31:20+0059", "2024-02-29T00:00"} {
		is(t, text, parseTime(text) != nil, true)
	}
	for _, text := range []string{"2026-12-03T00:00:00+24:00", "2026-12-03T00:00:00+00:60", "2026-12-03T24:00:00",
		"2026-12-03T00:60:00", "2026-12-03T00:00:60", "2026-12-03T00:00:00-24:00", "2023-02-29T00:00", "0000-12-03T00:00",
		"2026-00-03T00:00", "2026-13-03T00:00", "2026-12-00T00:00", "2026-11-31T00:00"} {
		is(t, text, parseTime(text) == nil, true)
	}
}

func TestTimesOfGo(t *testing.T) {
	east := time.Date(2026, 12, 3, 5, 31, 20, 250_999_999, time.FixedZone("", 2*3600))
	is(t, "Time", Time(east), "2026-12-03T03:31:20.250Z")
	is(t, "Date", Date(time.Date(2026, 11, 6, 0, 30, 0, 0, time.FixedZone("", 2*3600))), "2026-11-06")
	is(t, "Epoch", Epoch(1796275880.2505), "2026-12-03T05:31:20.251Z")
	for _, c := range []struct {
		when When
		why  string
	}{
		{Epoch(-1e12), ": epoch seconds are a number of at most 1e11 in size"},
		{Epoch(1.1e11), ": epoch seconds are a number of at most 1e11 in size"},
		{Epoch(0 / zero), ": epoch seconds are a number of at most 1e11 in size"},
		{Epoch(1 / zero), ": epoch seconds are a number of at most 1e11 in size"},
		{Epoch(-7e10), " (before year 1 or after year 9999): -70000000000"},
		{Epoch(-62135596800.001), " (before year 1 or after year 9999): -62135596800.001"},
		{Time(time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)), " (before year 1 or after year 9999): 0000-01-01T00:00:00Z"},
		{Time(time.Date(1, 1, 1, 0, 0, 0, 0, time.FixedZone("", 3600))),
			" (before year 1 or after year 9999): 0000-12-31T23:00:00Z"},
		{Time(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)), " (before year 1 or after year 9999): 10000-01-01T00:00:00Z"},
		{Time(time.Date(9999, 12, 31, 23, 0, 0, 0, time.FixedZone("", -3600))),
			" (before year 1 or after year 9999): 10000-01-01T00:00:00Z"},
		{Time(time.Unix(1<<60, 0)), " (before year 1 or after year 9999): 36534630048-05-13T13:56:16Z"},
	} {
		_, err := c.when.param("since")
		e := AsError(err)
		is(t, "what is no time", e.Code, CodeInvalidParam)
		is(t, "what is no time", e.Field, "since")
		is(t, "why", e.Message, "not a time"+c.why)
	}
	is(t, "seconds", secondsBetween(east, east.Add(1500*time.Millisecond)), 1.5)
	is(t, "the last moment", Time(time.Date(9999, 12, 31, 23, 59, 59, 999e6, time.UTC)), "9999-12-31T23:59:59.999Z")
	is(t, "the first", Time(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)), "0001-01-01T00:00:00.000Z")
	is(t, "in seconds", Epoch(-62135596800), "0001-01-01T00:00:00.000Z")
}

func TestTimesStayWithinTheCalendar(t *testing.T) {
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	is(t, "before", iso(shifted(day, -1500)), "2026-12-02T23:59:58.500Z")
	is(t, "the last time", iso(shifted(day, 1e15)), "9999-12-31T23:59:59.999Z")
	is(t, "the first time", iso(shifted(day, -1e15)), "0001-01-01T00:00:00.000Z")
	is(t, "rounded up", parseTime("9999-12-31T23:59:59.9995+05:00") == nil, true)
	is(t, "not rounded up", iso(*parseTime("9999-12-31T23:59:59.9994+05:00")), "9999-12-31T18:59:59.999Z")
	is(t, "east of the first time", parseTime("0001-01-01T00:00:00+00:01") == nil, true)
	is(t, "west of the last time", parseTime("9999-12-31T23:59:59-00:01") == nil, true)
}

var zero float64

func TestBytesThatAreNoText(t *testing.T) {
	for _, c := range []struct{ sent, want string }{
		{"ok ä", "ok ä"},
		{"\xff", "�"},
		{"a\xe2\x82b", "a�b"},
		{"\xe2\x82", "�"},
		{"\xf0\x9f\x98", "�"},
		{"\xc0\x80", "��"},
		{"\xe0\x80\x80", "���"},
		{"\xed\xa0\x80", "���"},
		{"\xf0\x80\x80\x80", "����"},
		{"\xf4\x90\x80\x80", "����"},
		{"\xf5x", "�x"},
		{"\xf0\x90\x80x\xe0\xa0x\xed\x9fx\xf4\x8fx", "�x�x�x�x"},
		{"\x80\xe2\x82\xac", "�€"},
	} {
		is(t, fmt.Sprintf("%q", c.sent), decodeUTF8([]byte(c.sent)), c.want)
	}
}

func TestEventStreamsThatAreNoText(t *testing.T) {
	events, err := newSSE().feed([]byte("data: \xff\n\n"))
	is(t, "data", err == nil && events[0].data == "�", true)
}

func TestLimitsOfEventStreams(t *testing.T) {
	for _, sent := range []string{"data: 12345678901", "data: 12345678901\n", "data: 1234\ndata: 1234\ndata: 1\n"} {
		p := newSSE()
		p.limit = 10
		_, err := p.feed([]byte(sent))
		e := AsError(err)
		is(t, sent, e != nil && e.Code == CodeDecode && strings.Contains(e.Message, "longer than 10 characters"), true)
	}
	p := newSSE()
	p.limit = 10
	events, err := p.feed([]byte("data: äöüß\n\ndata: 1\ndata: 23\ndata\n\n"))
	is(t, "characters count, not bytes", err == nil && len(events) == 2 && events[1].data == "1\n23\n", true)
}

// TestALineMayBeAsLongAsTheLimit checks it whether a line comes at once or in pieces, and whatever came before.
func TestALineMayBeAsLongAsTheLimit(t *testing.T) {
	const fits = "id:1\ndata:12345\n\nid:1\ndata:12345\n\n"
	for _, long := range []string{"data:123456\n", "id:1\ndata:123456", ":12345678901\n", "event:78901\n"} {
		for _, size := range []int{1, 2, 3, 7, 99} {
			p := newSSE()
			p.limit = 10
			read := func(text string) (events []sseEvent, err error) {
				for piece := range slices.Chunk([]byte(text), size) {
					some, err := p.feed(piece)
					if err != nil {
						return nil, err
					}
					events = append(events, some...)
				}
				return events, nil
			}
			what := fmt.Sprintf("%q in pieces of %d", long, size)
			events, err := read(fits)
			is(t, what, err, nil)
			is(t, what, len(events), 2)
			for _, e := range events {
				is(t, what, *e.id+" "+e.data, "1 12345")
			}
			_, err = read(long)
			e := AsError(err)
			is(t, what, e != nil && e.Message == "a line of the stream is longer than 10 characters", true)
		}
	}
}

// TestTheDataOfAnEventMayBeAsLongAsTheLimit checks that line feeds between data lines count, and that every event begins
// anew.
func TestTheDataOfAnEventMayBeAsLongAsTheLimit(t *testing.T) {
	for _, c := range []struct{ sent, data string }{
		{"data:1234\ndata:56789\n\n", "1234\n56789;"},
		{"data:1234\ndata\ndata:5678\n\n", "1234\n\n5678;"},
		{"data:1234\ndata:56789\n\ndata:1234\ndata:56789\n\n", "1234\n56789;1234\n56789;"},
		{"data:1234\ndata:5678\ndata:9\n", "decode: an event of the stream is longer than 10 characters"},
		{"data:1234\ndata\ndata:56789\n", "decode: an event of the stream is longer than 10 characters"},
	} {
		p := newSSE()
		p.limit = 10
		events, err := p.feed([]byte(c.sent))
		got := ""
		for _, e := range events {
			got += e.data + ";"
		}
		if err != nil {
			got = err.Error()
		}
		is(t, c.sent, got, c.data)
	}
}

func TestNothingNewInAnEventStream(t *testing.T) {
	p := newSSE()
	for _, c := range []struct{ sent, data string }{{"", ""}, {"data: x\r", ""}, {"", ""}, {"\ndata: y\r\n\r\n", "x\ny"}} {
		events, err := p.feed([]byte(c.sent))
		got := ""
		for _, e := range events {
			got += e.data
		}
		is(t, c.sent, err == nil && got == c.data, true)
	}
}

// TestLineEndsOfSeveralKindsInPieces checks them as they may come, one byte or two at a time.
func TestLineEndsOfSeveralKindsInPieces(t *testing.T) {
	p := newSSE()
	for _, c := range []struct{ sent, data string }{{"data: a\r", ""}, {"\n", ""}, {"\n", "a;"}, {"data: b\n", ""},
		{"\r", "b;"}, {"\n", ""}, {"\n", ""}} {
		events, err := p.feed([]byte(c.sent))
		is(t, c.sent, err, nil)
		got := ""
		for _, e := range events {
			got += e.data + ";"
		}
		is(t, c.sent, got, c.data)
	}
}

func TestASummaryOfNothing(t *testing.T) {
	s := Summarize(nil)
	is(t, "words", s.Describe(), "no visits")
	is(t, "nothing", s.First == nil && s.Last == nil && s.MeanS == nil && s.LongestS == nil && s.LongestID == nil, true)
}

// eventFrom is an event of a JSON text.
func eventFrom(t *testing.T, text string) *Event {
	t.Helper()
	e, err := readEvent(object(t, text), nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAnAlignmentIsOfThePlace(t *testing.T) {
	e := eventFrom(t, `{"time": "2026-12-03T05:32:00Z", "kind": "aligned", "place": "weighbridge", "stream": "cam-b", "data": {}}`)
	is(t, "words", e.Describe(), "2026-12-03 05:32:00Z weighbridge: cameras aligned")
}

// TestAnEventSaysWhatItsKindIsAbout checks that it says only that, whatever else it carries.
func TestAnEventSaysWhatItsKindIsAbout(t *testing.T) {
	for kind, says := range map[string]string{
		"arrived":        "v arrived",
		"left":           "v left after 1 min 5 s",
		"moving":         "v moved off from z after 1 min 10 s",
		"stopped":        "v stopped on z",
		"reversing":      "v is reversing",
		"entered":        "v entered z",
		"exited":         "v left z after 1 min 5 s",
		"crossed":        "v crossed g (a to b)",
		"load":           "v: load 5-10 % full (40 % sure)",
		"type":           "v is a van",
		"cargo":          "v carries stone trays, 3",
		"stream_up":      "stream s started (timeout)",
		"stream_down":    "stream s stopped (timeout)",
		"aligned":        "p: cameras only roughly aligned",
		"alignment_weak": "p: cameras only roughly aligned",
		"other_kind":     "v: other kind",
	} {
		e := eventFrom(t, `{"time": "2026-12-03T05:32:00Z", "kind": "`+kind+`", "place": "p", "visit": "v", "zone": "z",
			"gate": "g", "stream": "s", "data": {"seen": true, "duration_s": 65.0, "stopped_s": 70.0, "direction": "a_to_b",
			"type": "van", "load": {"state": "loaded", "band": [5, 10], "sure": 0.4}, "load_change": "none",
			"cargo": {"kind": "stone_trays", "count": 3}, "state": "weak", "reason": "timeout"}}`)
		is(t, kind, eventSentence(e), says)
	}
}

func TestALoadIsAsSureAsTheLessSureEnd(t *testing.T) {
	for _, c := range []struct{ came, left, sure string }{
		{"0.5", "null", ""}, {"null", "0.5", ""}, {"0.5", "0.4", ", 40 % sure"}, {"0.3", "0.4", ", 30 % sure"},
	} {
		end := func(sure string) string {
			return `{"load": {"state": "loaded", "band": [50, 75], "sure": ` + sure + `}}`
		}
		v := visitFrom(t, `{"id": "v", "kind": "vehicle", "type": "semi_trailer", "state": "closed", "complete": true,
			"start": "2026-12-03T05:31:20Z", "end": "2026-12-03T05:34:02Z", "arrived": `+end(c.came)+`,
			"left": `+end(c.left)+`, "load_change": "none"}`)
		is(t, c.came+" "+c.left, strings.Split(v.Describe(), "\n")[1], "  load: 50-75 % full (no change"+c.sure+")")
	}
}

func TestStopsWithoutALength(t *testing.T) {
	var stops []string
	for n, length := range []string{"null", "2", "3", "4", "null", "6"} {
		stops = append(stops, fmt.Sprintf(`{"start": "2026-12-03T05:0%d:00Z", "duration_s": %s}`, n, length))
	}
	v := visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:00:00Z", "complete": true,
		"stops": [`+strings.Join(stops, ", ")+`]}`)
	_, rest, _ := strings.Cut(v.Describe(), "\n")
	is(t, "lines", rest, "  standing since 05:02:00Z\n  standing since 05:03:00Z\n  standing since 05:05:00Z\n"+
		"  and 3 more stops, 2 s in all")
}

func TestAStopWithoutALengthIsShorterThanAny(t *testing.T) {
	for _, lengths := range []string{"null 0.5 2 3", "0.5 null 2 3", "0.5 2 3 null"} {
		var stops []string
		for n, length := range strings.Fields(lengths) {
			stops = append(stops, fmt.Sprintf(`{"start": "2026-12-03T05:0%d:00Z", "duration_s": %s}`, n, length))
		}
		v := visitFrom(t, `{"id": "v", "state": "closed", "start": "2026-12-03T05:00:00Z", "complete": true,
			"stops": [`+strings.Join(stops, ", ")+`]}`)
		is(t, lengths, strings.HasSuffix(v.Describe(), "\n  and 1 more stop, 0 s in all"), true)
	}
}

// TestOneCameraHasNothingToAlign checks that the streams are not listed then.
func TestOneCameraHasNothingToAlign(t *testing.T) {
	for state, lines := range map[string]int{"single": 1, "off": 1, "aligned": 2, "learning": 2} {
		a, err := readAlignment(object(t, `{"place": "p", "state": "`+state+`", "streams": [{"stream": "a", "role": "reference"},
			{"stream": "b", "role": "member", "state": "aligned"}]}`))
		is(t, state, err, nil)
		is(t, state, len(strings.Split(a.Describe(), "\n")), lines)
	}
}

func TestARecordingOfOneOfEach(t *testing.T) {
	is(t, "words", describeRecording(recordingFacts{places: 1, streams: 1, messages: 1, visits: 1}),
		"recording: 1 place, 1 stream, 1 message, 1 visit")
}

func TestWhatHasNoStartOrNoEndSaysNoTime(t *testing.T) {
	for _, key := range []string{"from", "to"} {
		s, err := readStream(object(t, `{"id": "s", "`+key+`": "2026-12-03T05:00:00Z"}`))
		is(t, key, err, nil)
		is(t, key, s.Describe(), "s: stream")
	}
	c, err := readCounts(object(t, `{"buckets": [{"arrived": 1}, {"left": 1, "start": "2026-12-03T05:00:00Z"},
		{"left": 1, "end": "2026-12-03T06:00:00Z"},
		{"arrived": 2, "start": "2026-12-03T05:00:00Z", "end": "2026-12-03T06:00:00Z"}], "total": {"arrived": 3, "left": 2}}`))
	is(t, "counts", err, nil)
	_, rest, _ := strings.Cut(c.Describe(), "\n")
	is(t, "counts", rest, "  2026-12-03 05:00:00Z to 06:00:00Z: 2 came, 0 left")
}

// TestWhatStandsDoesNotMove checks it even with a speed: the state says it.
func TestWhatStandsDoesNotMove(t *testing.T) {
	n, err := readNow(object(t, `{"place": "p", "time": "2026-12-03T05:31:00Z", "objects": [{"id": "a", "kind": "vehicle",
		"type": "van", "state": "standing", "speed_mps": 0.3, "since": "2026-12-03T05:30:00Z",
		"load": {"state": "loaded", "band": [5, 10]}}]}`), nil)
	is(t, "error", err, nil)
	is(t, "words", strings.Split(n.Describe(), "\n")[1], "  van a, standing for 1 min, 5-10 % full")
}

package pdiggeroutdoors

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Every sentence the SDK writes, byte for byte the same in every pDigger Outdoors SDK; every function here is pure.
// Numbers round as floor(x * 10^d + 0.5); float64(...) around a product stops the compiler fusing it with a sum (FMA).

// typeWords are the types in the order of the API, and their words for one and for several.
var typeWords = [][3]string{
	{"semi_trailer", "semi-trailer", "semi-trailers"},
	{"straight_truck", "straight truck", "straight trucks"},
	{"pickup", "pickup truck", "pickup trucks"},
	{"car", "car", "cars"},
	{"utv", "UTV", "UTVs"},
	{"skid_steer", "skid-steer", "skid-steers"},
	{"wheel_loader", "wheel loader", "wheel loaders"},
	{"tractor", "tractor", "tractors"},
	{"forklift", "forklift", "forklifts"},
	{"other_machinery", "machine", "machines"},
	{"freight_rail_wagon", "rail wagon", "rail wagons"},
	{"locomotive", "locomotive", "locomotives"},
	{"human", "person", "people"},
}

// doubtText is what a doubt means (the unit sends the same words; these are for a unit that sends only the code).
var doubtText = map[string]string{
	"first_seen_inside": "it was already inside when it was first seen",
	"still_here":        "it has not left yet",
	"lost_inside":       "it was last seen inside, not at an edge of the view",
	"stream_ended":      "the stream ended while it was there",
	"type_not_sure":     "its type is not sure",
	"load_not_sure":     "its load could not be read",
	"gap":               "it was out of sight for over 10 s",
	"mixed":             "the observed positions leave the object's identity uncertain",
	"split":             "it and another one were told as one for a while",
	"same_spot":         "another visit was in the same spot at the same time: the two may be one",
	"stitched":          "two stretches were joined by place and look",
	"one_camera":        "only one camera saw it where two should",
	"alignment":         "a camera that saw it did not fit the others",
	"merged":            "two objects turned out to be one",
	"pieces":            "near the camera it was boxed in pieces, and the pieces were joined to it",
	"camera_id_reused":  "a camera reused its track ID and the interpreter separated the two vehicle tracks",
}

// noteCodes are the doubts that are only notes: a visit can have them and be complete.
var noteCodes = map[string]bool{"one_camera": true, "stitched": true, "merged": true, "pieces": true, "camera_id_reused": true}

// alignmentWords say how a place's cameras fit together.
var alignmentWords = map[string]string{
	"single":   "one camera, nothing to align",
	"learning": "still learning how they fit together",
	"aligned":  "aligned",
	"weak":     "only roughly aligned",
	"failed":   "not aligned",
	"off":      "not being aligned",
}

// reasonWords say why a camera is not aligned.
var reasonWords = map[string]string{
	"no_evidence": "nothing seen by it and another camera yet",
	"few_objects": "too few objects seen by it and another camera so far",
	"no_fit":      "no position fits enough of the objects it and another camera saw so far",
	"one_line":    "all that two cameras see goes along one line",
	"ambiguous":   "more than one position fits so far",
	"to_confirm":  "one position fits, more objects must confirm it",
	"not_met":     "one position fits, but the others do not see what it sees",
	"disagree":    "it does not agree with the others",
	"not_held":    "the position learned for it does not hold",
}

var (
	memberWords = map[string]string{"weak": "roughly aligned", "learning": "still learning", "": "unknown"}
	streamWords = map[string]string{"no_signal": "no signal", "replaying": "being replayed"}
	changeWords = map[string]string{
		"loaded_here": "loaded here", "unloaded_here": "unloaded here", "none": "no change",
	}
	changeOrder = []string{"loaded_here", "unloaded_here", "none", "unknown"}
	// cargoBody are the types whose load one wants to know.
	cargoBody  = map[string]bool{"semi_trailer": true, "straight_truck": true, "freight_rail_wagon": true}
	cargoNames = map[string]string{
		"block_trays": "block trays", "bulk": "bulk load", "empty_bed": "empty bed", "covered": "covered load",
		"closed_body": "closed body", "other_cargo": "other cargo",
	}
	// notKnownKeys are the keys of counts by type and by load that stand for "not known".
	notKnownKeys = map[string]bool{"": true, "null": true, "none": true, "None": true, "unknown": true}
)

const (
	// shownParts is how many stops, passes and crossings of one visit are listed.
	shownParts = 3
	// oldS: a live picture of a place that is older than this says so.
	oldS = 10
)

// ---- names ----------------------------------------------------------------------------------------------------------

// NameKey is a zone or a gate of a place, by their ids.
type NameKey struct{ Place, ID string }

// Names are what zones and gates are called, and which streams' clocks are not verified: visits carry ids only. A nil
// *Names knows no names.
type Names struct {
	Zones map[NameKey]string
	Gates map[NameKey]string
	// Unverified are the streams whose times are nominal.
	Unverified map[string]bool
}

// NamesOf are the names in these places and streams.
func NamesOf(places []*Place, streams []*Stream) *Names {
	n := &Names{Zones: map[NameKey]string{}, Gates: map[NameKey]string{}, Unverified: map[string]bool{}}
	for _, p := range places {
		for _, z := range p.Zones {
			if name := Or(z.Name, ""); name != "" {
				n.Zones[NameKey{p.ID, z.ID}] = name
			}
		}
		for _, g := range p.Gates {
			if name := Or(g.Name, ""); name != "" {
				n.Gates[NameKey{p.ID, g.ID}] = name
			}
		}
	}
	for _, s := range streams {
		if s.Clock != nil && !Or(s.Clock.Verified, true) {
			n.Unverified[s.ID] = true
		}
	}
	return n
}

// Zone is a zone's name, or its id.
func (n *Names) Zone(place *string, zone string) string {
	if n == nil {
		return zone
	}
	return nameIn(n.Zones, place, zone)
}

// Gate is a gate's name, or its id.
func (n *Names) Gate(place *string, gate string) string {
	if n == nil {
		return gate
	}
	return nameIn(n.Gates, place, gate)
}

func nameIn(names map[NameKey]string, place *string, id string) string {
	if place != nil {
		if name, ok := names[NameKey{*place, id}]; ok {
			return name
		}
	}
	return id
}

// nominal says whether a stream's times are nominal.
func (n *Names) nominal(stream string) bool { return n != nil && n.Unverified[stream] }

// ---- numbers, words, times ------------------------------------------------------------------------------------------

type integer interface{ ~int | ~int64 }

// fmtNum is x with d decimals: floor(|x| * 10^d + 0.5) with the point put in, and a minus sign when the result is not
// zero.
func fmtNum(x float64, d int) string {
	size := 1.0
	for range d {
		size *= 10
	}
	n := int64(math.Floor(float64(math.Abs(x)*size) + 0.5))
	s := strconv.FormatInt(n, 10)
	if missing := d + 1 - len(s); missing > 0 {
		s = strings.Repeat("0", missing) + s
	}
	if d > 0 {
		s = s[:len(s)-d] + "." + s[len(s)-d:]
	}
	if x < 0 && n != 0 {
		return "-" + s
	}
	return s
}

// whole is x as a whole number.
func whole(x float64) string { return fmtNum(x, 0) }

// percent is a share of 1 as "81 %".
func percent(share float64) string { return whole(float64(share*100)) + " %" }

// round3 rounds to three decimals, halves up.
func round3(x float64) float64 { return math.Floor(float64(x*1000)+0.5) / 1000 }

// words is a code as words: not_identifiable is "not identifiable".
func words(code string) string { return strings.ReplaceAll(code, "_", " ") }

// wordsOf is what a table says of a code, else the code as words.
func wordsOf(table map[string]string, code string) string {
	if said, ok := table[code]; ok {
		return said
	}
	return words(code)
}

func decimalText[N integer](n N) string { return strconv.FormatInt(int64(n), 10) }

// count is "1 vehicle", "0 vehicles", "2 vehicles".
func count[N integer](n N, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return decimalText(n) + " " + many
}

// joinAnd is "a", "a and b", "a, b and c".
func joinAnd(items []string) string {
	last := len(items) - 1
	if last == 0 {
		return items[0]
	}
	return strings.Join(items[:last], ", ") + " and " + items[last]
}

// duration is "42 s", "2 min 42 s", "2 min", "1 h 5 min", "2 d 3 h": whole seconds (halves up), then the largest two
// units (what is left over is cut off).
func duration(seconds float64) string {
	n := int64(math.Floor(max(0, seconds) + 0.5))
	for _, unit := range []struct {
		size  int64
		big   string
		part  int64
		small string
	}{{86400, "d", 3600, "h"}, {3600, "h", 60, "min"}, {60, "min", 1, "s"}} {
		if n >= unit.size {
			said := decimalText(n/unit.size) + " " + unit.big
			if rest := n % unit.size / unit.part; rest != 0 {
				said += " " + decimalText(rest) + " " + unit.small
			}
			return said
		}
	}
	return decimalText(n) + " s"
}

// dayTime is "2026-12-03 05:31:20Z" (the milliseconds are cut off).
func dayTime(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") + "Z" }

// clock is "05:34:02Z" on the same UTC day as beside, else "2026-12-04 00:02:02Z".
func clock(t, beside time.Time) string {
	s := dayTime(t)
	if s[:10] == dayTime(beside)[:10] {
		return s[11:]
	}
	return s
}

// span is "2026-12-03 05:31:20Z to 05:34:02Z".
func span(start, end time.Time) string { return dayTime(start) + " to " + clock(end, start) }

// noun is the word for a type; without one, for the kind. "" is none.
func noun(typ, kind string) string {
	switch {
	case typ != "":
		if known := wordsOfType(typ); known != nil {
			return known[1]
		}
		return words(typ)
	case kind != "":
		return words(kind)
	}
	return "object"
}

// plural is the word for several of a type.
func plural(typ string) string {
	if known := wordsOfType(typ); known != nil {
		return known[2]
	}
	return words(typ) + "s"
}

// wordsOfType is the row of a type in typeWords; nil when the type is not one of them.
func wordsOfType(typ string) *[3]string {
	for i := range typeWords {
		if typeWords[i][0] == typ {
			return &typeWords[i]
		}
	}
	return nil
}

// kindWords is "vehicles", "people", or both.
func kindWords(kind *string) string {
	switch {
	case kind == nil:
		return "vehicles and people"
	case *kind == "person":
		return "people"
	}
	return words(*kind) + "s"
}

// withA is "a pickup", "an excavator".
func withA(word string) string {
	if strings.ContainsAny(word[:1], "aeioAEIO") {
		return "an " + word
	}
	return "a " + word
}

// named is an id with its name, when there is one other than the id.
func named(id string, name *string) string {
	if n := Or(name, ""); n != "" && n != id {
		return id + " (" + n + ")"
	}
	return id
}

// notes puts notes in brackets behind a text.
func notes(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// ---- loads and cargo ------------------------------------------------------------------------------------------------

// loadWords is "50-75 % full", "loaded", "empty", "covered", "not visible"; "" when it is not known.
func loadWords(load *Load) string {
	if load == nil {
		return ""
	}
	return bandWords(Or(load.State, ""), load.Band)
}

// bandWords are the load words of a state and a band (of a load, or of one trailer).
func bandWords(state string, band *[2]float64) string {
	if state == "loaded" && band != nil {
		low, high := whole(band[0]), whole(band[1])
		if low == high {
			return high + " % full"
		}
		return low + "-" + high + " % full"
	}
	return stateWords(state)
}

// trailerWords are each trailer's load, such as "front trailer 50-75 % full; rear trailer not visible", when a rig's
// trailers are not loaded alike or one of them cannot be seen (Load.PerTrailer); "" otherwise.
func trailerWords(load *Load) string {
	if load == nil || len(load.PerTrailer) < 2 {
		return ""
	}
	said := make([]string, len(load.PerTrailer))
	alike, hidden := true, false
	for i := range load.PerTrailer {
		state := Or(load.PerTrailer[i].State, "")
		said[i] = bandWords(state, load.PerTrailer[i].Band)
		alike = alike && said[i] == said[0]
		hidden = hidden || state == "hidden"
	}
	if alike && !hidden {
		return ""
	}
	for i, words := range said {
		if words == "" {
			words = "not known"
		}
		said[i] = load.PerTrailer[i].Position + " trailer " + words
	}
	return strings.Join(said, "; ")
}

// stateWords are the words of a load's state.
func stateWords(state string) string {
	if state == "hidden" {
		return "not visible"
	}
	return words(state)
}

// cargoWords is "14 block trays", "about 14 block trays", "bulk load"; "" when there is nothing to say.
func cargoWords(cargo *Cargo) string {
	if cargo == nil {
		return ""
	}
	kind := Or(cargo.Kind, "")
	if kind == "" || kind == "no_cargo_area" {
		return ""
	}
	what := wordsOf(cargoNames, kind)
	switch {
	case kind != "block_trays" && cargo.Count == nil:
		return what
	case kind != "block_trays":
		return what + ", " + decimalText(*cargo.Count)
	case cargo.Count == nil:
		return what + ", number not known"
	case cargo.Fixed:
		return count(*cargo.Count, "block tray", "block trays")
	}
	return "about " + count(*cargo.Count, "block tray", "block trays")
}

// sureNote is "81 % sure", or nothing.
func sureNote(sure *float64) []string {
	if sure == nil {
		return nil
	}
	return []string{percent(*sure) + " sure"}
}

// loadFacts are what a visit's loads say. "" is nothing.
type loadFacts struct {
	came, left string
	// all is the load of the visit as a whole.
	all string
	// sure is how sure: of the less sure of both readings, else of the only one.
	sure *float64
	// line is the report's line about it.
	line string
}

// hasLoad says whether it makes sense to ask for a visit's load: it has one, or it is a vehicle made to carry one.
func hasLoad(v *Visit) bool {
	return v.Load != nil || Or(v.Kind, "") == "vehicle" && cargoBody[Or(v.Type, "")]
}

// loadState is the state of a visit's load, or this word when it is not known.
func loadState(v *Visit, unknown string) string {
	if v.Load != nil {
		return orText(v.Load.State, unknown)
	}
	return unknown
}

// orText is a text that is there and not empty, else another one.
func orText(s *string, other string) string {
	if t := Or(s, ""); t != "" {
		return t
	}
	return other
}

// factsOfLoad are what a visit's loads say, and the line about them (none for a visit without any).
func factsOfLoad(v *Visit) loadFacts {
	var came, went *Load
	if v.Arrived != nil {
		came = v.Arrived.Load
	}
	if v.Left != nil {
		went = v.Left.Load
	}
	f := loadFacts{came: loadWords(came), left: loadWords(went), all: loadWords(v.Load)}
	if v.Load == nil && f.came == "" && f.left == "" {
		return f
	}
	change := Or(v.LoadChange, "")
	var more []string
	if change != "" {
		more = append(more, wordsOf(changeWords, change))
	}
	said := "not known"
	switch {
	case f.came != "" && f.left != "":
		said = f.came + " when it came, " + f.left + " when it left"
		if f.came == f.left && change == "none" {
			said = f.came
		}
		if change == "" {
			more = append(more, "change not known")
		}
		if came.Sure != nil && went.Sure != nil {
			f.sure = Ptr(min(*came.Sure, *went.Sure))
		}
	case f.came != "":
		said = f.came + " when it came"
		if v.State != "open" {
			said += ", not known when it left"
		}
		f.sure = came.Sure
	case f.left != "":
		said = "not known when it came, " + f.left + " when it left"
		f.sure = went.Sure
	case f.all != "":
		said = f.all
		f.sure = v.Load.Sure
	}
	f.line = "load: " + said + notes(append(more, sureNote(f.sure)...))
	return f
}

// ---- visits ---------------------------------------------------------------------------------------------------------

// visitLine is the first line of a visit's report.
func visitLine(v *Visit) string {
	stay := ""
	if v.DurationS != nil {
		stay = duration(*v.DurationS)
	}
	var when string
	if v.End != nil && v.State != "open" {
		when = span(v.Start, *v.End)
		if stay != "" {
			when += " (" + stay + ")"
		}
	} else {
		when = "since " + dayTime(v.Start)
		if stay != "" {
			when += " (" + stay + " so far)"
		}
	}
	var status string
	switch {
	case v.State == "closed" && v.Complete:
		status = "complete"
	case v.State == "closed":
		status = "not complete"
	case v.State == "merged":
		status = "part of " + orText(v.MergedInto, "another visit")
	case v.State == "open":
		status = "still here"
	default:
		status = words(v.State)
	}
	return noun(Or(v.Type, ""), Or(v.Kind, "")) + " " + v.ID + ", " + when + ", " + status
}

// looks say what a visit's vehicle or person looks like.
func looks(v *Visit) []string {
	var parts []string
	if v.Colors != nil {
		if c := Or(v.Colors.Cab, ""); c != "" {
			parts = append(parts, words(c)+" cab")
		}
		if c := Or(v.Colors.Body, ""); c != "" {
			parts = append(parts, words(c)+" body")
		}
	}
	if v.Trailers != nil && *v.Trailers == 0 {
		parts = append(parts, "no trailer")
	} else if v.Trailers != nil {
		parts = append(parts, count(*v.Trailers, "trailer", "trailers"))
	}
	if p := v.Person; p != nil {
		for _, thing := range []struct {
			worn *bool
			what string
		}{{p.HiVis, "hi-vis vest"}, {p.HardHat, "hard hat"}} {
			if thing.worn != nil && *thing.worn {
				parts = append(parts, thing.what)
			} else if thing.worn != nil {
				parts = append(parts, "no "+thing.what)
			}
		}
		if posture := Or(p.Posture, ""); posture != "" {
			parts = append(parts, words(posture))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return []string{"looks: " + strings.Join(parts, ", ")}
}

// withoutEnd is later than any time, in milliseconds.
const withoutEnd = int64(1e15)

// overlapMS is how long a stay and a stop overlap, in milliseconds; below 0 when they do not. One without an end goes
// on.
func overlapMS(stay *ZoneStay, stop *Stop) int64 {
	end := withoutEnd
	for _, t := range []*time.Time{stay.End, stop.End} {
		if t != nil {
			end = min(end, t.UnixMilli())
		}
	}
	return end - max(stay.Start.UnixMilli(), stop.Start.UnixMilli())
}

// wholeVehicle says whether the whole vehicle stood inside the stop's zone, as the stay in that zone says that overlaps
// the stop the longest (the first of equal ones).
func wholeVehicle(v *Visit, stop *Stop) *bool {
	var best *ZoneStay
	longest := int64(-1)
	for i := range v.Zones {
		stay := &v.Zones[i]
		if stop.Zone == nil || stay.Zone != *stop.Zone {
			continue
		}
		if overlap := overlapMS(stay, stop); overlap > longest {
			best, longest = stay, overlap
		}
	}
	if best == nil {
		return nil
	}
	return best.Whole
}

// passesOf are the stays in a zone in which the visit did not stop meanwhile.
func passesOf(v *Visit) []ZoneStay {
	var out []ZoneStay
	for i := range v.Zones {
		z := &v.Zones[i]
		stopped := slices.ContainsFunc(v.Stops, func(s Stop) bool {
			return s.Zone != nil && *s.Zone == z.Zone && overlapMS(z, &s) >= 0
		})
		if !stopped {
			out = append(out, *z)
		}
	}
	return out
}

// longestOf are the three longest (the earlier of equal ones) in their order, and the seconds of all the others.
func longestOf[T any](items []T, seconds func(*T) *float64) (kept []T, rest float64) {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(Or(seconds(&items[b]), 0), Or(seconds(&items[a]), 0))
	})
	top := order[:min(shownParts, len(order))]
	slices.Sort(top)
	for i := range items {
		if slices.Contains(top, i) {
			kept = append(kept, items[i])
		} else {
			rest += Or(seconds(&items[i]), 0)
		}
	}
	return kept, rest
}

func stopLine(v *Visit, s *Stop, names *Names) string {
	var line string
	if s.End == nil {
		line = "standing since " + clock(s.Start, v.Start)
	} else {
		line = "stopped " + duration(Or(s.DurationS, 0))
	}
	if Or(s.Zone, "") == "" {
		return line
	}
	line += " on " + names.Zone(v.Place, *s.Zone)
	inside := wholeVehicle(v, s)
	switch {
	case inside == nil || Or(v.Kind, "") == "person":
		return line
	case *inside:
		return line + ", whole vehicle on it"
	}
	return line + ", not the whole vehicle on it"
}

func passLine(v *Visit, z *ZoneStay, names *Names) string {
	howLong := "for " + duration(Or(z.DurationS, 0))
	if z.End == nil {
		howLong = "since " + clock(z.Start, v.Start)
	}
	return "on " + names.Zone(v.Place, z.Zone) + " " + howLong + ", no stop there"
}

func gateLine(v *Visit, g *GateCrossing, names *Names) string {
	what := "a camera's line"
	if gate := Or(g.Gate, ""); gate != "" {
		what = names.Gate(v.Place, gate)
	}
	return "crossed " + what + " at " + clock(g.Time, v.Start) + notes(directionNote(g.Direction))
}

// directionNote is the way something was crossed, in words.
func directionNote(direction *string) []string {
	if d := Or(direction, ""); d != "" {
		return []string{words(d)}
	}
	return nil
}

// realDoubts are the doubts that are no notes.
func realDoubts(doubts []Doubt) []Doubt {
	var out []Doubt
	for _, d := range doubts {
		if !noteCodes[d.Code] {
			out = append(out, d)
		}
	}
	return out
}

// codesOf are the codes of doubts.
func codesOf(doubts []Doubt) map[string]bool {
	out := map[string]bool{}
	for _, d := range doubts {
		out[d.Code] = true
	}
	return out
}

// visitDoubts say why a visit is not complete, and its notes. That an open one has not left yet goes without saying.
func visitDoubts(v *Visit) (why, more []Doubt) {
	var said []Doubt
	for _, d := range v.Doubts {
		if v.State != "open" || d.Code != "still_here" {
			said = append(said, d)
		}
	}
	if !v.Complete {
		why = realDoubts(said)
		if len(why) == 0 && v.State != "open" {
			why = said
		}
	}
	whys, codes := codesOf(why), codesOf(said)
	for _, d := range said {
		if !whys[d.Code] {
			more = append(more, d)
		}
	}
	for _, d := range v.Notes {
		if !codes[d.Code] {
			more = append(more, d)
		}
	}
	return why, more
}

// doubtWords are what these doubts say.
func doubtWords(doubts []Doubt) []string {
	out := make([]string, len(doubts))
	for i, d := range doubts {
		out[i] = orText(d.Text, wordsOf(doubtText, d.Code))
	}
	return out
}

// visitCameras are the streams that saw the visit, each once, in the order sent.
func visitCameras(v *Visit) []string {
	var out []string
	for _, c := range v.Cameras {
		if !slices.Contains(out, c.Stream) {
			out = append(out, c.Stream)
		}
	}
	return out
}

// moreLine is "and 2 more stops, 40 s in all", when there are more than are listed.
func moreLine(n int, one, many string, seconds float64) []string {
	if n <= shownParts {
		return nil
	}
	return []string{"and " + count(n-shownParts, one, many) + ", " + duration(seconds) + " in all"}
}

// describeVisit is the report of a visit: a line for the visit, then one for each thing to know about it.
func describeVisit(v *Visit, names *Names) string {
	lines := looks(v)
	if line := factsOfLoad(v).line; line != "" {
		lines = append(lines, line)
	}
	if each := trailerWords(v.Load); each != "" {
		lines = append(lines, "load by trailer: "+each)
	}
	if cargo := cargoWords(v.Cargo); cargo != "" {
		lines = append(lines, "cargo: "+cargo)
	}
	stops, rest := longestOf(v.Stops, func(s *Stop) *float64 { return s.DurationS })
	for i := range stops {
		lines = append(lines, stopLine(v, &stops[i], names))
	}
	lines = append(lines, moreLine(len(v.Stops), "more stop", "more stops", rest)...)
	through := passesOf(v)
	passes, rest := longestOf(through, func(z *ZoneStay) *float64 { return z.DurationS })
	for i := range passes {
		lines = append(lines, passLine(v, &passes[i], names))
	}
	lines = append(lines, moreLine(len(through), "more pass", "more passes", rest)...)
	for i := range v.Gates[:min(shownParts, len(v.Gates))] {
		lines = append(lines, gateLine(v, &v.Gates[i], names))
	}
	if n := len(v.Gates) - shownParts; n > 0 {
		lines = append(lines, "and "+count(n, "more crossing", "more crossings"))
	}
	cameras := visitCameras(v)
	if len(cameras) > 0 {
		lines = append(lines, "seen by "+count(len(cameras), "camera", "cameras")+": "+strings.Join(cameras, ", "))
	}
	if v.State != "merged" {
		why, more := visitDoubts(v)
		head := "not complete because"
		if v.State == "open" {
			head = "so far in doubt"
		}
		if len(why) > 0 {
			lines = append(lines, head+": "+strings.Join(doubtWords(why), "; "))
		}
		if len(more) > 0 {
			lines = append(lines, "note: "+strings.Join(doubtWords(more), "; "))
		}
	}
	var nominal []string
	for _, c := range cameras {
		if names.nominal(c) {
			nominal = append(nominal, c)
		}
	}
	switch len(nominal) {
	case 0:
	case 1:
		lines = append(lines, "times are nominal: the clock of "+nominal[0]+" is not verified")
	default:
		lines = append(lines, "times are nominal: the clocks of "+joinAnd(nominal)+" are not verified")
	}
	return withLines(visitLine(v), lines)
}

// withLines is a line, and more lines below it with two blanks in front.
func withLines(head string, lines []string) string {
	for _, line := range lines {
		head += "\n  " + line
	}
	return head
}

// ---- events ---------------------------------------------------------------------------------------------------------

// eventSentence is what happened, without its time.
func eventSentence(e *Event) string {
	who := orText(e.Visit, orText(e.Object, orText(e.Stream, orText(e.Place, "something"))))
	zone, gate, stream := Or(e.Zone, ""), Or(e.Gate, ""), Or(e.Stream, "")
	if zone != "" {
		zone = e.Names.Zone(e.Place, zone)
	}
	after := ""
	if e.DurationS != nil {
		after = " after " + duration(*e.DurationS)
	}
	onZone := func(word string) string {
		if zone == "" {
			return ""
		}
		return " " + word + " " + zone
	}
	inside := e.Seen != nil && !*e.Seen
	change, load, cargo := Or(e.LoadChange, ""), loadWords(e.Load), cargoWords(e.Cargo)
	switch kind := e.Kind; {
	case kind == "arrived" && inside:
		return who + " first seen, already inside"
	case kind == "arrived":
		return who + " arrived"
	case kind == "left" && inside:
		return who + " lost from view" + after
	case kind == "left":
		return who + " left" + after
	case kind == "moving":
		return who + " moved off" + onZone("from") + after
	case kind == "stopped":
		return who + " stopped" + onZone("on")
	case kind == "reversing":
		return who + " is reversing"
	case kind == "entered" && zone != "":
		return who + " entered " + zone
	case kind == "exited" && zone != "":
		return who + " left " + zone + after
	case kind == "crossed" && gate != "":
		return who + " crossed " + e.Names.Gate(e.Place, gate) + notes(directionNote(e.Direction))
	case kind == "crossed" && stream != "":
		return who + " crossed the line of " + stream + notes(directionNote(e.Direction))
	case kind == "load" && (change == "loaded_here" || change == "unloaded_here"):
		return who + " was " + changeWords[change]
	case kind == "load" && load != "":
		return who + ": load " + load + notes(sureNote(e.Load.Sure))
	case kind == "type" && Or(e.Type, "") != "":
		return who + " is " + withA(noun(*e.Type, ""))
	case kind == "cargo" && cargo != "":
		return who + " carries " + cargo
	case kind == "stream_up" || kind == "stream_down":
		said := "stream " + orText(e.Stream, who) + " started"
		if kind == "stream_down" {
			said = "stream " + orText(e.Stream, who) + " stopped"
		}
		if reason := Or(e.Reason, ""); reason != "" {
			said += " (" + reason + ")"
		}
		return said
	case kind == "aligned" || kind == "alignment_weak":
		state := "aligned"
		if kind == "alignment_weak" {
			state = "weak"
		}
		return orText(e.Place, who) + ": cameras " + wordsOf(alignmentWords, orText(e.State, state))
	}
	return who + ": " + orText(e.Text, words(e.Kind))
}

// describeEvent is one line: the time, and what happened.
func describeEvent(e *Event) string { return dayTime(e.Time) + " " + eventSentence(e) }

// ---- now ------------------------------------------------------------------------------------------------------------

// nowLine is the first line of what is at a place.
func nowLine(n *Now) string {
	if n.Time == nil {
		return n.Place + ": no data yet"
	}
	mode := "from history"
	switch {
	case n.Live && n.AgeS != nil && *n.AgeS > oldS:
		mode = "live, " + duration(*n.AgeS) + " old"
	case n.Live:
		mode = "live"
	}
	what := strings.Join(vehiclesAndPeople(n.Vehicles, n.People), ", ")
	if what == "" {
		what = "nothing there"
	}
	return n.Place + ", " + dayTime(*n.Time) + ", " + mode + ": " + what
}

// vehiclesAndPeople are how many vehicles and people, those that are not 0.
func vehiclesAndPeople[N integer](vehicles, people N) []string {
	var parts []string
	if vehicles != 0 {
		parts = append(parts, count(vehicles, "vehicle", "vehicles"))
	}
	if people != 0 {
		parts = append(parts, count(people, "person", "people"))
	}
	return parts
}

func objectLine(n *Now, o *YardObject) string {
	parts := []string{noun(Or(o.Type, ""), Or(o.Kind, "")) + " " + o.ID}
	state, speed := Or(o.State, ""), fmtNum(Or(o.SpeedMPS, 0), 1)
	switch {
	case state == "moving" && speed != "0.0":
		parts = append(parts, "moving at "+speed+" m/s")
	case state == "standing" && o.Since != nil && n.Time != nil:
		parts = append(parts, "standing for "+duration(secondsBetween(*o.Since, *n.Time)))
	case state != "" && state != "unknown":
		parts = append(parts, words(state))
	}
	if len(o.Zones) > 0 {
		zones := make([]string, len(o.Zones))
		for i, z := range o.Zones {
			zones[i] = n.Names.Zone(&n.Place, z)
		}
		parts = append(parts, "on "+joinAnd(zones))
	}
	if load := loadWords(o.Load); load != "" {
		if first, _ := utf8.DecodeRuneInString(load); !unicode.IsDigit(first) && load != "loaded" && load != "empty" {
			load = "load " + load
		}
		parts = append(parts, load)
	}
	if cargo := cargoWords(o.Cargo); cargo != "" {
		parts = append(parts, cargo)
	}
	if len(o.Cameras) > 0 {
		parts = append(parts, "seen by "+joinAnd(o.Cameras))
	} else if o.Seen != nil {
		parts = append(parts, "last seen "+clock(*o.Seen, Or(n.Time, *o.Seen)))
	}
	return strings.Join(parts, ", ")
}

// describeNow is a line for the place, one for everything there, and one when the cameras are not aligned.
func describeNow(n *Now) string {
	var lines []string
	for i := range n.Objects {
		lines = append(lines, objectLine(n, &n.Objects[i]))
	}
	if n.Alignment != nil {
		switch state := Or(n.Alignment.State, ""); state {
		case "learning", "weak", "failed", "off":
			lines = append(lines, "cameras "+alignmentWords[state])
		}
	}
	return withLines(nowLine(n), lines)
}

// ---- alignment, streams, places -------------------------------------------------------------------------------------

// alignmentLine is the first line of an alignment.
func alignmentLine(a *Alignment) string {
	said := wordsOf(alignmentWords, a.State)
	if a.State == "single" {
		return a.Place + ": " + said
	}
	if len(a.Streams) > 0 {
		said = count(len(a.Streams), "camera", "cameras") + ", " + said
	}
	if reference := Or(a.Reference, ""); reference != "" {
		said += ", measured against " + reference
	}
	return a.Place + ": " + said
}

func memberLine(s *AlignmentStream, units *string) string {
	state := wordsOf(memberWords, Or(s.State, ""))
	if reason := Or(s.Reason, ""); reason != "" {
		state += " (" + wordsOf(reasonWords, reason) + ")"
	}
	parts := []string{state}
	unit := "units"
	if Or(units, "m") == "m" {
		unit = "m"
	}
	if d := s.Disagreement; d != nil && d.After != nil {
		apart := "typically " + fmtNum(*d.After, 2) + " " + unit + " apart"
		if d.Before != nil {
			apart += " (" + fmtNum(*d.Before, 2) + " " + unit + " before)"
		}
		parts = append(parts, apart)
		if d.P90 != nil {
			parts = append(parts, "9 in 10 under "+fmtNum(*d.P90, 2)+" "+unit)
		}
	}
	switch state := Or(s.ClockState, ""); {
	case state == "measured" && s.ClockOffsetS != nil:
		offset := fmtNum(*s.ClockOffsetS, 2)
		if !strings.HasPrefix(offset, "-") {
			offset = "+" + offset
		}
		parts = append(parts, "clock "+offset+" s")
	case state == "not_identifiable":
		parts = append(parts, "clock difference not measurable")
	}
	// (a learning camera's shared objects are counted once a position fits)
	if s.SharedObjects != nil && (Or(s.State, "") != "learning" || *s.SharedObjects != 0) {
		shared := count(*s.SharedObjects, "shared object", "shared objects")
		if howLong := duration(Or(s.SharedS, 0)); howLong != "0 s" {
			shared += " in " + howLong
		}
		parts = append(parts, shared)
	}
	return s.Stream + ": " + strings.Join(parts, ", ")
}

// describeAlignment is a line for the place, and one for every stream tied to its reference.
func describeAlignment(a *Alignment) string {
	var lines []string
	if a.State != "single" && a.State != "off" {
		for i := range a.Streams {
			if Or(a.Streams[i].Role, "") != "reference" {
				lines = append(lines, memberLine(&a.Streams[i], a.Units))
			}
		}
	}
	return withLines(alignmentLine(a), lines)
}

// describeStream is one line for a stream.
func describeStream(s *Stream) string {
	what := words(orText(s.Kind, "stream"))
	if place := Or(s.Place, ""); place != "" {
		what += " at " + place
	}
	parts := []string{what}
	if state := Or(s.State, ""); state != "" {
		parts = append(parts, wordsOf(streamWords, state))
	}
	if s.FPS != nil {
		parts = append(parts, fmtNum(*s.FPS, 1)+" pictures a second")
	}
	if s.Start != nil && s.End != nil {
		parts = append(parts, "data "+span(*s.Start, *s.End))
	}
	if s.Visits != nil {
		parts = append(parts, count(*s.Visits, "visit", "visits"))
	}
	if s.Clock != nil && !Or(s.Clock.Verified, true) {
		parts = append(parts, "times are nominal")
	}
	return named(s.ID, s.Name) + ": " + strings.Join(parts, ", ")
}

// describePlace is one line for a place.
func describePlace(p *Place) string {
	what := count(len(p.Streams), "stream", "streams")
	if len(p.Streams) > 0 {
		what += " (" + strings.Join(p.Streams, ", ") + ")"
	}
	parts := []string{what}
	if p.Alignment != nil {
		if state := Or(p.Alignment.State, ""); state != "" && state != "single" {
			parts = append(parts, wordsOf(alignmentWords, state))
		}
	}
	list := func(one, many string, names []string) {
		if len(names) == 1 {
			many = one
		}
		if len(names) > 0 {
			parts = append(parts, many+" "+joinAnd(names))
		}
	}
	var zones, gates []string
	for _, z := range p.Zones {
		zones = append(zones, orText(z.Name, z.ID))
	}
	for _, g := range p.Gates {
		gates = append(gates, orText(g.Name, g.ID))
	}
	list("zone", "zones", zones)
	list("gate", "gates", gates)
	return named(p.ID, p.Name) + ": " + strings.Join(parts, ", ")
}

// describeRoot is one line for the unit.
func describeRoot(r *Root) string {
	api := orText(r.API, "API")
	if version := Or(r.Version, ""); version != "" {
		api += " " + version
	}
	parts := []string{named(orText(r.UnitID, "unit"), r.UnitName), api}
	if r.Model != nil {
		if name := Or(r.Model.Name, ""); name != "" {
			model := "model " + name
			if version := Or(r.Model.Version, ""); version != "" && version != name {
				model += " " + version
			}
			parts = append(parts, model)
		}
	}
	return strings.Join(parts, ", ")
}

// describePicture is one line for a picture.
func describePicture(source string, t *time.Time, size int) string {
	said := "picture of " + source
	if t != nil {
		said += ", " + dayTime(*t)
	}
	return said + ", " + count(size, "byte", "bytes")
}

// recordingFacts are what there is to say about a recording.
type recordingFacts struct {
	unitID, unitName                  *string
	places, streams, messages, visits int
	start, end                        *time.Time
}

// describeRecording is one line for a recording.
func describeRecording(f recordingFacts) string {
	parts := []string{
		count(f.places, "place", "places"),
		count(f.streams, "stream", "streams"),
		count(f.messages, "message", "messages"),
		count(f.visits, "visit", "visits"),
	}
	if f.start != nil && f.end != nil {
		parts = append(parts, span(*f.start, *f.end))
	}
	head := "recording"
	if id := Or(f.unitID, ""); id != "" {
		head += " of " + named(id, f.unitName)
	}
	return head + ": " + strings.Join(parts, ", ")
}

// describeSaved is one line for a recording that was written.
func describeSaved(path string, messages int, kinds map[string]int) string {
	var parts []string
	for _, k := range ranked(kinds) {
		parts = append(parts, words(k.key)+" "+decimalText(k.n))
	}
	return "saved " + count(messages, "message", "messages") + " to " + path + notes(parts)
}

// ---- counts and summary ---------------------------------------------------------------------------------------------

type counted[N integer] struct {
	key string
	n   N
}

// ranked sorts by number, the most first; equal numbers by key.
func ranked[N integer](counts map[string]N) []counted[N] {
	out := make([]counted[N], 0, len(counts))
	for key, n := range counts {
		out = append(out, counted[N]{key, n})
	}
	slices.SortFunc(out, func(a, b counted[N]) int {
		return cmp.Or(cmp.Compare(b.n, a.n), strings.Compare(a.key, b.key))
	})
	return out
}

// countList is "4 semi-trailers, 1 car, 2 not known".
func countList[N integer](counts map[string]N, say func(key string, n N) string) string {
	var parts []string
	var unknown N
	for _, c := range ranked(counts) {
		if notKnownKeys[c.key] {
			unknown += c.n
		} else if c.n > 0 {
			parts = append(parts, say(c.key, c.n))
		}
	}
	if unknown > 0 {
		parts = append(parts, decimalText(unknown)+" not known")
	}
	return strings.Join(parts, ", ")
}

func typeList[N integer](counts map[string]N) string {
	return countList(counts, func(key string, n N) string { return count(n, noun(key, ""), plural(key)) })
}

func loadList[N integer](counts map[string]N) string {
	return countList(counts, func(key string, n N) string { return decimalText(n) + " " + stateWords(key) })
}

// stayWords is ", stay 6 min 3 s on average, 1 h 12 min at most".
func stayWords(b *CountBucket) string {
	var parts []string
	if b.MeanS != nil {
		parts = append(parts, duration(*b.MeanS)+" on average")
	}
	if b.LongestS != nil {
		parts = append(parts, duration(*b.LongestS)+" at most")
	}
	if len(parts) == 0 {
		return ""
	}
	return ", stay " + strings.Join(parts, ", ")
}

// cameAndLeft is "3 came, 2 left".
func cameAndLeft(b *CountBucket) string {
	return decimalText(b.Arrived) + " came, " + decimalText(b.Left) + " left"
}

// describeCounts is a line with the totals, the types, the loads, and (of several) one for every stretch in which
// something came or left.
func describeCounts(c *Counts) string {
	head := orText(c.Place, "all places") + ", " + kindWords(c.Kind)
	if c.Start != nil && c.End != nil {
		head += ", " + span(*c.Start, *c.End)
	}
	head += ": " + cameAndLeft(&c.Total) + stayWords(&c.Total)
	var lines []string
	if types := typeList(c.Total.ByType); types != "" {
		lines = append(lines, "types: "+types)
	}
	if loads := loadList(c.Total.ByLoad); loads != "" {
		lines = append(lines, "loads: "+loads)
	}
	for i := range c.Buckets {
		b := &c.Buckets[i]
		if len(c.Buckets) > 1 && (b.Arrived != 0 || b.Left != 0) && b.Start != nil && b.End != nil {
			lines = append(lines, span(*b.Start, *b.End)+": "+cameAndLeft(b))
		}
	}
	return withLines(head, lines)
}

// describeSummary is a few lines about many visits.
func describeSummary(s *Summary) string {
	if s.Visits == 0 {
		return "no visits"
	}
	kinds := "kind not known"
	if parts := vehiclesAndPeople(s.Vehicles, s.People); len(parts) > 0 {
		kinds = joinAnd(parts)
	}
	head := count(s.Visits, "visit", "visits") + " (" + kinds + ")"
	if s.First != nil && s.Last != nil {
		head += ", " + span(*s.First, *s.Last)
	}
	finished := decimalText(s.Closed) + " finished (" + decimalText(s.Complete) + " complete, " +
		decimalText(s.Closed-s.Complete) + " not complete)"
	if s.Open != 0 {
		finished += ", " + decimalText(s.Open) + " still here"
	}
	lines := []string{head, finished}
	add := func(what string, parts []string, between string) {
		if len(parts) > 0 {
			lines = append(lines, what+": "+strings.Join(parts, between))
		}
	}
	if len(s.Types) > 0 {
		lines = append(lines, "types: "+typeList(s.Types))
	}
	if len(s.Loads) > 0 {
		lines = append(lines, "loads: "+loadList(s.Loads))
	}
	var changes []string
	for _, change := range changeOrder {
		if n := s.LoadChanges[change]; n != 0 {
			said, ok := changeWords[change]
			if !ok {
				said = "not known"
			}
			changes = append(changes, decimalText(n)+" "+said)
		}
	}
	add("load changes", changes, ", ")
	if s.MeanS != nil && s.LongestS != nil {
		lines = append(lines, "stay: "+duration(*s.MeanS)+" on average, "+duration(*s.LongestS)+" at most ("+
			Or(s.LongestID, "")+")")
	}
	if s.Stops != 0 {
		var zones []string
		for _, z := range ranked(s.StopZones) {
			zones = append(zones, decimalText(z.n)+" on "+z.key)
		}
		lines = append(lines, "stops: "+decimalText(s.Stops)+", "+duration(s.StoppedS)+" in all"+notes(zones))
	}
	perKey := func(counts map[string]int) []string {
		var parts []string
		for _, c := range ranked(counts) {
			parts = append(parts, c.key+" "+decimalText(c.n))
		}
		return parts
	}
	add("cameras", perKey(s.Cameras), ", ")
	add("places", perKey(s.Places), ", ")
	var why []string
	for _, d := range ranked(s.Doubts) {
		why = append(why, decimalText(d.n)+" because "+wordsOf(doubtText, d.key))
	}
	add("not complete", why, "; ")
	return strings.Join(lines, "\n")
}

package pdiggeroutdoors

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/bridge"
)

const (
	// nowMS: a "now" message says what was there for this long; the history of a place with a camera reaches this far
	// past its newest data.
	nowMS = 5000
	// tickMS is the unit's step: at a place that only has recordings, now is the newest data rounded down to a whole step.
	tickMS = 200
	// maxBuckets is the most buckets of one answer.
	maxBuckets = 1000
	// unknownKey is the type or the load of a visit whose type or load is not known, as a filter and in counts.
	unknownKey = "none"
)

var bucketMS = map[string]int64{"hour": hourMS, "day": dayMS}

// stateRanks order the states of a visit's version.
var stateRanks = map[string]int64{"closed": 1, "merged": 2}

// visitAsk and eventAsk say which visits and events are asked for.
type (
	visitAsk = bridge.VisitAsk
	eventAsk = bridge.EventAsk
)

func wantsVisit(a *visitAsk, v *Visit) bool {
	return asked(a.Place, v.Place) &&
		(a.Stream == "" || slices.ContainsFunc(v.Cameras, func(c CameraView) bool { return c.Stream == a.Stream })) &&
		asked(a.Kind, v.Kind) &&
		(a.Type == "" || orText(v.Type, unknownKey) == a.Type) &&
		(a.Load == "" || hasLoad(v) && loadState(v, unknownKey) == a.Load) &&
		(a.State == "" && v.State != "merged" || a.State == v.State) &&
		(a.Zone == "" || inZone(v, a.Zone)) &&
		(a.Complete == nil || v.Complete == *a.Complete) &&
		(a.MinS == nil || Or(v.DurationS, 0) >= *a.MinS) &&
		(a.Start == nil || v.End == nil || !v.End.Before(*a.Start)) &&
		(a.End == nil || v.Start.UnixMilli() <= lastMS(*a.End))
}

// asked says whether a value is the one asked for ("" is any).
func asked(wanted string, v *string) bool { return wanted == "" || v != nil && *v == wanted }

// inZone says whether a visit was in a zone at some time.
func inZone(v *Visit, zone string) bool {
	return slices.ContainsFunc(v.Zones, func(z ZoneStay) bool { return z.Zone == zone })
}

func wantsEvent(a *eventAsk, e *Event) bool {
	return asked(a.Place, e.Place) &&
		asked(a.Stream, e.Stream) &&
		asked(a.Visit, e.Visit) &&
		(a.Kind == "" || e.Kind == a.Kind) &&
		(a.Start == nil || !e.Time.Before(*a.Start)) &&
		(a.End == nil || e.Time.UnixMilli() <= lastMS(*a.End))
}

// ordered is a map that keeps the order in which its keys came.
type ordered[V any] struct {
	keys []string
	of   map[string]V
}

func (o *ordered[V]) get(key string) (V, bool) {
	v, ok := o.of[key]
	return v, ok
}

func (o *ordered[V]) set(key string, v V) {
	if o.of == nil {
		o.of = map[string]V{}
	}
	if _, ok := o.of[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.of[key] = v
}

func (o *ordered[V]) values() []V {
	out := make([]V, len(o.keys))
	for i, key := range o.keys {
		out[i] = o.of[key]
	}
	return out
}

func (o *ordered[V]) copied() *ordered[V] {
	out := &ordered[V]{}
	for _, key := range o.keys {
		out.set(key, o.of[key])
	}
	return out
}

// aligned is an alignment, and from when it counts.
type aligned struct {
	at *time.Time
	a  *Alignment
}

// history is what is known after some messages. It answers as the unit does, so a saved recording and the unit it came
// from give the same results.
type history struct {
	names      *Names
	saved      *RecordingHeader // of a saved stretch of time: only what its times hold
	kinds      []string         // the kinds of message the recording was saved with (none: all)
	places     ordered[*Place]
	streams    ordered[*Stream]
	visits     ordered[*Visit]
	closings   ordered[*Visit]
	events     []*Event
	alignments ordered[[]aligned]
	nows       ordered[[]*Now]
}

// newHistory makes one; stretch: of a saved stretch of time only what its header's times hold.
func newHistory(header *RecordingHeader, stretch bool) *history {
	h := &history{names: header.Names()}
	if header == nil {
		return h
	}
	if stretch && (header.Start != nil || header.End != nil) {
		h.saved = header
	}
	h.kinds = header.Kinds
	for _, p := range header.Places {
		h.places.set(p.ID, p)
	}
	for _, s := range header.Streams {
		h.streams.set(s.ID, s)
	}
	for _, a := range header.Alignments {
		h.alignments.set(a.Place, []aligned{{a.Updated, a}})
	}
	return h
}

// Add takes one more message, in the order of the log.
func (h *history) Add(m Message) {
	switch m := m.(type) {
	case *VisitMessage:
		h.AddVisit(m.Visit)
	case *EventMessage:
		h.events = append(h.events, m.Event)
	case *AlignmentMessage:
		at := m.Alignment.Updated
		if at == nil {
			at = m.Time()
		}
		known, _ := h.alignments.get(m.Alignment.Place)
		h.alignments.set(m.Alignment.Place, append(known, aligned{at, m.Alignment}))
	case *StreamMessage:
		h.streams.set(m.Stream.ID, m.Stream)
	case *NowMessage:
		if m.Now.Time != nil {
			known, _ := h.nows.get(m.Now.Place)
			h.nows.set(m.Now.Place, append(known, m.Now))
		}
	}
}

// AddVisit takes a version of a visit: the highest rev counts, then the last state, then the later message.
func (h *history) AddVisit(v *Visit) {
	if known, ok := h.visits.get(v.ID); !ok || versionOf(v).compare(versionOf(known)) >= 0 {
		h.visits.set(v.ID, v)
	}
	if _, ok := h.closings.get(v.ID); !ok && v.State == "closed" {
		h.closings.set(v.ID, v)
	}
}

// ---- what there is --------------------------------------------------------------------------------------------------

// Places are all places, Streams all streams.
func (h *history) Places() []*Place { return h.allPlaces().values() }

func (h *history) Streams() []*Stream { return h.allStreams().values() }

// allPlaces are the places of the header, then those only the messages name.
func (h *history) allPlaces() *ordered[*Place] {
	known := h.places.copied()
	var names []string
	for _, v := range h.visits.values() {
		if v.Place != nil {
			names = append(names, *v.Place)
		}
	}
	var streams []*Stream // looked for once, when a place needs them
	for _, id := range slices.Concat(names, h.alignments.keys, h.nows.keys) {
		if _, ok := known.get(id); ok {
			continue
		}
		if streams == nil {
			streams = h.allStreams().values()
		}
		its := []any{}
		for _, s := range streams {
			if s.Place != nil && *s.Place == id {
				its = append(its, s.ID)
			}
		}
		p, _ := readPlace(map[string]any{"id": id, "name": id, "streams": its, "live": false})
		known.set(id, p)
	}
	return known
}

// allStreams are the streams of the header and of the messages, then those only the visits name.
func (h *history) allStreams() *ordered[*Stream] {
	known := h.streams.copied()
	for _, v := range h.visits.values() {
		for _, c := range v.Cameras {
			if _, ok := known.get(c.Stream); !ok {
				s, _ := readStream(map[string]any{"id": c.Stream, "name": c.Stream, "place": orNil(v.Place),
					"kind": "recording", "state": "stored"})
				known.set(c.Stream, s)
			}
		}
	}
	return known
}

func (h *history) Place(id string) (*Place, error) { return found(h.allPlaces(), id, "place") }

func (h *history) Stream(id string) (*Stream, error) { return found(h.allStreams(), id, "stream") }

func (h *history) Visit(id string) (*Visit, error) { return found(&h.visits, id, "visit") }

func found[T any](items *ordered[*T], id, what string) (*T, error) {
	if v, ok := items.get(id); ok {
		return v, nil
	}
	e := badParam(what, "no %s %s", what, quoted(id))
	e.Code, e.Status = CodeNotFound, 404
	return nil, e
}

// check is the place and the stream that filter a list: the unit's, and the stream at the place (a wrong one is an
// invalid_param, as the unit says; where an id is part of what is asked for, it is not_found).
func (h *history) check(place, stream string) error {
	if place != "" {
		if err := oneOf(h.allPlaces().keys, place, "place"); err != nil {
			return err
		}
	}
	if stream == "" {
		return nil
	}
	if err := oneOf(h.allStreams().keys, stream, "stream"); err != nil {
		return err
	}
	if s, _ := h.Stream(stream); place != "" && s.Place != nil && *s.Place != place {
		return badParam("stream", "stream %s is not at place %s", quoted(stream), quoted(place))
	}
	return nil
}

// oneOf is an invalid_param error unless the id is one of the ids.
func oneOf(ids []string, id, what string) error {
	if slices.Contains(ids, id) {
		return nil
	}
	return badParam(what, "%s is %s, not %s", what, strings.Join(ids, ", "), quoted(id))
}

// Holds is a no_data error when the recording was saved without this kind of message: its header's kinds leave it out,
// and it holds none.
func (h *history) Holds(kind string) error {
	held := len(h.events) > 0
	if kind == "visit" {
		held = len(h.visits.keys) > 0
	}
	if len(h.kinds) > 0 && !slices.Contains(h.kinds, kind) && !held {
		return noData("the recording holds no %ss: it was saved without them", kind)
	}
	return nil
}

// recorded says whether a place only has recordings: the recording names its streams, and none is a camera. Then its
// history ends with its data, as the unit's does once they are over.
func (h *history) recorded(place string) bool {
	named, camera := false, false
	for _, s := range h.streams.values() {
		if s.Place != nil && *s.Place == place {
			named, camera = true, camera || Or(s.Kind, "") == "camera"
		}
	}
	return named && !camera
}

// noData is the error when there is nothing.
func noData(format string, args ...any) *Error {
	e := failure(CodeNoData, format, args...)
	e.Status = 404
	return e
}

// Bounds are the first and the newest data of a place or a stream ("" is all); a no_data error when there is none.
func (h *history) Bounds(place, stream string) (first, newest time.Time, err error) {
	none := true
	note := func(t time.Time) {
		if none || t.Before(first) {
			first = t
		}
		if none || t.After(newest) {
			newest = t
		}
		none = false
	}
	visits, events := visitAsk{Place: place, Stream: stream}, eventAsk{Place: place, Stream: stream}
	for _, v := range h.visits.values() {
		if wantsVisit(&visits, v) {
			note(v.Start)
			note(lastSeen(v))
		}
	}
	for _, e := range h.events {
		if wantsEvent(&events, e) {
			note(e.Time)
		}
	}
	for _, id := range h.nows.keys {
		if stream == "" && (place == "" || place == id) {
			for _, n := range h.nows.of[id] {
				note(*n.Time)
			}
		}
	}
	if h.saved != nil {
		for _, t := range h.saved.timesOf(place, stream) {
			note(t)
		}
		if start := h.saved.Start; start != nil && start.After(first) {
			first = *start
		}
		if end := h.saved.End; end != nil && end.Before(newest) {
			newest = *end
		}
	}
	if !none && !first.After(newest) {
		return first, newest, nil
	}
	what := "there is"
	if stream != "" {
		what = "stream " + quoted(stream) + " has"
	} else if place != "" {
		what = "place " + quoted(place) + " has"
	}
	return first, newest, noData("%s no data", what)
}

// timesOf are the first and the newest data that a header says of a place or a stream ("" is all places).
func (h *RecordingHeader) timesOf(place, stream string) (times []time.Time) {
	note := func(its bool, start, end *time.Time) {
		for _, t := range []*time.Time{start, end} {
			if its && t != nil {
				times = append(times, *t)
			}
		}
	}
	if stream != "" {
		for _, s := range h.Streams {
			note(s.ID == stream, s.Start, s.End)
		}
		return times
	}
	for _, p := range h.Places {
		note(place == "" || p.ID == place, p.Start, p.End)
	}
	return times
}

// Time is what a time parameter means here: the newest data stands for now.
func (h *history) Time(text, role, place, stream string) (time.Time, error) {
	first, newest, err := h.Bounds(place, stream)
	switch {
	case err != nil:
		return resolve(text, role, nil, nil)
	case stream == "":
		return resolve(text, role, &newest, nil)
	}
	return resolve(text, role, &newest, &first)
}

// ---- visits and events ----------------------------------------------------------------------------------------------

// Visits are the visits as they are known now, by start, then id. Nobody is still there at a time nothing is known of.
func (h *history) Visits(ask visitAsk) []*Visit {
	known := map[string]bool{}
	there := func(v *Visit) bool {
		if !wantsVisit(&ask, v) {
			return false
		}
		if ask.Start == nil || v.State != "open" {
			return true
		}
		place := Or(v.Place, "")
		if _, ok := known[place]; !ok {
			known[place] = h.known(place, *ask.Start)
		}
		return known[place]
	}
	return sorted(h.visits.values(), there, func(v *Visit) (int64, string) { return v.Start.UnixMilli(), v.ID })
}

// known says whether anything is known of a place ("" is all) at a time or later. A camera goes on when nothing is there.
func (h *history) known(place string, t time.Time) bool {
	camera := func(s *Stream) bool { return Or(s.Kind, "") == "camera" && Or(s.Place, "") == place }
	if slices.ContainsFunc(h.Streams(), camera) {
		place = ""
	}
	_, newest, err := h.Bounds(place, "")
	return err == nil && !t.After(newest)
}

// closed is every visit as it was when it closed, in the order they ended.
func (h *history) closed() []*Visit {
	return sorted(h.closings.values(), func(*Visit) bool { return true }, ended)
}

// Events are the events by time, then id.
func (h *history) Events(ask eventAsk) []*Event {
	return sorted(h.events, wants(&ask, wantsEvent), func(e *Event) (int64, string) { return e.Time.UnixMilli(), Or(e.ID, "") })
}

// wants says whether an item is asked for.
func wants[A, T any](ask *A, wants func(*A, *T) bool) func(*T) bool {
	return func(item *T) bool { return wants(ask, item) }
}

// sorted are the wanted items, by a time and an id.
func sorted[T any](items []*T, wants func(*T) bool, key func(*T) (int64, string)) []*T {
	var out []*T
	for _, item := range items {
		if wants(item) {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b *T) int {
		at, aID := key(a)
		bt, bID := key(b)
		return cmp.Or(cmp.Compare(at, bt), strings.Compare(aID, bID))
	})
	return out
}

// newestOf are the newest so many (all without a limit).
func newestOf[T any](items []T, limit *int) []T {
	if limit == nil {
		return items
	}
	return items[max(0, len(items)-*limit):]
}

// ---- one moment -----------------------------------------------------------------------------------------------------

// At is what was at a place (one that was looked up): as its last "now" message of the 5 s before says, else from the
// visits. At a place that only has recordings, a time after the newest data's step is told as of that step, and there is nothing after the
// newest data.
func (h *history) At(place string, t time.Time, kind, stream string) (*Now, error) {
	if err := h.Holds("visit"); err != nil {
		return nil, err
	}
	first, newest, err := h.Bounds(place, "")
	if err != nil {
		return nil, err
	}
	over, latest := h.recorded(place), shifted(newest, nowMS)
	if over {
		latest = newest
	}
	if h.saved != nil && h.saved.End != nil && latest.After(*h.saved.End) {
		latest = *h.saved.End
	}
	if t.Before(first) || t.After(latest) {
		return nil, noData("place %s has data from %s to %s", quoted(place), iso(first), iso(newest))
	}
	seen := t
	if tick := lastTick(newest); over && t.After(tick) {
		seen = tick
	}
	return h.picture(place, t, seen, kind, stream)
}

// picture is what was at a place at a time (seen), told as of another (t).
func (h *history) picture(place string, t, seen time.Time, kind, stream string) (*Now, error) {
	ms := seen.UnixMilli()
	var last *Now
	for _, n := range h.nows.of[place] {
		if age := ms - n.Time.UnixMilli(); age >= 0 && age <= nowMS && (last == nil || n.Time.After(*last.Time)) {
			last = n
		}
	}
	var raw map[string]any
	objects := []any{}
	if last != nil {
		raw = copyMap(last.Raw)
		for _, o := range last.Objects {
			objects = append(objects, o.Raw)
		}
	} else {
		raw = map[string]any{"place": place, "vehicles": int64(0), "people": int64(0), "alignment": nil}
		if a := h.alignmentAt(place, seen); a != nil {
			raw["alignment"] = briefOf(a)
		}
		here := visitAsk{Place: place}
		for _, v := range sorted(h.visits.values(), wants(&here, wantsVisit), func(v *Visit) (int64, string) { return 0, v.ID }) {
			if v.Start.After(seen) || v.End != nil && seen.After(*v.End) {
				continue
			}
			objects = append(objects, objectAt(v, seen))
			switch Or(v.Kind, "") {
			case "vehicle":
				raw["vehicles"] = raw["vehicles"].(int64) + 1
			case "person":
				raw["people"] = raw["people"].(int64) + 1
			}
		}
	}
	raw["objects"], raw["time"], raw["live"], raw["age_s"] = objects, iso(t), false, nil
	n, err := readNow(raw, h.names)
	return narrowed(n, kind, stream), err
}

// briefOf is an alignment in short.
func briefOf(a *Alignment) map[string]any {
	return map[string]any{"state": a.State, "text": orNil(a.Text)}
}

// Now is what was at a place at the end of the data; of a place that only has recordings, at its newest step.
func (h *history) Now(place, kind, stream string) (*Now, error) {
	if _, err := h.Place(place); err != nil {
		return nil, err
	}
	if err := h.Holds("visit"); err != nil {
		return nil, err
	}
	_, newest, err := h.Bounds(place, "")
	if err != nil {
		return nil, err
	}
	if !h.recorded(place) {
		return h.At(place, newest, kind, stream)
	}
	tick := lastTick(newest)
	return h.picture(place, tick, tick, kind, stream)
}

// lastTick is the last whole step of the unit (tickMS) at or before a time.
func lastTick(t time.Time) time.Time {
	ms := t.UnixMilli()
	return fromMS(ms - floorMod(ms, tickMS))
}

// alignmentAt is the alignment a place had at a time (one without a time counts for all times), or nil.
func (h *history) alignmentAt(place string, t time.Time) *Alignment {
	var last *Alignment
	for _, known := range h.alignments.of[place] {
		if known.at == nil || !known.at.After(t) {
			last = known.a
		}
	}
	return last
}

// Alignment is the last alignment of a place.
func (h *history) Alignment(place string) (*Alignment, error) {
	if known := h.alignments.of[place]; len(known) > 0 {
		return known[len(known)-1].a, nil
	}
	p, err := h.Place(place)
	if err != nil {
		return nil, err
	}
	if p.Alignment == nil || p.Alignment.State == nil {
		return nil, noData("place %s has no alignment", quoted(place))
	}
	return readAlignment(map[string]any{"place": place, "state": *p.Alignment.State, "reference": nil,
		"units": orNil(p.Units), "updated": nil, "text": orNil(p.Alignment.Text), "streams": []any{}, "pairs": []any{}})
}

// ---- counts ---------------------------------------------------------------------------------------------------------

// Counts are how many came and left, in all and by the hour or day of UTC. Without a start or an end, that of the data.
func (h *history) Counts(ask visitAsk, start, end *time.Time, bucket string) (*Counts, error) {
	if err := h.Holds("visit"); err != nil { // before the data's own times stand in for those not given
		return nil, err
	}
	if start == nil || end == nil { // what is not given is the data's, or the other end where all the data is beyond that
		first, newest, err := h.Bounds(ask.Place, ask.Stream)
		if err != nil {
			return nil, err
		}
		if start == nil && end != nil && end.Before(first) {
			first = *end
		}
		if end == nil && start != nil && start.After(newest) {
			newest = *start
		}
		start, end = Ptr(Or(start, first)), Ptr(Or(end, newest))
	}
	return countVisits(h.Visits(ask), someText(ask.Place), ask.Kind, *start, *end, bucket)
}

// visitStates are the states a visit can be in.
var visitStates = []string{"open", "closed", "merged"}

// checkState refuses a state that the unit does not know, in its words.
func checkState(state string) error {
	if state == "" || slices.Contains(visitStates, state) {
		return nil
	}
	return badParam("state", "state is %s, not %s", strings.Join(visitStates, ", "), quoted(state))
}

// minSPattern is a shortest stay as the unit takes it: a number from 0 to 1e8, written as the yard sends it.
var minSPattern = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,20})?$`)

// checkMinS refuses a shortest stay that the unit does not take, in its words.
func checkMinS(minS *float64) error {
	if minS == nil {
		return nil
	}
	text := strconv.FormatFloat(*minS, 'f', -1, 64)
	if minSPattern.MatchString(text) && *minS <= 1e8 {
		return nil
	}
	return badParam("min_s", "min_s is a number of seconds from 0 to 1e+08, not %s", quoted(text[:min(len(text), 40)]))
}

// narrowed is a picture of a place with only its vehicles or people, and only what one stream sees; as it is without
// both.
func narrowed(n *Now, kind, stream string) *Now {
	if n == nil || kind == "" && stream == "" {
		return n
	}
	kept, objects := []YardObject{}, []any{}
	for _, o := range n.Objects {
		_, tracked := o.Tracks[stream]
		if asked(kind, o.Kind) && (stream == "" || tracked || slices.Contains(o.Cameras, stream)) {
			kept, objects = append(kept, o), append(objects, o.Raw)
		}
	}
	raw := copyMap(n.Raw)
	raw["objects"] = objects
	raw["vehicles"], raw["people"] = countKinds(kept)
	out, _ := readNow(raw, n.Names)
	return out
}

// countVisits counts as the unit does: a visit came at its start and left at its end; types and loads are of those that
// came, the stays of those that left. The last moment counts in, unless a bucket starts there.
func countVisits(visits []*Visit, place *string, kind string, start, end time.Time, bucket string) (*Counts, error) {
	lo := start.UnixMilli()
	hi := max(lo, end.UnixMilli())
	lastOf := func(step int64) int64 { // the last moment that counts
		if floorMod(hi, step) == 0 && hi > lo {
			return hi - 1
		}
		return hi
	}
	howMany := func(step int64) int64 { return floorDiv(lastOf(step), step) - floorDiv(lo, step) + 1 }
	if bucket == "" { // days when there would be too many hours
		bucket = "hour"
		if howMany(bucketMS["hour"]) > maxBuckets {
			bucket = "day"
		}
	}
	step, ok := bucketMS[bucket]
	if !ok {
		return nil, badParam("bucket", "bucket is hour or day, not %s", quoted(bucket))
	}
	last, firstBucket, n := lastOf(step), floorDiv(lo, step), howMany(step)
	if n > maxBuckets {
		more := " or bucket=day"
		if bucket == "day" {
			more = ""
		}
		return nil, badParam("bucket", "more than %d buckets: ask for a shorter time%s", maxBuckets, more)
	}
	buckets := make([]tally, n)
	var total tally
	for _, v := range visits {
		if v.State == "merged" {
			continue
		}
		if came := v.Start.UnixMilli(); lo <= came && came <= last {
			buckets[floorDiv(came, step)-firstBucket].came(v)
			total.came(v)
		}
		if v.State != "closed" || v.End == nil {
			continue
		}
		if left := v.End.UnixMilli(); lo <= left && left <= last {
			buckets[floorDiv(left, step)-firstBucket].gone(v)
			total.gone(v)
		}
	}
	rows := make([]any, n)
	for i := range buckets {
		row := buckets[i].data()
		row["start"] = iso(fromMS(max(lo, (firstBucket+int64(i))*step)))
		row["end"] = iso(fromMS(min(hi, (firstBucket+int64(i)+1)*step)))
		rows[i] = row
	}
	return readCounts(map[string]any{"place": orNil(place), "kind": orNil(someText(kind)), "from": iso(fromMS(lo)),
		"to": iso(fromMS(hi)), "bucket": bucket, "buckets": rows, "total": total.data()})
}

// tally is what came and left in one stretch of time.
type tally struct {
	arrived, left int64
	types, loads  map[string]any
	stays         []int64
}

func (t *tally) came(v *Visit) {
	if t.arrived == 0 {
		t.types, t.loads = map[string]any{}, map[string]any{}
	}
	t.arrived++
	more := func(counts map[string]any, key string) {
		n, _ := counts[key].(int64)
		counts[key] = n + 1
	}
	more(t.types, orText(v.Type, unknownKey))
	if hasLoad(v) {
		more(t.loads, loadState(v, unknownKey))
	}
}

func (t *tally) gone(v *Visit) {
	t.left++
	t.stays = append(t.stays, roundHalfUp(float64(Or(v.DurationS, 0)*1000)))
}

func (t *tally) data() map[string]any {
	out := map[string]any{"arrived": t.arrived, "left": t.left, "by_type": copyMap(t.types), "by_load": copyMap(t.loads),
		"longest_s": nil, "mean_s": nil}
	if len(t.stays) > 0 {
		sum := int64(0)
		for _, stay := range t.stays {
			sum += stay
		}
		out["longest_s"] = float64(slices.Max(t.stays)) / 1000
		out["mean_s"] = float64(roundHalfUp(float64(sum)/float64(len(t.stays)))) / 1000
	}
	return out
}

// floorDiv divides and rounds down, floorMod is what is left over.
func floorDiv(a, b int64) int64 { return (a - floorMod(a, b)) / b }

func floorMod(a, b int64) int64 { return ((a % b) + b) % b }

// lastMS is the last millisecond of a stretch of time: its end counts in, unless it is midnight (UTC), so that days
// share nothing.
func lastMS(end time.Time) int64 {
	ms := end.UnixMilli()
	if floorMod(ms, dayMS) == 0 {
		return ms - 1
	}
	return ms
}

// version orders a visit's versions: by its rev, then by its state.
type version struct{ rev, rank int64 }

// noVersion is older than every version of a visit.
var noVersion = version{-1, -1}

func (a version) compare(b version) int {
	return cmp.Or(cmp.Compare(a.rev, b.rev), cmp.Compare(a.rank, b.rank))
}

func versionOf(v *Visit) version { return version{Or(v.Rev, 0), stateRanks[v.State]} }

// lastSeen is the newest time a visit tells of.
func lastSeen(v *Visit) time.Time {
	if v.End != nil {
		return *v.End
	}
	return shifted(v.Start, roundHalfUp(float64(Or(v.DurationS, 0)*1000)))
}

// ended is what orders visits by their end.
func ended(v *Visit) (int64, string) { return Or(v.End, v.Start).UnixMilli(), v.ID }

// within says whether a part of a visit holds a time.
func within(start, end *time.Time, t time.Time) bool {
	return start != nil && !start.After(t) && (end == nil || !t.After(*end))
}

// objectAt is what a visit says about its object at a time: no position, but the rest.
func objectAt(v *Visit, t time.Time) map[string]any {
	o := map[string]any{
		"id": v.ID, "visit": v.ID, "kind": orNil(v.Kind), "type": orNil(v.Type), "label": orNil(v.Label),
		"type_sure": orNil(v.TypeSure), "description": orNil(v.Description), "position": nil, "heading_deg": nil,
		"size_m": nil, "speed_mps": nil, "state": "unknown", "since": nil, "boxes": map[string]any{}, "load": nil,
		"cargo": nil,
	}
	if i := slices.IndexFunc(v.Stops, func(s Stop) bool { return within(&s.Start, s.End, t) }); i >= 0 {
		o["state"], o["since"] = "standing", iso(v.Stops[i].Start)
	}
	if v.Load != nil {
		o["load"] = v.Load.Raw
	}
	if v.Cargo != nil {
		o["cargo"] = v.Cargo.Raw
	}
	cameras, tracks, zones := []any{}, map[string]any{}, []any{}
	seen, known := v.Start, false
	for _, c := range v.Cameras {
		if within(c.Start, c.End, t) {
			cameras = append(cameras, c.Stream)
			if n := len(c.Tracks); n > 0 {
				tracks[c.Stream] = c.Tracks[n-1]
			}
		}
		if c.End != nil && !c.End.After(t) && (!known || c.End.After(seen)) {
			seen, known = *c.End, true
		}
	}
	if len(cameras) > 0 {
		seen = t
	}
	for _, z := range v.Zones {
		if within(&z.Start, z.End, t) && !slices.Contains(zones, any(z.Zone)) {
			zones = append(zones, z.Zone)
		}
	}
	o["cameras"], o["tracks"], o["zones"], o["seen"] = cameras, tracks, zones, iso(seen)
	return o
}

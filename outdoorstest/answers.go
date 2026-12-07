package outdoorstest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/bridge"
)

const (
	apiBase    = "/api/v3"
	pageSize   = 200
	pictureGap = 10 * time.Second
	// the most seconds of some parameters
	mostMinS, mostEvery, mostStep = 1e8, 86400, 3600
)

var errRefused = errors.New("connection refused")

// jpeg is the fake's only picture: 16 x 9 grey pixels.
var jpeg = func() []byte {
	b, err := base64.StdEncoding.DecodeString("" +
		"/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDABQODxIPDRQSEBIXFRQYHjIhHhwcHj0sLiQySUBMS0dARkVQWnNiUFVtVkVGZIhlbXd7gYKBTmCNl4x9" +
		"lnN+gXz/2wBDARUXFx4aHjshITt8U0ZTfHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHx8fHz/wAARCAAJABAD" +
		"ASIAAhEBAxEB/8QAFQABAQAAAAAAAAAAAAAAAAAAAAP/xAAUEAEAAAAAAAAAAAAAAAAAAAAA/8QAFQEBAQAAAAAAAAAAAAAAAAAAAAH/xAAUEQEA" +
		"AAAAAAAAAAAAAAAAAAAA/9oADAMBAAIRAxEAPwCYCD//2Q==")
	must(err)
	return b
}()

// query are the parameters of a request.
type query map[string]string

// operation is one of the API's: its path, the parameters it takes, and what answers it (args are the names in its path).
type operation struct {
	path   string
	params []string
	answer func(f *FakeUnit, q query, args []string) (*http.Response, error)
}

// operations are all 22, by name. (The answers use it, so it is filled in below.)
var operations map[string]operation

func init() {
	operations = map[string]operation{
		"getRoot":     {"/", nil, (*FakeUnit).getRoot},
		"getOpenApi":  {"/openapi.json", nil, (*FakeUnit).getOpenAPI},
		"getHealth":   {"/health", nil, (*FakeUnit).getHealth},
		"getMetrics":  {"/metrics", nil, (*FakeUnit).getMetrics},
		"listStreams": {"/streams", []string{"place", "kind"}, (*FakeUnit).listStreams},
		"getStream":   {"/streams/{stream}", nil, (*FakeUnit).getStream},
		"listStreamFrames": {"/streams/{stream}/frames",
			[]string{"from", "to", "limit", "cursor", "layers", "every"}, (*FakeUnit).listStreamFrames},
		"getFrame":         {"/streams/{stream}/frames/{g}", []string{"layers"}, (*FakeUnit).getFrame},
		"streamFrames":     {"/streams/{stream}/live", []string{"layers", "max_s"}, (*FakeUnit).streamFrames},
		"getStreamPicture": {"/streams/{stream}/picture", []string{"at"}, (*FakeUnit).getStreamPicture},
		"listPlaces":       {"/places", nil, (*FakeUnit).listPlaces},
		"getPlace":         {"/places/{place}", nil, (*FakeUnit).getPlace},
		"getNow":           {"/places/{place}/now", []string{"at", "kind"}, (*FakeUnit).getNow},
		"getAlignment":     {"/places/{place}/alignment", nil, (*FakeUnit).getAlignment},
		"listVisits": {"/visits", []string{"place", "stream", "kind", "type", "load", "state", "zone", "complete",
			"min_s", "from", "to", "order", "limit", "cursor"}, (*FakeUnit).listVisits},
		"getVisit":        {"/visits/{visit}", nil, (*FakeUnit).getVisit},
		"getVisitPath":    {"/visits/{visit}/path", []string{"step"}, (*FakeUnit).getVisitPath},
		"getVisitPicture": {"/visits/{visit}/picture", []string{"when"}, (*FakeUnit).getVisitPicture},
		"listEvents": {"/events", []string{"place", "stream", "visit", "kind", "from", "to", "order", "limit", "cursor"},
			(*FakeUnit).listEvents},
		"getCounts": {"/counts", []string{"place", "kind", "zone", "min_s", "from", "to", "bucket"},
			(*FakeUnit).getCounts},
		"live":      {"/live", []string{"place", "stream", "kinds", "since", "max_s"}, (*FakeUnit).live},
		"exportLog": {"/export", []string{"place", "from", "to", "kinds"}, (*FakeUnit).exportLog},
	}
}

var (
	kinds        = []string{"vehicle", "person"}
	messageKinds = append(slices.Clone(loggedKinds), "now")
	eventKinds   = []string{"arrived", "left", "moving", "stopped", "reversing", "entered", "exited", "crossed", "load",
		"type", "cargo", "stream_up", "stream_down", "aligned", "alignment_weak"}
	wholePattern   = regexp.MustCompile(`^[0-9]{1,9}$`)
	secondsPattern = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,20})?$`)
	visitPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:@-]{0,95}$`)
	framePattern   = regexp.MustCompile(`^[0-9]{1,15}$`)
	idPattern      = regexp.MustCompile(`^[0-9]{1,18}$`)
)

// refusal is the reply that an error of the unit is.
func refusal(e *outdoors.Error) *http.Response {
	status := e.Status
	if status == 0 {
		status = http.StatusBadRequest
		if e.Code == outdoors.CodeNoData {
			status = http.StatusNotFound
		}
	}
	said := map[string]any{"code": e.Code, "message": e.Message, "field": nil, "retry_ms": e.RetryMS}
	if e.Field != "" {
		said["field"] = e.Field
	}
	r := JSONReply(status, map[string]any{"error": said})
	if e.RetryMS != nil {
		r.Header.Set("Retry-After", strconv.FormatInt(max(1, (*e.RetryMS+999)/1000), 10))
	}
	return r
}

func bad(field, format string, args ...any) error {
	return &outdoors.Error{Status: 400, Code: outdoors.CodeInvalidParam, Message: fmt.Sprintf(format, args...), Field: field}
}

func noData(format string, args ...any) error {
	return &outdoors.Error{Status: 404, Code: outdoors.CodeNoData, Message: fmt.Sprintf(format, args...)}
}

// RoundTrip answers a request.
func (f *FakeUnit) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	r, err := f.answer(req)
	if err != nil {
		return nil, err
	}
	r.Request = req
	if b, ok := r.Body.(*body); ok {
		b.ctx = req.Context()
	}
	return r, nil
}

func (f *FakeUnit) answer(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name, args, err := route(req.Method, req.URL.EscapedPath())
	var q query
	if err == nil {
		q, err = readParams(req.URL.RawQuery, operations[name].params)
	}
	seen := Seen{Operation: name, Path: req.URL.Path, Params: map[string]string{}, Header: req.Header.Clone()}
	for k, v := range q {
		seen.Params[k] = v
	}
	if err != nil {
		seen.Operation = ""
	}
	f.requests = append(f.requests, seen)
	if err != nil {
		return f.signed(refusal(outdoors.AsError(err))), nil
	}
	if known := f.faults[name]; known != nil && len(known.replies) > 0 {
		reply := known.replies[0]
		known.replies = known.replies[1:]
		r, err := reply()
		if err != nil {
			return nil, err
		}
		return f.signed(r), nil
	}
	if last := req.Header.Get("Last-Event-ID"); name == "live" && last != "" {
		q["Last-Event-ID"] = last
	}
	r, err := operations[name].answer(f, q, args)
	if err != nil {
		r = refusal(outdoors.AsError(err))
	}
	return f.signed(r), nil
}

func (f *FakeUnit) signed(r *http.Response) *http.Response {
	if r.Header == nil {
		r.Header = http.Header{}
	}
	r.Header.Set("X-OM3-Boot", f.boot)
	return r
}

// route is the operation of a path, and the names in it.
func route(method, path string) (string, []string, error) {
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		return "", nil, &outdoors.Error{Status: 405, Code: outdoors.CodeMethodNotAllowed, Message: "only GET, HEAD, OPTIONS"}
	}
	if path == apiBase {
		path += "/"
	}
	if rest, ok := strings.CutPrefix(path, apiBase); ok {
		parts := strings.Split(rest, "/")
		for name, op := range operations {
			if args, ok := fits(strings.Split(op.path, "/"), parts); ok {
				return name, args, nil
			}
		}
	}
	return "", nil, &outdoors.Error{Status: 404, Code: outdoors.CodeNotFound, Message: "there is nothing here"}
}

// fits says whether a path is one of an operation, and gives the names in it.
func fits(wanted, parts []string) (args []string, ok bool) {
	if len(wanted) != len(parts) {
		return nil, false
	}
	for i, w := range wanted {
		if strings.HasPrefix(w, "{") && parts[i] != "" {
			name, err := url.PathUnescape(parts[i])
			must(err) // the request's path was escaped by net/url
			args = append(args, name)
		} else if w != parts[i] {
			return nil, false
		}
	}
	return args, true
}

// readParams reads the parameters, each of them once and not empty.
func readParams(raw string, allowed []string) (query, error) {
	q := query{}
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		name, value = unescaped(name), unescaped(value)
		_, twice := q[name]
		switch {
		case !slices.Contains(allowed, name):
			return nil, bad(name, "unknown parameter '%s'", name)
		case twice:
			return nil, bad(name, "%s is given more than once", name)
		case value == "":
			return nil, bad(name, "%s is empty", name)
		}
		q[name] = value
	}
	return q, nil
}

func unescaped(text string) string {
	if out, err := url.QueryUnescape(text); err == nil {
		return out
	}
	return text
}

// ---- parameters -----------------------------------------------------------------------------------------------------

// choice is a parameter that is one of these values; "" when it was not given.
func (q query) choice(name string, values ...string) (string, error) {
	v, ok := q[name]
	if ok && !slices.Contains(values, v) {
		return "", bad(name, "%s is %s, not '%s'", name, strings.Join(values, ", "), v)
	}
	return v, nil
}

// list is a parameter that is some of these values, with commas between them; all of them when it was not given.
func (q query) list(name string, values ...string) ([]string, error) {
	v, ok := q[name]
	if !ok {
		return values, nil
	}
	given := strings.Split(v, ",")
	for i, item := range given {
		if !slices.Contains(values, item) || slices.Contains(given[:i], item) {
			return nil, bad(name, "%s takes %s, not '%s'", name, strings.Join(values, ", "), v)
		}
	}
	return given, nil
}

func (q query) layers() ([]string, error) {
	if _, ok := q["layers"]; !ok {
		return []string{"clean"}, nil
	}
	return q.list("layers", "clean", "raw")
}

func (q query) whole(name string, usual, most int) (int, error) {
	v, ok := q[name]
	if !ok {
		return usual, nil
	}
	n, _ := strconv.Atoi(v)
	if !wholePattern.MatchString(v) || n < 1 || n > most {
		return 0, bad(name, "%s is a whole number from 1 to %d, not '%s'", name, most, v)
	}
	return n, nil
}

// orderAndLimit are the order of a page and how many it has, checked in this order (as the unit does).
func (q query) orderAndLimit() (order string, limit int, err error) {
	if order, err = q.choice("order", "asc", "desc"); err == nil {
		limit, err = q.whole("limit", 50, pageSize)
	}
	return order, limit, err
}

func (q query) seconds(name string, most float64) (*float64, error) {
	v, ok := q[name]
	if !ok {
		return nil, nil
	}
	x, err := strconv.ParseFloat(v, 64)
	if err != nil || !secondsPattern.MatchString(v) || x > most {
		return nil, bad(name, "%s is a number of seconds from 0 to %.6g, not '%s'", name, most, v)
	}
	return &x, nil
}

func (f *FakeUnit) placeParam(q query) (string, error) {
	var ids []string
	for _, p := range f.history.Places() {
		ids = append(ids, p.ID)
	}
	return q.choice("place", ids...)
}

func (f *FakeUnit) streamParam(q query) (string, error) {
	var ids []string
	for _, s := range f.history.Streams() {
		ids = append(ids, s.ID)
	}
	return q.choice("stream", ids...)
}

// about are the place and the stream of a request, which must fit each other.
func (f *FakeUnit) about(q query) (place, stream string, err error) {
	if place, err = f.placeParam(q); err != nil {
		return "", "", err
	}
	if stream, err = f.streamParam(q); err != nil {
		return "", "", err
	}
	if at := f.placeOf(stream); place != "" && at != nil && *at != place {
		return "", "", bad("stream", "stream '%s' is not at place '%s'", stream, place)
	}
	return place, stream, nil
}

// placeOf is the place of a stream; nil when it has none, or there is no such stream.
func (f *FakeUnit) placeOf(stream string) *string {
	if s, err := f.history.Stream(stream); err == nil {
		return s.Place
	}
	return nil
}

// zoneParam is the zone parameter: one of the place's zones (of any place's, when none is named).
func (f *FakeUnit) zoneParam(q query, place string) (string, error) {
	var ids []string
	for _, p := range f.history.Places() {
		if place == "" || place == p.ID {
			for _, z := range p.Zones {
				ids = append(ids, z.ID)
			}
		}
	}
	slices.Sort(ids)
	return q.choice("zone", slices.Compact(ids)...)
}

// time is a time parameter; nil when it was not given.
func (f *FakeUnit) time(q query, name, place, stream string) (*time.Time, error) {
	text, ok := q[name]
	if !ok {
		return nil, nil
	}
	t, err := f.history.Time(text, name, place, stream)
	return &t, err
}

// interval is from and to.
func (f *FakeUnit) interval(q query, place, stream string) (lo, hi *time.Time, err error) {
	if lo, err = f.time(q, "from", place, stream); err != nil {
		return nil, nil, err
	}
	if hi, err = f.time(q, "to", place, stream); err != nil {
		return nil, nil, err
	}
	if lo != nil && hi != nil && lo.After(*hi) {
		return nil, nil, bad("from", "from (%s) is after to (%s)", isoTime(*lo), isoTime(*hi))
	}
	return lo, hi, nil
}

func between(t time.Time, lo, hi *time.Time) bool {
	return (lo == nil || !t.Before(*lo)) && (hi == nil || t.UnixMilli() <= bridge.LastMS(*hi))
}

// ---- pages ----------------------------------------------------------------------------------------------------------

// row is an item of a list, with what orders it.
type row struct {
	ms  int64
	id  string
	raw map[string]any
}

// after says whether a row comes after a place in a list.
func (r *row) after(mark *row) bool { return r.ms > mark.ms || r.ms == mark.ms && r.id > mark.id }

// cursor is what a cursor holds.
type cursor struct {
	Binding  uint32
	From, To *string
	MS       int64
	ID       string
}

// binding is what a cursor belongs to: the operation and all its parameters but the cursor and the page's length.
func binding(op string, args []string, q query) uint32 {
	given := query{}
	for k, v := range q {
		if k != "cursor" && k != "limit" {
			given[k] = v
		}
	}
	return crc32.ChecksumIEEE(encode([]any{op, args, given}))
}

// page is a page that is asked for: its interval, and after which item it starts (nil is the first).
type page struct {
	op            string
	args          []string
	q             query
	place, stream string
	lo, hi        *time.Time
	after         *row
}

func (f *FakeUnit) page(op string, args []string, q query, place, stream string) (*page, error) {
	p := &page{op: op, args: args, q: q, place: place, stream: stream}
	text, ok := q["cursor"]
	if !ok {
		var err error
		p.lo, p.hi, err = f.interval(q, place, stream)
		return p, err
	}
	var c cursor
	sent, err := base64.URLEncoding.DecodeString(text)
	if err == nil {
		err = json.Unmarshal(sent, &c)
	}
	switch {
	case err != nil:
		return nil, bad("cursor", "this is not a cursor of this unit")
	case c.Binding != binding(op, args, q):
		return nil, bad("cursor", "this cursor belongs to another query")
	}
	p.after = &row{ms: c.MS, id: c.ID}
	for text, t := range map[*string]**time.Time{c.From: &p.lo, c.To: &p.hi} {
		if text != nil {
			*t = bridge.ParseTime(*text)
		}
	}
	return p, nil
}

// reply is the page's reply; last is the last item on it when there are more.
func (f *FakeUnit) reply(p *page, items []any, last *row) (*http.Response, error) {
	out := map[string]any{"items": items, "next": nil, "from": nil, "to": nil}
	c := cursor{Binding: binding(p.op, p.args, p.q)}
	for name, side := range map[string]struct {
		t    *time.Time
		kept **string
	}{"from": {p.lo, &c.From}, "to": {p.hi, &c.To}} {
		if side.t != nil {
			text := isoTime(*side.t)
			out[name], *side.kept = text, &text
		}
	}
	if last != nil {
		c.MS, c.ID = last.ms, last.id
		out["next"] = base64.URLEncoding.EncodeToString(encode(c))
	}
	if first, newest, err := f.history.Bounds(p.place, p.stream); err == nil && (p.lo == nil || p.hi == nil) {
		lo, hi := outdoors.Or(p.lo, first), outdoors.Or(p.hi, newest)
		switch { // all the data lies beyond the end that was given: both are that one
		case lo.After(hi) && p.lo == nil:
			lo = hi
		case lo.After(hi):
			hi = lo
		}
		out["from"], out["to"] = isoTime(lo), isoTime(hi)
	}
	return JSONReply(http.StatusOK, out), nil
}

// sortedPage is a page of rows in the order of their time and id (asc or desc).
func (f *FakeUnit) sortedPage(p *page, order string, limit int, rows []row) (*http.Response, error) {
	down := order == "desc"
	if p.after != nil {
		rows = slices.DeleteFunc(rows, func(r row) bool {
			return down && !p.after.after(&r) || !down && !r.after(p.after)
		})
	}
	if down {
		slices.Reverse(rows)
	}
	var last *row
	if len(rows) > limit {
		rows = rows[:limit]
		last = &rows[limit-1]
	}
	items := make([]any, len(rows))
	for i, r := range rows {
		items[i] = r.raw
	}
	return f.reply(p, items, last)
}

// ---- the operations -------------------------------------------------------------------------------------------------

func ok(v any) (*http.Response, error) { return JSONReply(http.StatusOK, v), nil }

// newest is the unit's time: that of its newest data.
func (f *FakeUnit) newest() time.Time {
	if _, newest, err := f.history.Bounds("", ""); err == nil {
		return newest
	}
	usual := time.Date(2026, 12, 3, 5, 30, 0, 0, time.UTC)
	return outdoors.Or(f.header.Time, outdoors.Or(f.header.End, usual))
}

// unit is what the unit is called.
func (f *FakeUnit) unit() map[string]any {
	return map[string]any{"id": outdoors.Or(f.header.UnitID, "yard-unit"),
		"name": outdoors.Or(f.header.UnitName, "Yard unit")}
}

func (f *FakeUnit) getRoot(query, []string) (*http.Response, error) {
	var model any
	for _, s := range f.history.Streams() {
		if name := outdoors.Or(s.Model, ""); name != "" {
			model = map[string]any{"name": name, "version": name}
			break
		}
	}
	return ok(map[string]any{
		"api":     "pdigger-outdoors",
		"version": "3.0.0",
		"unit":    f.unit(),
		"boot":    f.boot,
		"time":    isoTime(f.newest()),
		"model":   model,
		"links":   map[string]any{"self": apiBase, "visits": apiBase + "/visits", "live": apiBase + "/live"},
		"limits":  map[string]any{"page": pageSize, "page_default": 50, "live_s": 3600},
	})
}

func (f *FakeUnit) getOpenAPI(query, []string) (*http.Response, error) {
	paths := map[string]any{}
	for name, op := range operations {
		paths[op.path] = map[string]any{"get": map[string]any{"operationId": name}}
	}
	info := map[string]any{"title": "pDigger Outdoors, yard unit API", "version": "3.0.0"}
	return ok(map[string]any{"openapi": "3.1.0", "info": info, "paths": paths})
}

func (f *FakeUnit) getHealth(query, []string) (*http.Response, error) {
	streams, places := map[string]any{}, map[string]any{}
	for _, s := range f.history.Streams() {
		streams[s.ID] = map[string]any{"state": s.State, "reason": ""}
	}
	for _, p := range f.history.Places() {
		var state *string
		if p.Alignment != nil {
			state = p.Alignment.State
		}
		places[p.ID] = map[string]any{"alignment": state}
	}
	return ok(map[string]any{"status": "ok", "boot": f.boot, "time": isoTime(f.newest()), "uptime_s": 60.0,
		"gather": map[string]any{"connected": true, "model": nil}, "streams": streams, "places": places})
}

func (f *FakeUnit) getMetrics(query, []string) (*http.Response, error) {
	var out bytes.Buffer
	fmt.Fprintf(&out, "# TYPE outdoors_visits gauge\noutdoors_visits %d\n", len(f.history.Visits(bridge.VisitAsk{})))
	for _, s := range f.history.Streams() {
		live := 0
		if outdoors.Or(s.State, "") == "live" {
			live = 1
		}
		fmt.Fprintf(&out, "outdoors_stream_live{stream=\"%s\"} %d\n", s.ID, live)
	}
	return response(http.StatusOK, http.Header{"Content-Type": {"text/plain"}}, io.NopCloser(&out)), nil
}

func (f *FakeUnit) listStreams(q query, _ []string) (*http.Response, error) {
	place, err := f.placeParam(q)
	if err != nil {
		return nil, err
	}
	kind, err := q.choice("kind", "camera", "recording")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, s := range f.history.Streams() {
		if (place == "" || place == outdoors.Or(s.Place, "")) && (kind == "" || kind == outdoors.Or(s.Kind, "")) {
			items = append(items, s.Raw)
		}
	}
	return ok(map[string]any{"items": items})
}

func (f *FakeUnit) getStream(_ query, args []string) (*http.Response, error) {
	s, err := f.history.Stream(args[0])
	if err != nil {
		return nil, err
	}
	return ok(s.Raw)
}

func (f *FakeUnit) listStreamFrames(q query, args []string) (*http.Response, error) {
	stream := args[0]
	if _, err := f.history.Stream(stream); err != nil {
		return nil, err
	}
	limit, err := q.whole("limit", 50, pageSize)
	if err != nil {
		return nil, err
	}
	every, err := q.seconds("every", mostEvery)
	if err != nil {
		return nil, err
	}
	layers, err := q.layers()
	if err != nil {
		return nil, err
	}
	p, err := f.page("listStreamFrames", args, q, "", stream)
	if err != nil {
		return nil, err
	}
	items := []any{}
	last, more := p.after, false
	for _, kept := range f.frames[stream][:f.head[stream]] {
		if !between(time.UnixMilli(kept.ms), p.lo, p.hi) || p.after != nil && kept.ms <= p.after.ms {
			continue
		}
		if every != nil && last != nil && float64(kept.ms-last.ms) < *every*1000-1 {
			continue
		}
		if len(items) == limit {
			more = true
			break
		}
		last = &row{ms: kept.ms}
		items = append(items, withLayers(kept.raw, layers))
	}
	if !more {
		last = nil
	}
	return f.reply(p, items, last)
}

// withLayers is a frame with the layers that were asked for.
func withLayers(raw map[string]any, layers []string) map[string]any {
	out := map[string]any{}
	wanted := slices.Contains(layers, "raw")
	if wanted {
		out["raw"] = nil
	}
	for k, v := range raw {
		if wanted || k != "raw" {
			out[k] = v
		}
	}
	return out
}

func (f *FakeUnit) getFrame(q query, args []string) (*http.Response, error) {
	stream, g := args[0], args[1]
	if _, err := f.history.Stream(stream); err != nil {
		return nil, err
	}
	layers, err := q.layers()
	if err != nil {
		return nil, err
	}
	if g != "latest" && !framePattern.MatchString(g) {
		return nil, bad("g", "g is a frame number or latest")
	}
	number, _ := strconv.ParseInt(g, 10, 64)
	var found map[string]any
	for _, kept := range f.frames[stream][:f.head[stream]] {
		if g == "latest" || kept.g == number {
			found = kept.raw
		}
	}
	if found == nil {
		return nil, noData("frame %s of '%s' is not kept", g, stream)
	}
	return ok(withLayers(found, layers))
}

func (f *FakeUnit) getStreamPicture(q query, args []string) (*http.Response, error) {
	stream := args[0]
	if _, err := f.history.Stream(stream); err != nil {
		return nil, err
	}
	first, newest, err := f.history.Bounds("", stream)
	if err != nil {
		return nil, err
	}
	asked, err := f.time(q, "at", "", stream)
	if err != nil {
		return nil, err
	}
	at := outdoors.Or(asked, newest)
	if at.Before(first.Add(-pictureGap)) || at.After(newest.Add(pictureGap)) {
		return nil, noData("stream '%s' has no picture within 10 s of %s", stream, isoTime(at))
	}
	if at.Before(first) {
		at = first
	}
	if at.After(newest) {
		at = newest
	}
	return picture(http.Header{"X-Om3-Time": {isoTime(at)}}), nil
}

func picture(header http.Header) *http.Response {
	header.Set("Content-Type", "image/jpeg")
	return response(http.StatusOK, header, io.NopCloser(bytes.NewReader(jpeg)))
}

func (f *FakeUnit) listPlaces(query, []string) (*http.Response, error) {
	items := []any{}
	for _, p := range f.history.Places() {
		items = append(items, p.Raw)
	}
	return ok(map[string]any{"items": items})
}

func (f *FakeUnit) getPlace(_ query, args []string) (*http.Response, error) {
	p, err := f.history.Place(args[0])
	if err != nil {
		return nil, err
	}
	return ok(p.Raw)
}

func (f *FakeUnit) getNow(q query, args []string) (*http.Response, error) {
	place := args[0]
	kind, err := q.choice("kind", kinds...)
	if err != nil {
		return nil, err
	}
	if _, err := f.history.Place(place); err != nil {
		return nil, err
	}
	at, err := f.time(q, "at", place, "")
	if err != nil {
		return nil, err
	}
	if at == nil {
		return ok(f.now(place, kind))
	}
	n, err := f.history.At(place, *at, kind, "")
	if err != nil {
		return nil, err
	}
	return ok(n.Raw)
}

// now is the newest picture of a place, live when one of its streams is.
func (f *FakeUnit) now(place, kind string) map[string]any {
	now := map[string]any{"place": place, "time": nil, "objects": []any{}, "vehicles": 0, "people": 0, "alignment": nil}
	n, err := f.history.Now(place, kind, "")
	if err == nil {
		now = n.ToMap()
	}
	live := false
	for _, s := range f.history.Streams() {
		live = live || err == nil && outdoors.Or(s.Place, "") == place && outdoors.Or(s.State, "") == "live"
	}
	if a, err := f.history.Alignment(place); err == nil && now["alignment"] == nil {
		now["alignment"] = map[string]any{"state": a.State, "text": a.Text}
	}
	now["live"], now["age_s"] = live, nil
	if live {
		now["age_s"] = 0.5
	}
	return now
}

func (f *FakeUnit) getAlignment(_ query, args []string) (*http.Response, error) {
	a, err := f.history.Alignment(args[0])
	if err != nil {
		return nil, err
	}
	return ok(a.Raw)
}

func (f *FakeUnit) listVisits(q query, _ []string) (*http.Response, error) {
	place, stream, err := f.about(q)
	if err != nil {
		return nil, err
	}
	var types []string
	for _, words := range bridge.Types {
		types = append(types, words[0])
	}
	ask := bridge.VisitAsk{Place: place, Stream: stream}
	for _, c := range []struct {
		to     *string
		name   string
		values []string
	}{
		{&ask.Kind, "kind", kinds},
		{&ask.Type, "type", append(types, "none")},
		{&ask.Load, "load", []string{"loaded", "empty", "covered", "hidden", "none"}},
		{&ask.State, "state", []string{"open", "closed", "merged"}},
	} {
		if *c.to, err = q.choice(c.name, c.values...); err != nil {
			return nil, err
		}
	}
	if ask.Zone, err = f.zoneParam(q, place); err != nil {
		return nil, err
	}
	complete, err := q.choice("complete", "true", "false")
	if err != nil {
		return nil, err
	}
	if complete != "" {
		ask.Complete = outdoors.Ptr(complete == "true")
	}
	if ask.MinS, err = q.seconds("min_s", mostMinS); err != nil {
		return nil, err
	}
	order, limit, err := q.orderAndLimit()
	if err != nil {
		return nil, err
	}
	p, err := f.page("listVisits", nil, q, place, stream)
	if err != nil {
		return nil, err
	}
	ask.Start, ask.End = p.lo, p.hi
	if err := f.history.Holds("visit"); err != nil {
		return nil, err
	}
	var rows []row
	for _, v := range f.history.Visits(ask) {
		rows = append(rows, row{v.Start.UnixMilli(), v.ID, v.Raw})
	}
	return f.sortedPage(p, order, limit, rows)
}

func (f *FakeUnit) getVisit(_ query, args []string) (*http.Response, error) {
	v, err := f.history.Visit(args[0])
	if err != nil {
		return nil, err
	}
	return ok(v.Raw)
}

func (f *FakeUnit) getVisitPath(q query, args []string) (*http.Response, error) {
	asked, err := q.seconds("step", mostStep) // before the visit, as the unit checks them
	if err != nil {
		return nil, err
	}
	v, err := f.history.Visit(args[0])
	if err != nil {
		return nil, err
	}
	points := f.paths[v.ID]
	if len(points) == 0 {
		points = straight(v)
	}
	step := outdoors.Or(asked, 0)
	gap := int64(math.RoundToEven(step * 1000)) // whole milliseconds, as the unit rounds them (halves to even)
	kept := []any{}
	var last *time.Time // the time of the last point kept: nil when it has none that can be read
	for i, p := range points {
		text, _ := p["time"].(string)
		at := bridge.ParseTime(text)
		if step > 0 && at != nil && last != nil && at.UnixMilli()-last.UnixMilli() < gap && i < len(points)-1 {
			continue // too soon after the last one kept, and not the last point (which is always kept)
		}
		kept, last = append(kept, p), at
	}
	var units *string
	for _, p := range f.history.Places() {
		if p.ID == outdoors.Or(v.Place, "") {
			units = p.Units
		}
	}
	return ok(map[string]any{"visit": v.ID, "units": units, "points": kept})
}

// straight is a path nobody measured: a straight line of two points.
func straight(v *outdoors.Visit) []map[string]any {
	cameras := []any{}
	for _, c := range v.Cameras {
		cameras = append(cameras, c.Stream)
	}
	var out []map[string]any
	for i, t := range []time.Time{v.Start, outdoors.Or(v.End, v.Start)} {
		out = append(out, map[string]any{"time": isoTime(t), "x": float64(i), "y": 0.0, "heading_deg": 0.0,
			"speed_mps": nil, "cameras": cameras, "mode": "observed"})
	}
	return out
}

func (f *FakeUnit) getVisitPicture(q query, args []string) (*http.Response, error) {
	if _, err := q.choice("when", "best", "arrived", "left"); err != nil {
		return nil, err
	}
	v, err := f.history.Visit(args[0])
	if err != nil {
		return nil, err
	}
	if !v.Picture {
		return nil, noData("visit '%s' has no picture of that moment", v.ID)
	}
	return picture(http.Header{}), nil
}

func (f *FakeUnit) listEvents(q query, _ []string) (*http.Response, error) {
	place, stream, err := f.about(q)
	if err != nil {
		return nil, err
	}
	visit, given := q["visit"]
	if given && !visitPattern.MatchString(visit) {
		return nil, bad("visit", "'%s' is not a visit's id", visit)
	}
	kind, err := q.choice("kind", eventKinds...)
	if err != nil {
		return nil, err
	}
	order, limit, err := q.orderAndLimit()
	if err != nil {
		return nil, err
	}
	p, err := f.page("listEvents", nil, q, place, stream)
	if err != nil {
		return nil, err
	}
	ask := bridge.EventAsk{Place: place, Stream: stream, Visit: visit, Kind: kind, Start: p.lo, End: p.hi}
	if err := f.history.Holds("event"); err != nil {
		return nil, err
	}
	var rows []row
	for _, e := range f.history.Events(ask) {
		rows = append(rows, row{e.Time.UnixMilli(), outdoors.Or(e.ID, ""), e.Raw})
	}
	return f.sortedPage(p, order, limit, rows)
}

func (f *FakeUnit) getCounts(q query, _ []string) (*http.Response, error) {
	place, err := f.placeParam(q)
	if err != nil {
		return nil, err
	}
	kind, err := q.choice("kind", kinds...)
	if err != nil {
		return nil, err
	}
	bucket, err := q.choice("bucket", "hour", "day")
	if err != nil {
		return nil, err
	}
	lo, hi, err := f.interval(q, place, "")
	if err != nil {
		return nil, err
	}
	ask := bridge.VisitAsk{Place: place, Kind: kind}
	counts, err := f.history.Counts(ask, lo, hi, bucket) // no data and too many buckets come before zone and min_s
	if err == nil {
		ask.Zone, err = f.zoneParam(q, place)
	}
	if err == nil {
		ask.MinS, err = q.seconds("min_s", mostMinS)
	}
	if err == nil && (ask.Zone != "" || ask.MinS != nil) {
		counts, err = f.history.Counts(ask, lo, hi, bucket)
	}
	if err != nil {
		return nil, err
	}
	return ok(counts.Raw)
}

package pdiggeroutdoors

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// pageSize is the largest page the API gives.
const pageSize = 200

const (
	acceptJSON   = "application/json"
	acceptEvents = "text/event-stream"
)

// Picture is a picture (JPEG).
type Picture struct {
	JPEG []byte
	// Time is when it was taken; nil when the unit does not say.
	Time *time.Time
	// Source is the stream, or the visit and the moment.
	Source string
}

// Describe is one line of plain English.
func (p *Picture) Describe() string { return describePicture(p.Source, p.Time, len(p.JPEG)) }

// ToMap is the same as data, without the picture itself.
func (p *Picture) ToMap() map[string]any {
	return map[string]any{"source": p.Source, "time": isoOrNil(p.Time), "bytes": len(p.JPEG)}
}

// MarshalJSON writes ToMap.
func (p *Picture) MarshalJSON() ([]byte, error) { return json.Marshal(p.ToMap()) }

// Save writes the picture to a file.
func (p *Picture) Save(path string) error { return os.WriteFile(path, p.JPEG, 0o644) }

// Metric is one line of the unit's metrics.
type Metric struct {
	Name   string
	Labels map[string]string
	Value  float64
}

// Metrics are the unit's numbers for a monitoring system: as it sent them, and read.
type Metrics struct {
	Text  string
	Items []Metric
}

// params are the parameters of a call. The first that is wrong is kept in err.
type params struct {
	values url.Values
	err    error
}

// ask begins the parameters of a call.
func ask() *params { return &params{values: url.Values{}} }

func (p *params) text(name, v string) *params {
	if v != "" {
		p.values.Set(name, v)
	}
	return p
}

// given is a text that counts even when it is empty.
func (p *params) given(name string, v *string) *params {
	if v != nil {
		p.values.Set(name, *v)
	}
	return p
}

func (p *params) list(name string, v []string) *params { return p.text(name, strings.Join(v, ",")) }

func (p *params) num(name string, v *float64) *params {
	if v != nil {
		p.values.Set(name, strconv.FormatFloat(*v, 'f', -1, 64))
	}
	return p
}

func (p *params) whole(name string, v *int) *params {
	if v != nil {
		p.values.Set(name, strconv.Itoa(*v))
	}
	return p
}

func (p *params) flag(name string, v *bool) *params {
	if v != nil {
		p.values.Set(name, strconv.FormatBool(*v))
	}
	return p
}

func (p *params) time(name string, v When) *params {
	if v == "" {
		return p
	}
	text, err := v.param(name)
	if p.err == nil {
		p.err = err
	}
	p.values.Set(name, text)
	return p
}

// call makes the call of an operation with these parameters.
func (p *params) call(op, path string) call {
	return call{op: op, path: path, query: p.values, accept: acceptJSON}
}

// simple is a call without parameters.
func simple(op, path string) call { return ask().call(op, path) }

// escaped is a name as a part of a path: everything but letters, digits and _.-~ is escaped.
func escaped(name string) string {
	var out strings.Builder
	for i := range len(name) {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~", c) >= 0 {
			out.WriteByte(c)
		} else {
			const hex = "0123456789ABCDEF"
			out.Write([]byte{'%', hex[c>>4], hex[c&15]})
		}
	}
	return out.String()
}

// get sends a call and reads its JSON reply.
func get[T any](ctx context.Context, l *link, c call, read func(any) (*T, error)) (*T, error) {
	r, err := l.fetch(ctx, c)
	if err != nil {
		return nil, err
	}
	data, err := r.json(c.op)
	if err != nil {
		return nil, err
	}
	return read(data)
}

// getPage sends a call that gives a page of a list.
func getPage[T any](ctx context.Context, l *link, c call, read func(any) (*T, error)) (*Page[T], error) {
	return get(ctx, l, c, func(data any) (*Page[T], error) { return readPage(data, read) })
}

// getList sends a call that gives a whole list.
func getList[T any](ctx context.Context, l *link, c call, read func(any) (*T, error)) ([]*T, error) {
	page, err := getPage(ctx, l, c, read)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

func getStreams(ctx context.Context, l *link, place, kind string) (Results[*Stream], error) {
	c := ask().text("place", place).text("kind", kind).call("listStreams", "/streams")
	return getList(ctx, l, c, readStream)
}

func getPlaces(ctx context.Context, l *link) (Results[*Place], error) {
	return getList(ctx, l, simple("listPlaces", "/places"), readPlace)
}

func getStream(ctx context.Context, l *link, stream string) (*Stream, error) {
	return get(ctx, l, simple("getStream", "/streams/"+escaped(stream)), readStream)
}

func getAlignment(ctx context.Context, l *link, place string) (*Alignment, error) {
	return get(ctx, l, simple("getAlignment", "/places/"+escaped(place)+"/alignment"), readAlignment)
}

func getVisit(ctx context.Context, l *link, visit string) (*Visit, error) {
	return get(ctx, l, simple("getVisit", "/visits/"+escaped(visit)), readVisit)
}

func nowCall(place string, at *string, kind string) call {
	return ask().given("at", at).text("kind", kind).call("getNow", "/places/"+escaped(place)+"/now")
}

func getStreamPicture(ctx context.Context, l *link, stream string, at When) (*Picture, error) {
	p := ask().time("at", at)
	if p.err != nil {
		return nil, p.err
	}
	return getPicture(ctx, l, p.call("getStreamPicture", "/streams/"+escaped(stream)+"/picture"), stream)
}

func getVisitPicture(ctx context.Context, l *link, visit, when string) (*Picture, error) {
	moment := when
	switch when {
	case "", "best":
		moment = "best view"
	case "arrived":
		moment = "as it came"
	case "left":
		moment = "as it left"
	}
	c := ask().text("when", when).call("getVisitPicture", "/visits/"+escaped(visit)+"/picture")
	return getPicture(ctx, l, c, visit+" ("+moment+")")
}

func getPicture(ctx context.Context, l *link, c call, source string) (*Picture, error) {
	c.accept = "image/jpeg"
	r, err := l.fetch(ctx, c)
	if err != nil {
		return nil, err
	}
	if len(r.content) == 0 {
		e := decodeError("picture of %s: the reply is empty", source)
		e.Status = r.status
		return nil, e
	}
	return &Picture{JPEG: r.content, Time: parseTime(r.header.Get("X-OM3-Time")), Source: source}, nil
}

func getMetrics(ctx context.Context, l *link) (*Metrics, error) {
	c := simple("getMetrics", "/metrics")
	c.accept = "text/plain"
	r, err := l.fetch(ctx, c)
	if err != nil {
		return nil, err
	}
	return readMetrics(decodeUTF8(r.content)), nil
}

// visitQuery are the parameters of listVisits.
type visitQuery struct {
	place, stream, kind, typ, load, state, zone string
	complete                                    *bool
	minS                                        *float64
	from, to                                    *string
	order                                       string
	limit                                       *int
	cursor                                      string
}

func (q visitQuery) call() call {
	return ask().text("place", q.place).text("stream", q.stream).text("kind", q.kind).text("type", q.typ).
		text("load", q.load).text("state", q.state).text("zone", q.zone).flag("complete", q.complete).
		num("min_s", q.minS).given("from", q.from).given("to", q.to).text("order", q.order).whole("limit", q.limit).
		text("cursor", q.cursor).call("listVisits", "/visits")
}

// eventQuery are the parameters of listEvents.
type eventQuery struct {
	place, stream, visit, kind string
	from, to                   *string
	order                      string
	limit                      *int
	cursor                     string
}

func (q eventQuery) call() call {
	return ask().text("place", q.place).text("stream", q.stream).text("visit", q.visit).text("kind", q.kind).
		given("from", q.from).given("to", q.to).text("order", q.order).whole("limit", q.limit).
		text("cursor", q.cursor).call("listEvents", "/events")
}

// eventsNamed reads events with the names of zones and gates.
func eventsNamed(names *Names) func(any) (*Event, error) {
	return func(data any) (*Event, error) { return readEvent(data, names) }
}

// fromTo are two times as parameters.
func fromTo(from, to When) (a, b *string, err error) {
	return twoTimes(from, "from", to, "to")
}

// sinceUntil are two times as parameters; a wrong one is named like the argument.
func sinceUntil(since, until When) (a, b *string, err error) {
	return twoTimes(since, "since", until, "until")
}

func twoTimes(from When, fromName string, to When, toName string) (a, b *string, err error) {
	if a, err = timeParam(some(from), fromName); err != nil {
		return nil, nil, err
	}
	b, err = timeParam(some(to), toName)
	return a, b, err
}

var (
	metricPattern = regexp.MustCompile(`^([A-Za-z_:][\w:]*) ?(?:\{(.*)\})?[ \t]+([^ \t\n\v\f\r]+)$`)
	labelPattern  = regexp.MustCompile(`^[ ,]*([A-Za-z_]\w*)="((?:[^"\\]|\\.)*)"[ ,]*`)
	numberPattern = regexp.MustCompile(`(?i)^[+-]?(?:(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?|inf(?:inity)?|nan)$`)
	labelEscapes  = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n")
)

// readMetrics reads the Prometheus text format: name{label="value",...} number. Lines that are not that are left out.
func readMetrics(text string) *Metrics {
	m := &Metrics{Text: text}
	for _, line := range strings.Split(text, "\n") {
		part := metricPattern.FindStringSubmatch(strings.Trim(line, " \t\r"))
		if part == nil || !numberPattern.MatchString(part[3]) {
			continue
		}
		if labels := readLabels(part[2]); labels != nil {
			m.Items = append(m.Items, Metric{part[1], labels, metricValue(part[3])})
		}
	}
	return m
}

// metricValue is the number of a text that is one; one that is too large is infinite.
func metricValue(text string) float64 {
	if strings.HasSuffix(strings.ToLower(text), "nan") {
		return math.NaN()
	}
	x, _ := strconv.ParseFloat(text, 64)
	return x
}

// readLabels reads a="x",b="y"; nil when it is not that. A value may hold \", \\ and \n.
func readLabels(text string) map[string]string {
	out := map[string]string{}
	for text != "" {
		part := labelPattern.FindStringSubmatch(text)
		if part == nil {
			return nil
		}
		out[part[1]] = labelEscapes.Replace(part[2])
		text = text[len(part[0]):]
	}
	return out
}

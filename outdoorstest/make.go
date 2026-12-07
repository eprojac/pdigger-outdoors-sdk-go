package outdoorstest

import (
	"maps"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/bridge"
)

// With is what a visit or an event differs in from the usual one, by the API's names: With{"type": "car", "end": nil}.
type With = map[string]any

// take removes a key and gives its value; what is usual when it is not there.
func take(more With, key string, usual any) any {
	v, ok := more[key]
	if !ok {
		return usual
	}
	delete(more, key)
	return v
}

// takeText is take for a text; "" when it is something else.
func takeText(more With, key, usual string) string {
	s, _ := take(more, key, usual).(string)
	return s
}

// MakeVisit is a visit as the unit sends it: say what matters to your test, the rest is filled in (a vehicle is a
// semi-trailer, a person has the type human). Besides the API's own forms, "cameras" may be the cameras' names and "doubts"
// the doubts' codes, both as []string. With "end" nil it is still open.
func MakeVisit(id string, with With) map[string]any {
	more := With{}
	maps.Copy(more, with)
	place, kind := take(more, "place", "weighbridge"), take(more, "kind", "vehicle")
	usual := "semi_trailer"
	if kind == "person" {
		usual = "human"
	}
	typ := take(more, "type", usual)
	start, end := takeText(more, "start", "2026-12-03T05:31:20.000Z"), takeText(more, "end", "2026-12-03T05:34:02.000Z")
	state := takeText(more, "state", "")
	if state == "" {
		state = "closed"
		if end == "" {
			state = "open"
		}
	}
	names, named := take(more, "cameras", []string{"cam-a"}).([]string)
	codes, coded := take(more, "doubts", []string{}).([]string)
	if state == "open" && coded {
		codes = append(append([]string{}, codes...), "still_here")
	}

	seen, gone := end, any(end)
	if end == "" {
		seen, gone = start, nil
	}
	first, last := bridge.ParseTime(start), bridge.ParseTime(seen)
	var stay any
	if first != nil && last != nil {
		stay = last.Sub(*first).Seconds()
	}
	if end == "" && first != nil {
		ms := math.Floor(float64(1000*seconds(more["duration_s"])) + 0.5) // whole milliseconds, halves up (no FMA)
		seen = isoTime(first.Add(time.Duration(ms) * time.Millisecond))
	}
	sighting := func(at any, edge string, stream any) map[string]any {
		return map[string]any{"time": at, "seen": true, "edge": edge, "stream": stream, "load": nil}
	}
	var firstCamera, lastCamera any
	if len(names) > 0 {
		firstCamera, lastCamera = names[0], names[len(names)-1]
	}
	views := make([]any, len(names))
	for i, name := range names {
		views[i] = map[string]any{"stream": name, "start": start, "end": seen, "tracks": []any{"v1"}, "share": 1.0}
	}
	doubts, complete := make([]any, len(codes)), state == "closed"
	for i, code := range codes {
		text := bridge.Doubts[code]
		if text == "" {
			text = code
		}
		doubts[i] = map[string]any{"code": code, "text": text}
		complete = complete && bridge.Notes[code]
	}
	visit := map[string]any{
		"id":            id,
		"place":         place,
		"kind":          kind,
		"state":         state,
		"merged_into":   nil,
		"start":         start,
		"end":           gone,
		"duration_s":    stay,
		"type":          typ,
		"label":         labelOf(typ),
		"type_sure":     nil,
		"description":   nil,
		"colors":        map[string]any{"cab": nil, "body": nil},
		"trailers":      nil,
		"arrived":       sighting(start, "left", firstCamera),
		"left":          nil,
		"load":          nil,
		"load_change":   nil,
		"cargo":         nil,
		"stops":         []any{},
		"zones":         []any{},
		"gates":         []any{},
		"cameras":       views,
		"path_m":        nil,
		"top_speed_mps": nil,
		"complete":      complete,
		"doubts":        doubts,
		"person":        nil,
		"source":        "unit",
		"model":         nil,
		"picture":       false,
		"rev":           1,
	}
	if typ != nil {
		visit["type_sure"] = 0.95
	}
	if end != "" {
		visit["left"] = sighting(end, "right", lastCamera)
	}
	if !named {
		visit["cameras"] = with["cameras"]
	}
	if !coded {
		visit["doubts"] = with["doubts"]
	}
	maps.Copy(visit, more)
	return visit
}

// seconds is a number of seconds; 0 when it is none.
func seconds(v any) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

// labelOf is the label of a type: its words with a large first letter.
func labelOf(typ any) string {
	for _, words := range bridge.Types {
		if words[0] == typ {
			label := []rune(strings.ToLower(words[1]))
			label[0] = unicode.ToUpper(label[0])
			return string(label)
		}
	}
	return "Vehicle"
}

// MakeEvent is an event as the unit sends it: say what matters to your test, the rest is filled in.
func MakeEvent(kind string, with With) map[string]any {
	more := With{}
	maps.Copy(more, with)
	at, place := takeText(more, "time", "2026-12-03T05:32:00.000Z"), take(more, "place", "weighbridge")
	visit := take(more, "visit", "weighbridge-V000001")
	about, ok := visit.(string)
	if !ok {
		about, _ = place.(string)
	}
	event := map[string]any{
		"id":     about + "-" + kind + "-" + at,
		"time":   at,
		"place":  place,
		"visit":  visit,
		"object": visit,
		"kind":   kind,
		"zone":   nil,
		"gate":   nil,
		"stream": nil,
		"text":   strings.ReplaceAll(kind, "_", " "),
		"data":   map[string]any{},
	}
	maps.Copy(event, more)
	return event
}

// isoTime writes a time as the API does.
func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

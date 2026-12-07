package pdiggeroutdoors

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNumbers(t *testing.T) {
	v := loadInner[map[string][][]any](t, "vectors/numbers.json")
	for _, row := range v["fmt"] {
		is(t, row, fmtNum(row[0].(float64), int(row[1].(float64))), row[2].(string))
	}
	for _, row := range v["percent"] {
		is(t, row, percent(row[0].(float64)), row[1].(string))
	}
	for _, row := range v["duration"] {
		is(t, row, duration(row[0].(float64)), row[1].(string))
	}
	for _, row := range v["count"] {
		is(t, row, count(int64(row[0].(float64)), "vehicle", "vehicles"), row[1].(string))
	}
}

func textOf(v any) string {
	s, _ := v.(string)
	return s
}

func TestWords(t *testing.T) {
	v := loadInner[map[string][][]json.RawMessage](t, "vectors/words.json")
	decoded := func(raw json.RawMessage) any {
		data, err := parseJSON(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, row := range v["load"] {
		l, err := readLoad(decoded(row[0]))
		if err != nil {
			t.Fatal(err)
		}
		is(t, string(row[0]), loadWords(l), textOf(decoded(row[1])))
	}
	for _, row := range v["cargo"] {
		c, err := readCargo(decoded(row[0]))
		if err != nil {
			t.Fatal(err)
		}
		is(t, string(row[0]), cargoWords(c), textOf(decoded(row[1])))
	}
	for _, row := range v["noun"] {
		is(t, row, noun(textOf(decoded(row[0])), textOf(decoded(row[1]))), textOf(decoded(row[2])))
	}
	for _, row := range v["plural"] {
		is(t, row, plural(textOf(decoded(row[0]))), textOf(decoded(row[1])))
	}
	for _, row := range v["kind"] {
		is(t, row, kindWords(readText(decoded(row[0]))), textOf(decoded(row[1])))
	}
	for _, row := range v["join"] {
		var items []string
		if err := json.Unmarshal(row[0], &items); err != nil {
			t.Fatal(err)
		}
		is(t, items, joinAnd(items), textOf(decoded(row[1])))
	}
	for _, row := range v["ranked"] {
		var counts map[string]int
		if err := json.Unmarshal(row[0], &counts); err != nil {
			t.Fatal(err)
		}
		got := []any{}
		for _, x := range ranked(counts) {
			got = append(got, []any{x.key, x.n})
		}
		sameData(t, counts, got, row[1])
	}
	is(t, "no load", loadWords(nil), "")
	is(t, "no cargo", cargoWords(nil), "")
}

// timeOf reads a time of a vector.
func timeOf(t testing.TB, text string) time.Time {
	t.Helper()
	at := parseTime(text)
	if at == nil {
		t.Fatalf("no time: %s", text)
	}
	return *at
}

// whenOf is a time of a vector: text, or a number of seconds.
func whenOf(v any) When {
	if seconds, ok := v.(float64); ok {
		return Epoch(seconds)
	}
	return When(v.(string))
}

func TestTimes(t *testing.T) {
	v := loadInner[struct {
		Parse   [][]any
		DayTime [][]string `json:"day_time"`
		Clock   [][]string
		Span    [][]string
		Window  []struct {
			Args   map[string]any
			Result any
		}
		Param   [][]any
		Resolve []struct {
			Text, Role, Newest string
			Start              *string
			Result             any
		}
		WithoutData [][]any `json:"resolve_without_data"`
	}](t, "vectors/times.json")
	for _, row := range v.Parse {
		sameData(t, row[0], isoOrNil(parseTime(row[0].(string))), row[1])
	}
	for _, row := range v.DayTime {
		is(t, row, dayTime(timeOf(t, row[0])), row[1])
	}
	for _, row := range v.Clock {
		is(t, row, clock(timeOf(t, row[0]), timeOf(t, row[1])), row[2])
	}
	for _, row := range v.Span {
		is(t, row, span(timeOf(t, row[0]), timeOf(t, row[1])), row[2])
	}
	for _, c := range v.Window {
		given := func(key string) *When {
			if v, ok := c.Args[key]; ok {
				return Ptr(whenOf(v))
			}
			return nil
		}
		w := window{since: given("since"), until: given("until"), day: given("day")}
		if last, ok := c.Args["last"].(string); ok {
			w.last = &last
		}
		from, to, err := w.params()
		if err != nil {
			sameData(t, c.Args, failed(err), c.Result)
		} else {
			sameData(t, c.Args, []*string{from, to}, c.Result)
		}
	}
	for _, row := range v.Param {
		got, err := whenOf(row[0]).param("from")
		if err != nil {
			sameData(t, row[0], failed(err), row[1])
		} else {
			sameData(t, row[0], got, row[1])
		}
	}
	for _, c := range v.Resolve {
		newest := timeOf(t, c.Newest)
		var start *time.Time
		if c.Start != nil {
			start = Ptr(timeOf(t, *c.Start))
		}
		got, err := resolve(c.Text, c.Role, &newest, start)
		if err != nil {
			sameData(t, c, failed(err), c.Result)
		} else {
			sameData(t, c, iso(got), c.Result)
		}
	}
	for _, row := range v.WithoutData {
		got, err := resolve(row[0].(string), "from", nil, nil)
		if err != nil {
			sameData(t, row[0], failed(err), row[1])
		} else {
			sameData(t, row[0], iso(got), row[1])
		}
	}
}

func TestEventStreams(t *testing.T) {
	for _, c := range loadInner[[]struct {
		Name     string
		Chunks   []string
		Events   [][]any
		Comments int
	}](t, "vectors/sse.json") {
		for _, size := range []int{0, 1, 2, 3, 5} {
			var pieces [][]byte
			whole := []byte{}
			for _, chunk := range c.Chunks {
				pieces = append(pieces, []byte(chunk))
				whole = append(whole, chunk...)
			}
			if size > 0 {
				pieces = nil
				for at := 0; at < len(whole); at += size {
					pieces = append(pieces, whole[at:min(at+size, len(whole))])
				}
			}
			parser := newSSE()
			got := []any{}
			for _, piece := range pieces {
				events, err := parser.feed(piece)
				if err != nil {
					t.Fatalf("%s: %s", c.Name, err)
				}
				for _, e := range events {
					got = append(got, []any{e.name, e.data, e.id})
				}
			}
			sameData(t, c.Name, got, c.Events)
			is(t, c.Name, parser.comments, c.Comments)
		}
	}
}

func TestDescriptions(t *testing.T) {
	describe := func(d Described, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		return d.Describe()
	}
	readers := map[string]func(any) string{
		"root":      func(v any) string { return describe(readRoot(v)) },
		"stream":    func(v any) string { return describe(readStream(v)) },
		"place":     func(v any) string { return describe(readPlace(v)) },
		"now":       func(v any) string { return describe(readNow(v, nil)) },
		"visit":     func(v any) string { return describe(readVisit(v)) },
		"event":     func(v any) string { return describe(readEvent(v, nil)) },
		"alignment": func(v any) string { return describe(readAlignment(v)) },
		"counts":    func(v any) string { return describe(readCounts(v)) },
	}
	for _, row := range loadInner[[][]json.RawMessage](t, "vectors/describe.json") {
		var what, want string
		if json.Unmarshal(row[0], &what) != nil || json.Unmarshal(row[2], &want) != nil {
			t.Fatal(row)
		}
		is(t, what+" "+string(row[1]), readers[what](object(t, string(row[1]))), want)
	}
}

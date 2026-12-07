package pdiggeroutdoors

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const someTime = "2026-12-03T05:31:20.250Z"

// reads are the models, and the least that each needs.
var reads = map[string]struct {
	read  func(any) (any, error)
	least string
}{
	"Stream":          {reading(readStream), `{"id": "s"}`},
	"Place":           {reading(readPlace), `{"id": "p"}`},
	"YardObject":      {reading(readYardObject), `{"id": "o"}`},
	"Now":             {func(v any) (any, error) { return readNow(v, nil) }, `{"place": "p"}`},
	"Visit":           {reading(readVisit), `{"id": "v", "state": "open", "start": "` + someTime + `"}`},
	"Event":           {func(v any) (any, error) { return readEvent(v, nil) }, `{"time": "` + someTime + `", "kind": "moving"}`},
	"Path":            {reading(readPath), `{"visit": "v"}`},
	"Alignment":       {reading(readAlignment), `{"place": "p", "state": "single"}`},
	"Frame":           {reading(readFrame), `{"stream": "s", "g": 5, "time": "` + someTime + `"}`},
	"Counts":          {reading(readCounts), `{}`},
	"Root":            {reading(readRoot), `{}`},
	"Health":          {reading(readHealth), `{}`},
	"ModelInfo":       {reading(readModelInfo), `{}`},
	"Clock":           {reading(readClock), `{}`},
	"AlignmentBrief":  {reading(readAlignmentBrief), `{}`},
	"Load":            {reading(readLoad), `{}`},
	"TrailerLoad":     {reading(readTrailerLoad), `{"position": "front"}`},
	"Cargo":           {reading(readCargo), `{}`},
	"Zone":            {reading(readZone), `{"id": "z"}`},
	"Gate":            {reading(readGate), `{"id": "g"}`},
	"PlaceCamera":     {reading(readPlaceCamera), `{"stream": "s"}`},
	"Colors":          {reading(readColors), `{}`},
	"Sighting":        {reading(readSighting), `{}`},
	"Stop":            {reading(readStop), `{"start": "` + someTime + `"}`},
	"ZoneStay":        {reading(readZoneStay), `{"zone": "z", "start": "` + someTime + `"}`},
	"GateCrossing":    {reading(readGateCrossing), `{"time": "` + someTime + `"}`},
	"CameraView":      {reading(readCameraView), `{"stream": "s"}`},
	"Doubt":           {reading(readDoubt), `{"code": "gap"}`},
	"Person":          {reading(readPerson), `{}`},
	"Point":           {reading(readPoint), `{"time": "` + someTime + `"}`},
	"Disagreement":    {reading(readDisagreement), `{}`},
	"AlignmentStream": {reading(readAlignmentStream), `{"stream": "s"}`},
	"AlignmentPair":   {reading(readAlignmentPair), `{"a": "s", "b": "t"}`},
	"FrameObject":     {reading(readFrameObject), `{"id": "o"}`},
	"CountBucket":     {reading(readCountBucket), `{}`},
	"RecordingHeader": {reading(readHeader), `{"schema": "x"}`},
}

func reading[T any](read func(any) (*T, error)) func(any) (any, error) {
	return func(v any) (any, error) { return read(v) }
}

// mapper is what every model can do.
type mapper interface {
	ToMap() map[string]any
	json.Marshaler
	json.Unmarshaler
}

func TestWhatModelsNeed(t *testing.T) {
	for name, c := range reads {
		least := object(t, c.least)
		full := maps.Clone(least)
		full["future"] = object(t, `{"x": [1, 2.50], "y": null}`)
		m, err := c.read(full)
		if err != nil {
			t.Fatalf("%s: %s", name, err)
		}
		is(t, name+" is named", reflect.TypeOf(m).Elem().Name(), name)
		copied := m.(mapper).ToMap()
		sameData(t, name, copied, full)
		copied["future"].(map[string]any)["x"].([]any)[0] = "changed"
		sameData(t, name+" is not changed by its copy", full["future"], object(t, `{"x": [1, 2.50], "y": null}`))

		// the same through encoding/json, with numbers as they were sent
		text, err := json.Marshal(m)
		is(t, name+" as JSON", err == nil && strings.Contains(string(text), "2.50"), true)
		again := reflect.New(reflect.TypeOf(m).Elem())
		if err := json.Unmarshal(text, again.Interface()); err != nil {
			t.Errorf("%s: %s", name, err)
		}
		if !reflect.DeepEqual(again.Interface(), m) {
			t.Errorf("%s from JSON:\n got %+v\nwant %+v", name, again.Interface(), m)
		}

		for key := range least {
			for _, wrong := range []any{nil, []any{}, map[string]any{}, true} {
				less := maps.Clone(least)
				less[key] = wrong
				_, err := c.read(less)
				e := AsError(err)
				if e == nil || e.Code != CodeDecode || !strings.Contains(e.Message, "'"+key+"'") {
					t.Errorf("%s with %s %v: %v", name, key, wrong, err)
				}
			}
			less := maps.Clone(least)
			delete(less, key)
			text, _ := json.Marshal(less)
			if err := again.Interface().(mapper).UnmarshalJSON(text); AsError(err) == nil {
				t.Errorf("%s without %s was read", name, key)
			}
		}
		for _, wrong := range []any{nil, []any{}, "x", map[string]any(nil)} {
			if _, err := c.read(wrong); AsError(err) == nil || AsError(err).Code != CodeDecode {
				t.Errorf("%s from %v: %v", name, wrong, err)
			}
		}
		if err := again.Interface().(mapper).UnmarshalJSON([]byte("{")); AsError(err) == nil {
			t.Errorf("%s from no JSON was read", name)
		}
	}
	is(t, "how many models", len(reads), 36)
}

// elsewhere are the keys of the fields that are not called like their key.
var elsewhere = map[string]string{
	"Stream.Start": "from", "Stream.End": "to", "Place.Start": "from", "Place.End": "to", "Counts.Start": "from",
	"Counts.End": "to", "RecordingHeader.Start": "from", "RecordingHeader.End": "to",
	"Root.UnitID": "unit.id", "Root.UnitName": "unit.name",
	"RecordingHeader.UnitID": "unit.id", "RecordingHeader.UnitName": "unit.name",
	"YardObject.X": "position.x", "YardObject.Y": "position.y",
	"FrameObject.X": "position.x", "FrameObject.Y": "position.y",
	"AlignmentStream.Disagreement": "disagreement_m", "Frame.Packet": "raw",
	"Event.Seen": "data.seen", "Event.DurationS": "data.duration_s", "Event.Direction": "data.direction",
	"Event.Type": "data.type", "Event.Load": "data.load", "Event.LoadChange": "data.load_change",
	"Event.Cargo": "data.cargo", "Event.State": "data.state", "Event.Reason": "data.reason",
}

var nextWord = regexp.MustCompile(`([a-z0-9])([A-Z])|([A-Z])([A-Z][a-z])`)

// fieldsOf gives the fields of a model and their keys: TopSpeedMPS is top_speed_mps.
func fieldsOf(model reflect.Type, each func(field reflect.StructField, key string)) {
	for i := range model.NumField() {
		f := model.Field(i)
		if f.Name == "Base" || f.Name == "Names" {
			continue
		}
		key, ok := elsewhere[model.Name()+"."+f.Name]
		if !ok {
			key = strings.ToLower(nextWord.ReplaceAllString(f.Name, "${1}${3}_${2}${4}"))
		}
		each(f, key)
	}
}

// put sets a value in an object: position.x is in an object of its own.
func put(o map[string]any, key string, v any) {
	if outer, inner, ok := strings.Cut(key, "."); ok {
		if o[outer] == nil {
			o[outer] = map[string]any{}
		}
		o, key = o[outer].(map[string]any), inner
	}
	o[key] = v
}

// sample makes JSON for a model, with another value in every place.
type sample struct{ n int }

func (s *sample) of(t reflect.Type) any {
	s.n++
	if t == reflect.TypeFor[time.Time]() {
		return iso(fromMS(1_796_275_880_250 + int64(1000*s.n)))
	}
	switch t.Kind() {
	case reflect.Pointer:
		return s.of(t.Elem())
	case reflect.Struct:
		o := map[string]any{}
		fieldsOf(t, func(f reflect.StructField, key string) { put(o, key, s.of(f.Type)) })
		return o
	case reflect.Slice:
		return []any{s.of(t.Elem())}
	case reflect.Array:
		list := make([]any, t.Len())
		for i := range list {
			list[i] = s.of(t.Elem())
		}
		return list
	case reflect.Map:
		return map[string]any{fmt.Sprint("key ", s.n): s.of(t.Elem())}
	case reflect.String:
		return fmt.Sprint("text ", s.n)
	case reflect.Bool:
		return true
	case reflect.Float64:
		return float64(s.n) + 0.5
	}
	return s.n
}

// plain is what a model has, as JSON would have it.
func plain(v reflect.Value) any {
	if at, ok := v.Interface().(time.Time); ok {
		return iso(at)
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return plain(v.Elem())
	case reflect.Struct:
		o := map[string]any{}
		fieldsOf(v.Type(), func(f reflect.StructField, key string) { put(o, key, plain(v.FieldByIndex(f.Index))) })
		return o
	case reflect.Slice, reflect.Array:
		list := make([]any, v.Len())
		for i := range list {
			list[i] = plain(v.Index(i))
		}
		return list
	case reflect.Map:
		o := map[string]any{}
		for _, key := range v.MapKeys() {
			o[key.String()] = plain(v.MapIndex(key))
		}
		return o
	}
	return v.Interface()
}

func TestEveryFieldIsReadFromItsKey(t *testing.T) {
	for name, c := range reads {
		least, err := c.read(object(t, c.least))
		if err != nil {
			t.Fatal(err)
		}
		sent := new(sample).of(reflect.TypeOf(least).Elem())
		text, err := json.Marshal(sent)
		if err != nil {
			t.Fatal(err)
		}
		m, err := c.read(object(t, string(text)))
		if err != nil {
			t.Fatalf("%s from %s: %s", name, text, err)
		}
		sameData(t, name, plain(reflect.ValueOf(m).Elem()), sent)
	}
}

func visitFrom(t testing.TB, text string) *Visit {
	t.Helper()
	v, err := readVisit(object(t, text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestWrongTypesReadAsMissing(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "state": "closed", "start": "`+someTime+`", "end": 5, "duration_s": "long",
		"type": 7, "trailers": 1.5, "load": "full", "stops": {"a": 1},
		"zones": [5, {"zone": "z"}, {"zone": "z", "start": "`+someTime+`", "end": "x"}],
		"cameras": [{"stream": "a", "tracks": ["v1", 5]}, {}], "doubts": [{"code": "gap"}, {"text": "x"}],
		"complete": "yes", "picture": 1, "rev": true, "colors": {"cab": 5, "body": "red"}, "model": {"name": "m"}}`)
	if v.End != nil || v.DurationS != nil || v.Type != nil || v.Trailers != nil || v.Load != nil || v.Stops != nil ||
		v.Rev != nil || v.Picture {
		t.Errorf("something of a wrong type was read: %+v", v)
	}
	is(t, "zones", len(v.Zones) == 1 && v.Zones[0].Zone == "z" && v.Zones[0].End == nil, true)
	is(t, "cameras", len(v.Cameras) == 1 && slices.Equal(v.Cameras[0].Tracks, []string{"v1"}), true)
	is(t, "doubts", len(v.Doubts) == 1 && v.Doubts[0].Code == "gap" && !v.Complete, true)
	is(t, "colors", v.Colors.Cab == nil && *v.Colors.Body == "red", true)
	is(t, "model", *v.Model, "m")
}

func TestWhatFollowsFromTheRest(t *testing.T) {
	v := visitFrom(t, `{"id": "v", "state": "closed", "start": "`+someTime+`", "end": "2026-12-03T05:31:30.750Z"}`)
	is(t, "duration", *v.DurationS, 10.5)
	is(t, "complete", v.Complete, true)
	v = visitFrom(t, `{"id": "v", "state": "closed", "start": "`+someTime+`", "duration_s": -5}`)
	is(t, "no time below none", *v.DurationS, 0)
	v = visitFrom(t, `{"id": "v", "state": "closed", "start": "`+someTime+`", "end": "2026-12-03T05:31:10Z"}`)
	is(t, "no time below none", *v.DurationS, 0)
	is(t, "not complete", visitFrom(t, `{"id": "v", "state": "open", "start": "`+someTime+`"}`).Complete, false)

	now := object(t, `{"place": "p", "objects": [{"id": "a", "kind": "vehicle"}, {"id": "b", "kind": "person"}, {"id": "c"}]}`)
	n, err := readNow(now, nil)
	is(t, "counted", err == nil && n.Vehicles == 1 && n.People == 1, true)
	now["vehicles"], now["people"] = json.Number("4"), json.Number("0")
	n, err = readNow(now, nil)
	is(t, "as sent", err == nil && n.Vehicles == 4 && n.People == 0, true)

	for _, c := range []struct{ sent, vest, hat string }{
		{`{"hi_vis": 0.5, "hard_hat": 0.49}`, "true", "false"},
		{`{"hi_vis": true, "hard_hat": "yes"}`, "true", "nil"},
		{`{"hi_vis": false}`, "false", "nil"},
	} {
		p, err := readPerson(object(t, c.sent))
		said := func(flag *bool) string {
			if flag == nil {
				return "nil"
			}
			return fmt.Sprint(*flag)
		}
		is(t, c.sent, fmt.Sprint(err, said(p.HiVis), said(p.HardHat)), fmt.Sprint(nil, c.vest, c.hat))
	}
}

func TestObjectsAndFrames(t *testing.T) {
	o, err := readYardObject(object(t, `{"id": "o", "position": {"x": 1, "y": "far"}, "size_m": [1, 2],
		"tracks": {"a": "v1", "b": 5}, "boxes": {"a": [0, 0, 1, 1], "b": [0, 0, 1], "c": [0, 0, 1, "x"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	is(t, "x only", *o.X == 1 && o.Y == nil && o.SizeM == nil, true)
	is(t, "tracks", reflect.DeepEqual(o.Tracks, map[string]string{"a": "v1"}), true)
	is(t, "boxes", reflect.DeepEqual(o.Boxes, map[string][4]float64{"a": {0, 0, 1, 1}}), true)
	_, _, ok := o.Position()
	is(t, "no position", ok, false)
	o, _ = readYardObject(object(t, `{"id": "o", "position": {"x": 11.5, "y": 0}, "size_m": [1, 2, 3.5]}`))
	x, y, ok := o.Position()
	is(t, "position", x == 11.5 && y == 0 && ok, true)
	is(t, "size", *o.SizeM, [3]float64{1, 2, 3.5})
	f, err := readFrame(object(t, `{"stream": "s", "g": 5.0, "time": "`+someTime+`",
		"objects": [{"id": "x", "box": [0, 0, 1, 1], "position": {"x": 1, "y": 2}}, 5], "raw": 5}`))
	if err != nil {
		t.Fatal(err)
	}
	is(t, "frame", f.G == 5 && f.Run == 0 && f.Packet == nil && len(f.Objects) == 1, true)
	is(t, "box", *f.Objects[0].Box, [4]float64{0, 0, 1, 1})
	x, y, ok = f.Objects[0].Position()
	is(t, "position", x == 1 && y == 2 && ok, true)
	_, _, ok = (&FrameObject{}).Position()
	is(t, "no position", ok, false)
}

func TestPointsOfZones(t *testing.T) {
	z, err := readZone(object(t, `{"id": "z", "polygon": [[0, 1], [2], "x", [3, 4.5]]}`))
	is(t, "polygon", err == nil && reflect.DeepEqual(z.Polygon, [][2]float64{{0, 1}, {3, 4.5}}), true)
}

func TestPages(t *testing.T) {
	p, err := readPage(object(t, `{"items": [{"id": "a"}, {}, 5], "next": "n", "from": "`+someTime+`"}`), readStream)
	if err != nil {
		t.Fatal(err)
	}
	is(t, "page", len(p.Items) == 1 && p.Items[0].ID == "a" && *p.Next == "n" && p.Start != nil && p.End == nil, true)
	sameData(t, "as data", p.ToMap()["next"], "n")
	for _, wrong := range []any{object(t, `{"items": {}}`), object(t, `{}`), []any{}} {
		_, err := readPage(wrong, readStream)
		is(t, wrong, AsError(err).Code, CodeDecode)
	}
}

func TestNumbersOfJSON(t *testing.T) {
	for _, c := range []struct {
		v           any
		number, int string
	}{
		{json.Number("5"), "5", "5"},
		{json.Number("5.0"), "5", "5"},
		{json.Number("5e0"), "5", "5"},
		{json.Number("5.5"), "5.5", "nil"},
		{json.Number("-0"), "-0", "0"},
		{true, "nil", "nil"},
		{"5", "nil", "nil"},
		{nil, "nil", "nil"},
		{json.Number("9007199254740991"), "nil", "9007199254740991"},
		{json.Number("9007199254740992"), "nil", "nil"},
		{json.Number("9007199254740992.0"), "nil", "nil"},
		{json.Number("-9007199254740992"), "nil", "nil"},
		{json.Number("-9007199254740991"), "nil", "-9007199254740991"},
		{json.Number("99999999999999999999"), "nil", "nil"},
		{json.Number("1" + strings.Repeat("0", 400)), "nil", "nil"},
		{json.Number("1e13"), "nil", "10000000000000"},
		{json.Number("1e12"), "1e+12", "1000000000000"},
		{json.Number("-1e12"), "-1e+12", "-1000000000000"},
		{json.Number("-1000000000001"), "nil", "-1000000000001"},
		{json.Number("1e300"), "nil", "nil"},
		{json.Number("1e999"), "nil", "nil"},
		{math.NaN(), "nil", "nil"},
		{2.5, "2.5", "nil"},
		{int64(7), "7", "7"},
		{7, "7", "7"},
	} {
		number, whole := "nil", "nil"
		if x := readNum(c.v); x != nil {
			number = fmt.Sprint(*x)
		}
		if n := readInt(c.v); n != nil {
			whole = fmt.Sprint(*n)
		}
		is(t, c.v, number, c.number)
		is(t, c.v, whole, c.int)
	}
}

func TestOnlyJSON(t *testing.T) {
	for _, text := range []string{"NaN", "[Infinity]", "{", "", "1 2", `{"a":1}x`, strings.Repeat("[", 100_000)} {
		if _, err := parseJSON(text); err == nil {
			t.Errorf("read: %s", firstRunes(text, 20))
		}
	}
	half, err := parseJSON(`{"\ud800": ["a\uDFFF", {"b": "\udbff\ud800"}, "\ud83d\ude00", "\\ud800"]}`)
	want := map[string]any{"\ufffd": []any{"a\ufffd", map[string]any{"b": "\ufffd\ufffd"}, "\U0001f600", `\ud800`}}
	is(t, "half of a surrogate pair", err == nil && reflect.DeepEqual(half, want), true)
	v, err := parseJSON(` {"a": 1.50} `)
	is(t, "numbers stay as they were sent", err == nil && v.(map[string]any)["a"] == json.Number("1.50"), true)
	if _, err := writeJSON(math.NaN()); err == nil {
		t.Error("NaN was written")
	}
	b, err := writeJSON(map[string]any{"a": "<&>ä"})
	is(t, "text stays as it is", err == nil && string(b) == `{"a":"<&>ä"}`, true)
}

func TestMessages(t *testing.T) {
	visit := `{"id": "v", "state": "closed", "start": "` + someTime + `", "end": "` + someTime + `"}`
	m, err := readMessage("visit", object(t, `{"change": "closed", "visit": `+visit+`}`), Ptr(int64(5)), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := m.(*VisitMessage)
	is(t, "visit", *v.ID() == 5 && *v.Change == "closed" && v.Visit.ID == "v" && v.Time() == nil, true)
	is(t, "words", m.Describe(), "visit closed: object v, 2026-12-03 05:31:20Z to 05:31:20Z (0 s), complete")
	sameData(t, "as data", m, map[string]any{"id": 5, "time": nil, "kind": "visit",
		"data": map[string]any{"change": "closed", "visit": json.RawMessage(visit)}})
	sameData(t, "its JSON", m.Data()["change"], "closed")
	m.ToMap()["data"].(map[string]any)["change"] = "changed"
	sameData(t, "its copy changes nothing", m.Data()["change"], "closed")
	m, _ = readMessage("visit", object(t, `{"visit": `+visit+`}`), nil, nil, nil)
	is(t, "without a change", strings.HasPrefix(m.Describe(), "visit closed: "), true)
	for kind, data := range map[string]any{"visit": map[string]any{}, "event": map[string]any{},
		"stream": map[string]any{}, "alignment": map[string]any{}, "now": map[string]any{}, "odd": 5, "hello": nil} {
		_, err := readMessage(kind, data, nil, nil, nil)
		is(t, kind, AsError(err).Code, CodeDecode)
	}
	_, err = readMessage("visit", object(t, `{"visit": 5}`), nil, nil, nil)
	is(t, "a visit that is none", AsError(err).Code, CodeDecode)

	at := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	for _, c := range []struct{ kind, data, words string }{
		{"hello", `{}`, "connected"},
		{"hello", `{"time": "` + someTime + `", "id": 7, "boot": "b"}`, "connected at 2026-12-03 05:31:20Z"},
		{"gap", `{}`, "messages missed"},
		{"gap", `{"missed": 1}`, "1 message missed"},
		{"gap", `{"missed": 2}`, "2 messages missed"},
		{"bye", `{}`, "connection ended by the unit"},
		{"bye", `{"reason": "max_s"}`, "connection ended by the unit (max s)"},
		{"odd_kind", `{}`, "odd kind"},
		{"now", `{"place": "p"}`, "now: p: no data yet"},
		{"stream", `{"id": "cam-a"}`, "stream: cam-a: stream"},
		{"alignment", `{"place": "p", "state": "single"}`, "alignment: p: one camera, nothing to align"},
	} {
		m, err := readMessage(c.kind, object(t, c.data), Ptr(int64(9)), &at, nil)
		if err != nil {
			t.Fatal(err)
		}
		is(t, c.kind, m.Describe(), c.words)
		is(t, c.kind, m.Kind(), c.kind)
		logged := c.kind == "stream" || c.kind == "alignment" || c.kind == "odd_kind"
		is(t, c.kind+" has a number", m.ID() != nil, logged)
		is(t, c.kind+" has a time", m.Time() != nil, c.kind != "hello" && c.kind != "bye")
	}
}

func TestAnEventMayHaveANumber(t *testing.T) {
	for sent, want := range map[string]string{"5": "5", "5.0": "5", `"5"`: "5", `"a"`: "a", "5.5": "", "true": ""} {
		e, err := readEvent(object(t, `{"id": `+sent+`, "time": "`+someTime+`", "kind": "moving"}`), nil)
		is(t, sent, err, nil)
		is(t, sent, Or(e.ID, ""), want)
	}
}

func TestAMessageKeepsWhatCame(t *testing.T) {
	at := parseTime(someTime)
	for _, c := range []struct{ kind, data, id, time string }{
		{"visit", `{"change": "opened", "visit": {"id": "v", "state": "open", "start": "` + someTime + `"}}`, "7", someTime},
		{"event", `{"time": "` + someTime + `", "kind": "moving"}`, "7", someTime},
		{"alignment", `{"place": "p", "state": "single"}`, "7", someTime},
		{"stream", `{"id": "s"}`, "7", someTime},
		{"now", `{"place": "p"}`, "null", someTime},
		{"gap", `{"missed": 3}`, "null", someTime},
		{"hello", `{"boot": "b", "id": 5, "time": "` + someTime + `"}`, "null", ""},
		{"bye", `{"reason": "slow"}`, "null", ""},
		{"weather", `{"rain": true}`, "7", someTime},
	} {
		m, err := readMessage(c.kind, object(t, c.data), Ptr(int64(7)), at, nil)
		is(t, c.kind, err, nil)
		said := "null"
		if c.time != "" {
			said = `"` + c.time + `"`
		}
		sameData(t, c.kind, m.ToMap(), json.RawMessage(`{"id": `+c.id+`, "time": `+said+`, "kind": "`+c.kind+`", "data": `+
			c.data+`}`))
	}
}

// TestAModelThatWasNotReadIsAnEmptyObject: json.Marshal writes {} for a model that a program made (Raw is nil).
func TestAModelThatWasNotReadIsAnEmptyObject(t *testing.T) {
	text, err := json.Marshal(&Visit{})
	is(t, "error", err, nil)
	is(t, "JSON", string(text), "{}")
}

package pdiggeroutdoors

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// maxInt is the largest whole number every language reads exactly: 2^53 - 1.
	maxInt = 1<<53 - 1
	// maxNum: larger numbers are no quantity of a yard. They read as missing.
	maxNum = 1e12
	// maxDepth: JSON nested deeper than this (arrays and objects inside each other) is not read, in every language alike.
	maxDepth = 100
)

// huge finds numbers that may be too large for a double: an exponent of three digits, or 200 digits in a row.
var huge = regexp.MustCompile(`[eE][+]?\d{3}|\d{200}`)

// parseJSON reads one JSON value (RFC 8259: no NaN, no Infinity), at most maxDepth deep. Its numbers are json.Number,
// so that none is changed; one that no double holds (1e400) reads as null.
func parseJSON(text string) (any, error) {
	if strings.Count(text, "[")+strings.Count(text, "{") > maxDepth && depthOf(text) > maxDepth {
		return nil, errors.New("JSON nested too deep")
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("something follows the JSON value")
	}
	if huge.MatchString(text) {
		v = finite(v)
	}
	return v, nil
}

// depthOf is how deep arrays and objects lie inside each other in a JSON text (what is inside its strings does not
// count).
func depthOf(text string) int {
	deepest, level, inside, escaped := 0, 0, false, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case inside && escaped:
			escaped = false
		case inside && c == '\\':
			escaped = true
		case inside && c == '"':
			inside = false
		case inside:
		case c == '"':
			inside = true
		case c == '[' || c == '{':
			level++
			deepest = max(deepest, level)
		case c == ']' || c == '}':
			level--
		}
	}
	return deepest
}

// finite is a JSON value in which every number that no double holds is null.
func finite(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			v[k] = finite(x)
		}
	case []any:
		for i, x := range v {
			v[i] = finite(x)
		}
	case json.Number:
		if x, _ := strconv.ParseFloat(string(v), 64); math.IsInf(x, 0) {
			return nil
		}
	}
	return v
}

// writeJSON writes a JSON value on one line, and leaves <, > and & as they are.
func writeJSON(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// copyValue copies a JSON value.
func copyValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		return copyMap(v)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = copyValue(x)
		}
		return out
	}
	return v
}

// copyMap copies a JSON object (an empty one when there is none).
func copyMap(o map[string]any) map[string]any {
	out := make(map[string]any, len(o))
	for k, v := range o {
		out[k] = copyValue(v)
	}
	return out
}

// number is any JSON number as a double.
func number(v any) (float64, bool) {
	switch v := v.(type) {
	case json.Number:
		x, _ := strconv.ParseFloat(string(v), 64)
		return x, true
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	}
	return 0, false
}

// readNum is a finite JSON number of at most 1e12 in size, else nil.
func readNum(v any) *float64 {
	x, ok := number(v)
	if !ok || math.IsNaN(x) || math.Abs(x) > maxNum {
		return nil
	}
	return &x
}

// readInt is a whole JSON number (5 or 5.0) of at most 2^53 - 1 in size, else nil.
func readInt(v any) *int64 {
	if s, ok := v.(json.Number); ok && !strings.ContainsAny(string(s), ".eE") {
		n, err := strconv.ParseInt(string(s), 10, 64)
		if err != nil || n > maxInt || n < -maxInt {
			return nil
		}
		return &n
	}
	x, ok := number(v)
	if !ok || x != math.Trunc(x) || math.Abs(x) > maxInt {
		return nil
	}
	n := int64(x)
	return &n
}

// readText is a JSON string, else nil.
func readText(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

// reader reads the fields of one JSON object leniently: a field of the wrong type reads as if it were not there. The
// first required field that is not there is kept in err (then the whole object does not decode).
type reader struct {
	o    map[string]any
	what string
	err  error
}

// open reads a value that must be a JSON object.
func open(data any, what string) *reader {
	o, ok := data.(map[string]any)
	r := &reader{o: o, what: what}
	if !ok || o == nil {
		r.err = decodeError("%s: not a JSON object", what)
	}
	return r
}

// done gives the model, or the error when a required field was not there.
func done[T any](r *reader, v *T) (*T, error) {
	if r.err != nil {
		return nil, r.err
	}
	return v, nil
}

func (r *reader) base() Base { return Base{Raw: r.o} }

func (r *reader) text(key string) *string { return readText(r.o[key]) }

func (r *reader) num(key string) *float64 { return readNum(r.o[key]) }

func (r *reader) whole(key string) *int64 { return readInt(r.o[key]) }

func (r *reader) flag(key string) *bool {
	if v, ok := r.o[key].(bool); ok {
		return &v
	}
	return nil
}

// on is a flag that is false when it was not sent.
func (r *reader) on(key string) bool {
	v, _ := r.o[key].(bool)
	return v
}

func (r *reader) time(key string) *time.Time {
	if v, ok := r.o[key].(string); ok {
		return parseTime(v)
	}
	return nil
}

// items is the array, or an empty one.
func (r *reader) items(key string) []any {
	v, _ := r.o[key].([]any)
	return v
}

// texts are the strings of an array (anything else in it is left out).
func (r *reader) texts(key string) []string {
	var out []string
	for _, v := range r.items(key) {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// nums is an array of exactly n numbers, else nil.
func (r *reader) nums(key string, n int) []float64 { return readNums(r.o[key], n) }

// readNums is an array of exactly n numbers, else nil.
func readNums(v any, n int) []float64 {
	items, _ := v.([]any)
	if len(items) != n {
		return nil
	}
	out := make([]float64, n)
	for i, item := range items {
		x := readNum(item)
		if x == nil {
			return nil
		}
		out[i] = *x
	}
	return out
}

// obj is the object, or nil.
func (r *reader) obj(key string) map[string]any {
	v, _ := r.o[key].(map[string]any)
	return v
}

// sub reads the object of a key (an empty one when it is not there).
func (r *reader) sub(key string) *reader { return &reader{o: r.obj(key)} }

func (r *reader) missing(what, key string) {
	if r.err == nil {
		r.err = decodeError("%s: no %s'%s'", r.what, what, key)
	}
}

func (r *reader) needText(key string) string {
	v := r.text(key)
	if v == nil {
		r.missing("", key)
		return ""
	}
	return *v
}

func (r *reader) needTime(key string) time.Time {
	v := r.time(key)
	if v == nil {
		r.missing("time ", key)
		return time.Time{}
	}
	return *v
}

func (r *reader) needWhole(key string) int64 {
	v := r.whole(key)
	if v == nil {
		r.missing("whole number ", key)
		return 0
	}
	return *v
}

// one reads a nested object; nil when it is missing. What it reads needs no field, so it always decodes.
func one[T any](r *reader, key string, read func(any) (*T, error)) *T {
	o := r.obj(key)
	if o == nil {
		return nil
	}
	v, _ := read(o)
	return v
}

// many reads the objects of an array; those that do not decode are left out.
func many[T any](r *reader, key string, read func(any) (*T, error)) []T {
	var out []T
	for _, item := range r.items(key) {
		if v, err := read(item); err == nil {
			out = append(out, *v)
		}
	}
	return out
}

// unmarshal reads a model from JSON, for encoding/json.
func unmarshal[T any](b []byte, out *T, read func(any) (*T, error)) error {
	data, err := parseJSON(string(b))
	if err != nil {
		return decodeError("%s", err)
	}
	v, err := read(data)
	if err != nil {
		return err
	}
	*out = *v
	return nil
}

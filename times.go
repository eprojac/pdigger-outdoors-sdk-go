package pdiggeroutdoors

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// When is a time as the API takes it: text such as "2026-12-03T05:31:20Z", "2026-12-03", "now", "-2h" (before the
// newest data) or "+00:10:00" (after the start of a stream), or what Time, Date and Epoch make. Words are passed on as
// they are: the unit knows its streams and checks them.
type When string

// Time is a point in time as a When. It is cut to the millisecond.
func Time(t time.Time) When {
	if s := t.Unix(); s < minMS/1000 || s > maxMS/1000 {
		return notATime(" (before year 1 or after year 9999): " + t.UTC().Format(time.RFC3339))
	}
	return When(iso(t))
}

// Date is the day of t, as t's own zone has it, as a When: "2026-12-03". The API reads it as a day of UTC.
func Date(t time.Time) When { return When(t.Format("2006-01-02")) }

// Epoch is a number of seconds since 1970-01-01T00:00:00Z as a When, rounded to the millisecond (halves up).
func Epoch(seconds float64) When {
	if !(math.Abs(seconds) <= 1e11) {
		return notATime(": epoch seconds are a number of at most 1e11 in size")
	}
	ms := roundHalfUp(seconds * 1000)
	if ms < minMS {
		return notATime(" (before year 1 or after year 9999): " + strconv.FormatFloat(seconds, 'f', -1, 64))
	}
	return When(iso(fromMS(ms)))
}

// wrongTime begins a When that is no time: the call that gets it answers with an error.
const wrongTime = "\x00"

func notATime(why string) When { return When(wrongTime + why) }

const (
	minMS       = -62135596800000 // 0001-01-01T00:00:00.000Z
	maxMS       = 253402300799999 // 9999-12-31T23:59:59.999Z
	earliestMS  = minMS + dayMS   // the first time that can be asked for
	latestMS    = 253402128000000 // 9999-12-30T00:00:00.000Z, the last one
	dayMS       = 86_400_000
	hourMS      = 3_600_000
	isoLayout   = "2006-01-02T15:04:05.000Z"
	blanksOfISO = " \t\r\n"
)

var (
	isoPattern = regexp.MustCompile(
		`^(\d{4})-(\d\d)-(\d\d)[Tt ](\d\d):(\d\d)(?::(\d\d)(?:\.(\d{1,9}))?)? ?([Zz]|[+-]\d\d:?\d\d)?$`)
	datePattern   = regexp.MustCompile(`^(\d{4})-(\d\d)-(\d\d)$`)
	backPattern   = regexp.MustCompile(`^-(\d{1,9}(?:\.\d{1,3})?)([smhd])$`)
	offsetPattern = regexp.MustCompile(`^\+(\d{1,4}):([0-5]\d):([0-5]\d(?:\.\d{1,9})?)$`)
	lastPattern   = regexp.MustCompile(`^-?(\d{1,9}(?:\.\d{1,3})?[smhd])$`)
	unitMS        = map[string]float64{"s": 1000, "m": 60_000, "h": hourMS, "d": dayMS}
)

// fromMS is the time so many milliseconds after 1970-01-01T00:00:00Z.
func fromMS(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

// shifted is the time so many milliseconds after t; the first or the last time there is when that would be beyond it.
func shifted(t time.Time, ms int64) time.Time {
	return fromMS(min(max(t.UnixMilli()+ms, minMS), maxMS))
}

// iso writes a time as the API does: 2026-12-03T05:31:20.250Z.
func iso(t time.Time) string { return t.UTC().Format(isoLayout) }

// isoOrNil is a time as data: text, or nil.
func isoOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return iso(*t)
}

// secondsBetween is how many seconds pass from start to end.
func secondsBetween(start, end time.Time) float64 {
	return float64(end.UnixMilli()-start.UnixMilli()) / 1000
}

// roundHalfUp is the whole number next to x, halves up.
func roundHalfUp(x float64) int64 { return int64(math.Floor(float64(x) + 0.5)) }

// parseDate reads a date that exists.
func parseDate(text string) (ms int64, ok bool) {
	m := datePattern.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	return dayOf(m[1], m[2], m[3])
}

// dayOf is the first instant of a date that exists.
func dayOf(year, month, day string) (ms int64, ok bool) {
	t := time.Date(digits(year), time.Month(digits(month)), digits(day), 0, 0, 0, 0, time.UTC)
	if digits(year) < 1 || t.Month() != time.Month(digits(month)) || t.Day() != digits(day) {
		return 0, false
	}
	return t.UnixMilli(), true
}

// digits is the number of a few digits (0 for none).
func digits(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// parseTime reads an ISO 8601 date and time (Z, an offset, or none, which is UTC), rounded to the millisecond; nil when
// it is none.
func parseTime(text string) *time.Time {
	m := isoPattern.FindStringSubmatch(strings.Trim(text, blanksOfISO))
	if m == nil {
		return nil
	}
	ms, ok := dayOf(m[1], m[2], m[3])
	hour, minute, second := digits(m[4]), digits(m[5]), digits(m[6])
	if !ok || hour > 23 || minute > 59 || second > 59 {
		return nil
	}
	ms += int64(hour*hourMS + minute*60_000 + second*1000)
	if m[7] != "" {
		fraction := m[7] + "000"
		ms += int64(digits(fraction[:3]))
		if fraction[3] >= '5' {
			ms++
		}
	}
	if ms > maxMS {
		return nil
	}
	if zone := m[8]; zone != "" && zone != "Z" && zone != "z" {
		hours, minutes := digits(zone[1:3]), digits(zone[len(zone)-2:])
		if hours > 23 || minutes > 59 {
			return nil
		}
		shift := int64(hours*hourMS + minutes*60_000)
		if zone[0] == '+' {
			shift = -shift
		}
		ms += shift
	}
	if ms < minMS || ms > maxMS {
		return nil
	}
	t := fromMS(ms)
	return &t
}

// param is a time as the API takes it.
func (w When) param(field string) (string, error) {
	if why, wrong := strings.CutPrefix(string(w), wrongTime); wrong {
		return "", badParam(field, "not a time%s", why)
	}
	return trim(string(w)), nil
}

// window is a stretch of time that is asked for: since and until, or last, or day. What is not given is nil.
type window struct {
	since, until, day *When
	last              *string
}

// params are the API's from and to, or nil where there is none.
func (w window) params() (from, to *string, err error) {
	ways := 0
	for _, given := range []bool{w.since != nil || w.until != nil, w.last != nil, w.day != nil} {
		if given {
			ways++
		}
	}
	if ways > 1 {
		return nil, nil, badParam("last", "give since and until, or last, or day, not several of them")
	}
	if w.last != nil {
		m := lastPattern.FindStringSubmatch(trim(*w.last))
		if m == nil {
			return nil, nil, badParam("last", "last is a number and s, m, h or d, as in '2h', not %s", quoted(*w.last))
		}
		return Ptr("-" + m[1]), nil, nil
	}
	if w.day != nil {
		text := trim(string(*w.day))
		if _, ok := parseDate(text); !ok {
			return nil, nil, badParam("day", "day is a date, as in '2026-11-06', not %s", quoted(text))
		}
		return &text, &text, nil
	}
	if from, err = timeParam(w.since, "since"); err != nil {
		return nil, nil, err
	}
	to, err = timeParam(w.until, "until")
	return from, to, err
}

// timeParam is a time as the API takes it, or nil.
func timeParam(w *When, field string) (*string, error) {
	if w == nil {
		return nil, nil
	}
	text, err := w.param(field)
	if err != nil {
		return nil, err
	}
	return &text, nil
}

// resolve is the instant a time parameter means, as the unit reads it: an ISO time; a date (its first instant, for "to"
// the next day's); "now" and -90s, -15m, -2h, -3d from newest, the newest data of what is asked; +HH:MM:SS from start,
// the stream's first data.
func resolve(text, role string, newest, start *time.Time) (time.Time, error) {
	text = trim(text)
	ms, ok := int64(0), false
	if t := parseTime(text); t != nil {
		ms, ok = t.UnixMilli(), true
	} else {
		var err error
		if ms, ok, err = meant(text, role, newest, start); err != nil {
			return time.Time{}, err
		}
	}
	if !ok || ms < earliestMS || ms > latestMS {
		return time.Time{}, badParam(role, "not a time: %s", quoted(text))
	}
	return fromMS(ms), nil
}

// meant is what a date, "now", -15m or +00:10:00 means.
func meant(text, role string, newest, start *time.Time) (ms int64, ok bool, err error) {
	if ms, ok = parseDate(text); ok {
		if role == "to" {
			ms += dayMS
		}
		return ms, true, nil
	}
	back := backPattern.FindStringSubmatch(text)
	if text == "now" || back != nil {
		if newest == nil {
			e := failure(CodeNoData, "there is no data yet")
			e.Field = role
			return 0, false, e
		}
		ms = newest.UnixMilli()
		if back != nil {
			ms -= roundHalfUp(decimal(back[1]) * unitMS[back[2]])
		}
		return ms, true, nil
	}
	offset := offsetPattern.FindStringSubmatch(text)
	if offset == nil || start == nil {
		return 0, false, nil
	}
	ms = start.UnixMilli() + int64(digits(offset[1]))*hourMS + int64(digits(offset[2]))*60_000
	return ms + roundHalfUp(decimal(offset[3])*1000), true, nil
}

// decimal is the number of a few digits with a point.
func decimal(s string) float64 {
	x, _ := strconv.ParseFloat(s, 64)
	return x
}

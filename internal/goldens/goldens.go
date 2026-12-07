// Package goldens makes the golden files of a recording (SDK-DESIGN.md, 9.1). The tests compare them with the fixtures,
// and tools/parity prints them, so that the hub can compare the four languages.
package goldens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/bridge"
)

// moments: at how many moments, evenly spread over the recording, now.txt looks.
const moments = 11

// File is a golden file: a text, or JSON.
type File struct{ Name, Text string }

// Of are the golden files of a recording, in the order of SDK-DESIGN.md.
func Of(ctx context.Context, recording string) ([]File, error) {
	replay, err := outdoors.OpenReplay(ctx, recording, nil)
	if err != nil {
		return nil, err
	}
	m := &maker{ctx: ctx, replay: replay}
	all := m.visits("all")
	files := []File{
		{"yard.txt", m.yard()},
		{"messages.txt", m.messages()},
		{"versions.txt", m.versions()},
		{"reports.txt", all.Describe() + "\n"},
		{"reports.json", dump(all)},
		{"follow.txt", m.follow()},
		{"events.txt", m.events()},
		{"now.txt", m.now()},
		{"counts.txt", m.counts(true)},
		{"counts.json", m.counts(false)},
		{"alignment.txt", m.alignment()},
		{"summary.txt", m.summary(true)},
		{"summary.json", m.summary(false)},
	}
	return files, m.err
}

// Page are the golden texts of a recording, one after the other, each below a line with its name.
func Page(ctx context.Context, recording string) (string, error) {
	files, err := Of(ctx, recording)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f.Name, ".txt") {
			out.WriteString("== " + f.Name + "\n" + f.Text)
		}
	}
	return out.String(), nil
}

// maker asks a replay, and keeps what went wrong.
type maker struct {
	ctx    context.Context
	replay *outdoors.Replay
	err    error
}

// said is the text of a result; nothing when there was an error.
func (m *maker) said(result outdoors.Described, err error) string {
	if err != nil {
		m.err = errors.Join(m.err, err)
		return ""
	}
	return result.Describe() + "\n"
}

// dump is a result as JSON (every result has one).
func dump(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// code is the code of an error.
func code(err error) outdoors.ErrorCode { return outdoors.AsError(err).Code }

// What follows asks for what no recording refuses.

func (m *maker) visits(kind string) outdoors.Visits {
	visits, _ := m.replay.Visits(m.ctx, &outdoors.VisitsOptions{Kind: kind})
	return visits
}

func (m *maker) places() outdoors.Results[*outdoors.Place] {
	places, _ := m.replay.Places(m.ctx)
	return places
}

func (m *maker) yard() string {
	streams, _ := m.replay.Streams(m.ctx)
	return fmt.Sprintf("%s\n%s\n%s\nskipped lines: %d\n", m.replay.Describe(), m.places().Describe(), streams.Describe(),
		m.replay.Skipped())
}

func (m *maker) messages() string {
	var out strings.Builder
	for _, message := range m.replay.Messages() {
		out.WriteString(message.Describe() + "\n")
	}
	return out.String()
}

// versions is the report of every version of every visit: open and merged ones too.
func (m *maker) versions() string {
	var out strings.Builder
	for _, message := range m.replay.Messages() {
		if v, ok := message.(*outdoors.VisitMessage); ok {
			report := &outdoors.VisitReport{Visit: v.Visit, Names: m.replay.Header().Names()}
			out.WriteString(report.Describe() + "\n")
		}
	}
	return out.String()
}

func (m *maker) follow() string {
	var out strings.Builder
	for visit, err := range m.replay.Follow(m.ctx, &outdoors.FollowOptions{Kind: "all"}) {
		out.WriteString(m.said(visit, err))
	}
	return orElse(out.String(), "no visits\n")
}

func orElse(text, other string) string {
	if text == "" {
		return other
	}
	return text
}

func (m *maker) events() string { return m.said(m.replay.Events(m.ctx, nil)) }

// now is what was at every place at moments spread over the recording, and every recorded "now" message.
func (m *maker) now() string {
	facts := bridge.NewHistory(m.replay.Header(), true).(interface {
		Add(outdoors.Message)
		Bounds(place, stream string) (first, newest time.Time, err error)
	})
	for _, message := range m.replay.Messages() {
		facts.Add(message)
	}
	var out strings.Builder
	for _, place := range m.places() {
		first, newest, err := facts.Bounds(place.ID, "")
		if err != nil {
			fmt.Fprintf(&out, "%s: %s\n", place.ID, code(err))
			continue
		}
		lo, hi := first.UnixMilli(), newest.UnixMilli()
		for i := range int64(moments) {
			at := time.UnixMilli(lo + (hi-lo)*i/(moments-1))
			out.WriteString(m.said(m.replay.At(m.ctx, outdoors.Time(at), &outdoors.NowOptions{Place: place.ID})))
		}
	}
	for _, message := range m.replay.Messages() {
		if n, ok := message.(*outdoors.NowMessage); ok {
			out.WriteString(n.Now.Describe() + "\n")
		}
	}
	return orElse(out.String(), "no places\n")
}

func (m *maker) counts(text bool) string {
	var out strings.Builder
	rows := []any{}
	ids := []string{""}
	for _, p := range m.places() {
		ids = append(ids, p.ID)
	}
	for _, place := range ids {
		for _, kind := range []string{"vehicle", "person", "all"} {
			for _, bucket := range []string{"hour", "day"} {
				o := &outdoors.CountsOptions{Place: place, Kind: kind, Bucket: bucket}
				counts, err := m.replay.Counts(m.ctx, o)
				if err != nil {
					fmt.Fprintf(&out, "%s, %s, %s: %s\n", orElse(place, "all places"), kind, bucket, code(err))
					rows = append(rows, map[string]any{"error": code(err)})
					continue
				}
				out.WriteString(counts.Describe() + "\n")
				rows = append(rows, withoutEmpty(counts))
			}
		}
	}
	if text {
		return out.String()
	}
	return dump(rows)
}

// withoutEmpty are counts with only the buckets in which something came or left, and how many buckets there are in all.
func withoutEmpty(counts *outdoors.Counts) map[string]any {
	out := counts.ToMap()
	busy := []any{}
	for i, b := range counts.Buckets {
		if b.Arrived > 0 || b.Left > 0 {
			busy = append(busy, out["buckets"].([]any)[i])
		}
	}
	out["bucket_count"], out["buckets"] = len(counts.Buckets), busy
	return out
}

func (m *maker) alignment() string {
	var out strings.Builder
	for _, place := range m.places() {
		a, err := m.replay.Alignment(m.ctx, &outdoors.AlignmentOptions{Place: place.ID})
		if err != nil {
			fmt.Fprintf(&out, "%s: %s\n", place.ID, code(err))
			continue
		}
		out.WriteString(a.Describe() + "\n")
	}
	for _, message := range m.replay.Messages() {
		if a, ok := message.(*outdoors.AlignmentMessage); ok {
			out.WriteString(a.Alignment.Describe() + "\n")
		}
	}
	return orElse(out.String(), "no places\n")
}

func (m *maker) summary(text bool) string {
	var out strings.Builder
	all := map[string]any{}
	for _, kind := range []string{"vehicle", "person", "all"} {
		s := m.visits(kind).Summary()
		out.WriteString(kind + "\n" + s.Describe() + "\n")
		all[kind] = s
	}
	if text {
		return out.String()
	}
	return dump(all)
}

package pdiggeroutdoors

import (
	"encoding/json"
	"time"
)

// Message is a message of the unit's live stream, or of a recording. What it says depends on its kind, and so does its
// type: *VisitMessage, *EventMessage, *AlignmentMessage, *StreamMessage (these four are kept in the unit's log and have
// its number), *NowMessage, *HelloMessage, *GapMessage, *ByeMessage, or *OtherMessage for a kind this SDK does not know.
type Message interface {
	Described
	// Kind is visit, event, alignment, stream, now, hello, gap, bye, or one this SDK does not know.
	Kind() string
	// ID is the log's number of the message; it only goes up. Nil for what is not in the log.
	ID() *int64
	// Time is when the unit logged it, in a recording; nil on the live stream.
	Time() *time.Time
	// Data is the JSON object as the unit sent it.
	Data() map[string]any
}

// message is what every message has.
type message struct {
	kind string
	id   *int64
	time *time.Time
	data map[string]any
}

func (m *message) Kind() string         { return m.kind }
func (m *message) ID() *int64           { return m.id }
func (m *message) Time() *time.Time     { return m.time }
func (m *message) Data() map[string]any { return m.data }

// Describe is one line of plain English.
func (m *message) Describe() string { return words(m.kind) }

// ToMap is the message as a line of a recording holds it.
func (m *message) ToMap() map[string]any {
	return map[string]any{"id": orNil(m.id), "time": isoOrNil(m.time), "kind": m.kind, "data": copyMap(m.data)}
}

// MarshalJSON writes ToMap.
func (m *message) MarshalJSON() ([]byte, error) { return json.Marshal(m.ToMap()) }

// HelloMessage is the first message of a connection.
type HelloMessage struct {
	message
	// Boot changes whenever the unit starts.
	Boot *string
	// NewestID is the newest number of the log then; later messages are newer.
	NewestID *int64
	UnitTime *time.Time
}

// Describe is one line of plain English.
func (m *HelloMessage) Describe() string {
	if m.UnitTime == nil {
		return "connected"
	}
	return "connected at " + dayTime(*m.UnitTime)
}

// VisitMessage says that a visit opened, changed, closed, or turned out to be part of another.
type VisitMessage struct {
	message
	// Change is opened, updated, closed or merged.
	Change *string
	Visit  *Visit
	Names  *Names
}

// Describe is one line of plain English.
func (m *VisitMessage) Describe() string {
	return "visit " + words(orText(m.Change, m.Visit.State)) + ": " + visitLine(m.Visit)
}

// EventMessage says that something happened.
type EventMessage struct {
	message
	Event *Event
}

// Describe is one line of plain English.
func (m *EventMessage) Describe() string { return m.Event.Describe() }

// AlignmentMessage says that how a place's cameras fit together has changed.
type AlignmentMessage struct {
	message
	Alignment *Alignment
}

// Describe is one line of plain English.
func (m *AlignmentMessage) Describe() string { return "alignment: " + alignmentLine(m.Alignment) }

// StreamMessage says that a stream came up, went down or changed.
type StreamMessage struct {
	message
	Stream *Stream
}

// Describe is one line of plain English.
func (m *StreamMessage) Describe() string { return "stream: " + describeStream(m.Stream) }

// NowMessage is the newest picture of a place.
type NowMessage struct {
	message
	Now *Now
}

// Describe is one line of plain English.
func (m *NowMessage) Describe() string { return "now: " + nowLine(m.Now) }

// GapMessage says that the unit's log no longer holds messages that were asked for.
type GapMessage struct {
	message
	// Missed is how many; nil when the unit does not know.
	Missed *int64
}

// Describe is one line of plain English.
func (m *GapMessage) Describe() string {
	if m.Missed == nil {
		return "messages missed"
	}
	return count(*m.Missed, "message", "messages") + " missed"
}

// ByeMessage says that the unit ends this connection; the SDK connects again and goes on where it was.
type ByeMessage struct {
	message
	Reason *string
}

// Describe is one line of plain English.
func (m *ByeMessage) Describe() string {
	said := "connection ended by the unit"
	if reason := Or(m.Reason, ""); reason != "" {
		said += " (" + words(reason) + ")"
	}
	return said
}

// OtherMessage is a message of a kind this SDK does not know.
type OtherMessage struct{ message }

// loggedKinds are the kinds the unit's log keeps.
var loggedKinds = map[string]bool{"visit": true, "event": true, "alignment": true, "stream": true}

// readMessage is the typed message; a decode error when the data is not what its kind needs.
func readMessage(kind string, data any, id *int64, at *time.Time, names *Names) (Message, error) {
	r := open(data, kind)
	if r.err != nil {
		return nil, r.err
	}
	m := message{kind: kind, id: id, time: at, data: r.o}
	switch kind {
	case "visit":
		v, err := readVisit(r.obj("visit"))
		if err != nil {
			return nil, err
		}
		return &VisitMessage{message: m, Change: r.text("change"), Visit: v, Names: names}, nil
	case "event":
		e, err := readEvent(r.o, names)
		if err != nil {
			return nil, err
		}
		return &EventMessage{message: m, Event: e}, nil
	case "alignment":
		a, err := readAlignment(r.o)
		if err != nil {
			return nil, err
		}
		return &AlignmentMessage{message: m, Alignment: a}, nil
	case "stream":
		s, err := readStream(r.o)
		if err != nil {
			return nil, err
		}
		return &StreamMessage{message: m, Stream: s}, nil
	case "now":
		n, err := readNow(r.o, names)
		if err != nil {
			return nil, err
		}
		m.id = nil
		return &NowMessage{message: m, Now: n}, nil
	case "hello":
		m.id, m.time = nil, nil
		return &HelloMessage{message: m, Boot: r.text("boot"), NewestID: r.whole("id"), UnitTime: r.time("time")}, nil
	case "gap":
		m.id = nil
		return &GapMessage{message: m, Missed: r.whole("missed")}, nil
	case "bye":
		m.id, m.time = nil, nil
		return &ByeMessage{message: m, Reason: r.text("reason")}, nil
	}
	return &OtherMessage{message: m}, nil
}

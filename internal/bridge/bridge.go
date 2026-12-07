// Package bridge hands package outdoorstest what the SDK itself works with, so that the fake unit answers as the SDK
// reads: the SDK fills the variables, and outdoorstest uses them. The types of the SDK cannot be named here (it imports
// this package); outdoorstest knows what it gets.
package bridge

import "time"

// VisitAsk says which visits are asked for. "" and nil ask for nothing.
type VisitAsk struct {
	Place, Stream, Kind, Type, Load, State, Zone string
	Complete                                     *bool
	MinS                                         *float64
	Start, End                                   *time.Time
}

// EventAsk says which events are asked for. "" and nil ask for nothing.
type EventAsk struct {
	Place, Stream, Visit, Kind string
	Start, End                 *time.Time
}

// What the SDK fills in.
var (
	// NewHistory gives what is known after some messages; header is a *RecordingHeader, stretch: of a saved stretch of
	// time only what its header's times hold.
	NewHistory func(header any, stretch bool) any
	// ReadMessage gives a Message.
	ReadMessage func(kind string, data any) (any, error)
	// ParseTime reads a time as the API writes it; nil when it is none.
	ParseTime func(text string) *time.Time
	// LastMS is the last millisecond of a stretch of time that ends then.
	LastMS func(end time.Time) int64
	// Types are the types in the order of the API, and their words for one and for several.
	Types [][3]string
	// Doubts are the doubts' texts by code.
	Doubts map[string]string
	// Notes are the codes that count as notes.
	Notes map[string]bool
)

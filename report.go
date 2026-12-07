package pdiggeroutdoors

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Described is what every result has: plain English, and plain data.
type Described interface {
	// Describe is plain English.
	Describe() string
	// ToMap is the same as data, with the keys every pDigger Outdoors SDK uses.
	ToMap() map[string]any
}

// Results is a list of results that describes itself.
type Results[T Described] []T

// Describe is every result's text, one after the other ("nothing" when there is none).
func (r Results[T]) Describe() string { return describeAll(r, "nothing") }

// ToMap is {"items": [...]}.
func (r Results[T]) ToMap() map[string]any { return mapAll(r) }

// MarshalJSON writes ToMap.
func (r Results[T]) MarshalJSON() ([]byte, error) { return json.Marshal(r.ToMap()) }

func describeAll[T Described](items []T, nothing string) string {
	if len(items) == 0 {
		return nothing
	}
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = item.Describe()
	}
	return strings.Join(lines, "\n")
}

func mapAll[T Described](items []T) map[string]any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item.ToMap()
	}
	return map[string]any{"items": out}
}

// VisitReport is one visit in plain English (Describe), and as a flat row for a table (ToMap). Everything the unit
// knows about the visit is in Visit.
type VisitReport struct {
	Visit *Visit
	// Names is what zones and gates are called.
	Names *Names
}

// ID is the visit's id, such as "weighbridge-V000017".
func (r *VisitReport) ID() string { return r.Visit.ID }

// Place is the id of the place.
func (r *VisitReport) Place() *string { return r.Visit.Place }

// Kind is vehicle or person.
func (r *VisitReport) Kind() *string { return r.Visit.Kind }

// Type is the type's code, such as semi_trailer; nil when it is not known.
func (r *VisitReport) Type() *string { return r.Visit.Type }

// Noun is the type in words, such as "semi-trailer"; without a type, "vehicle" or "person".
func (r *VisitReport) Noun() string { return noun(Or(r.Visit.Type, ""), Or(r.Visit.Kind, "")) }

// State is open (still here), closed or merged.
func (r *VisitReport) State() string { return r.Visit.State }

// Start is when it was first seen.
func (r *VisitReport) Start() time.Time { return r.Visit.Start }

// End is when it was last seen; nil while it is still here.
func (r *VisitReport) End() *time.Time { return r.Visit.End }

// DurationS is how long it stayed, in seconds.
func (r *VisitReport) DurationS() *float64 { return r.Visit.DurationS }

// Complete is closed, and nothing in doubt (notes do not count).
func (r *VisitReport) Complete() bool { return r.Visit.Complete }

// Doubts are what is not sure about it.
func (r *VisitReport) Doubts() []Doubt { return r.Visit.Doubts }

// Why says in words why it is not complete.
func (r *VisitReport) Why() []string {
	why, _ := visitDoubts(r.Visit)
	return doubtWords(why)
}

// Notes say in words what else to know about it, such as "only one camera saw it where two should".
func (r *VisitReport) Notes() []string {
	_, more := visitDoubts(r.Visit)
	return doubtWords(more)
}

// LoadCame is the load when it came, in words, such as "50-75 % full"; nil when it is not known.
func (r *VisitReport) LoadCame() *string { return someText(factsOfLoad(r.Visit).came) }

// LoadLeft is the load when it left, in words; nil when it is not known.
func (r *VisitReport) LoadLeft() *string { return someText(factsOfLoad(r.Visit).left) }

// Load is the load of the visit as a whole, in words; nil when it is not known.
func (r *VisitReport) Load() *string { return someText(factsOfLoad(r.Visit).all) }

// LoadChange is what happened to the load here: loaded_here, unloaded_here, none, or nil (not known).
func (r *VisitReport) LoadChange() *string { return r.Visit.LoadChange }

// LoadSure is how sure the loads are, 0 to 1: the less sure of the two readings, else the only one's.
func (r *VisitReport) LoadSure() *float64 { return factsOfLoad(r.Visit).sure }

// Cargo is the cargo in words, such as "14 block trays"; nil when there is nothing to say.
func (r *VisitReport) Cargo() *string { return someText(cargoWords(r.Visit.Cargo)) }

// Stops are its stretches of standing still.
func (r *VisitReport) Stops() []Stop { return r.Visit.Stops }

// StoppedS is how long it stood still in all, in seconds.
func (r *VisitReport) StoppedS() float64 {
	total := 0.0
	for _, s := range r.Visit.Stops {
		total += Or(s.DurationS, 0)
	}
	return round3(total)
}

// Passes are the stays in a zone in which it did not stop meanwhile.
func (r *VisitReport) Passes() []ZoneStay { return passesOf(r.Visit) }

// Gates are the lines it crossed.
func (r *VisitReport) Gates() []GateCrossing { return r.Visit.Gates }

// Cameras are the streams that saw it.
func (r *VisitReport) Cameras() []string { return visitCameras(r.Visit) }

// ClockVerified is false when its times are nominal: a recording's true start is not known.
func (r *VisitReport) ClockVerified() bool { return !slices.ContainsFunc(r.Cameras(), r.Names.nominal) }

// Describe is plain English: a line for the visit, then one for each thing to know about it.
func (r *VisitReport) Describe() string { return describeVisit(r.Visit, r.Names) }

// ToMap is a flat row: the keys are the same in every language.
func (r *VisitReport) ToMap() map[string]any {
	v, load := r.Visit, factsOfLoad(r.Visit)
	row := map[string]any{
		"id":             v.ID,
		"place":          orNil(v.Place),
		"kind":           orNil(v.Kind),
		"type":           orNil(v.Type),
		"noun":           r.Noun(),
		"state":          v.State,
		"start":          iso(v.Start),
		"end":            isoOrNil(v.End),
		"duration_s":     orNil(v.DurationS),
		"complete":       v.Complete,
		"why":            orEmpty(r.Why()),
		"notes":          orEmpty(r.Notes()),
		"load_came":      orNil(someText(load.came)),
		"load_left":      orNil(someText(load.left)),
		"load":           orNil(someText(load.all)),
		"load_change":    orNil(v.LoadChange),
		"load_sure":      orNil(load.sure),
		"cargo":          orNil(r.Cargo()),
		"trays":          nil,
		"cab":            nil,
		"body":           nil,
		"trailers":       orNil(v.Trailers),
		"hi_vis":         nil,
		"hard_hat":       nil,
		"posture":        nil,
		"stopped_s":      r.StoppedS(),
		"cameras":        orEmpty(r.Cameras()),
		"clock_verified": r.ClockVerified(),
		"text":           r.Describe(),
	}
	if v.Cargo != nil && Or(v.Cargo.Kind, "") == "block_trays" {
		row["trays"] = orNil(v.Cargo.Count)
	}
	if v.Colors != nil {
		row["cab"], row["body"] = orNil(v.Colors.Cab), orNil(v.Colors.Body)
	}
	if p := v.Person; p != nil {
		row["hi_vis"], row["hard_hat"], row["posture"] = orNil(p.HiVis), orNil(p.HardHat), orNil(p.Posture)
	}
	doubts := make([]string, len(v.Doubts))
	for i, d := range v.Doubts {
		doubts[i] = d.Code
	}
	row["doubts"] = doubts
	stops := make([]map[string]any, len(v.Stops))
	for i := range v.Stops {
		s := &v.Stops[i]
		stops[i] = map[string]any{"start": iso(s.Start), "end": isoOrNil(s.End), "duration_s": orNil(s.DurationS),
			"zone": orNil(s.Zone), "zone_name": nil, "whole": nil}
		if s.Zone != nil {
			stops[i]["zone_name"], stops[i]["whole"] = r.Names.Zone(v.Place, *s.Zone), orNil(wholeVehicle(v, s))
		}
	}
	row["stops"] = stops
	passes := r.Passes()
	through := make([]map[string]any, len(passes))
	for i, z := range passes {
		through[i] = map[string]any{"start": iso(z.Start), "end": isoOrNil(z.End), "duration_s": orNil(z.DurationS),
			"zone": z.Zone, "zone_name": r.Names.Zone(v.Place, z.Zone)}
	}
	row["passes"] = through
	gates := make([]map[string]any, len(v.Gates))
	for i, g := range v.Gates {
		gates[i] = map[string]any{"gate": orNil(g.Gate), "gate_name": nil, "time": iso(g.Time),
			"direction": orNil(g.Direction)}
		if g.Gate != nil {
			gates[i]["gate_name"] = r.Names.Gate(v.Place, *g.Gate)
		}
	}
	row["gates"] = gates
	return row
}

// MarshalJSON writes ToMap.
func (r *VisitReport) MarshalJSON() ([]byte, error) { return json.Marshal(r.ToMap()) }

// Visits are the reports of many visits.
type Visits []*VisitReport

// Describe is every visit's report, one after the other ("no visits" when there is none).
func (v Visits) Describe() string { return describeAll(v, "no visits") }

// ToMap is {"items": [...]}, a row for every visit.
func (v Visits) ToMap() map[string]any { return mapAll(v) }

// MarshalJSON writes ToMap.
func (v Visits) MarshalJSON() ([]byte, error) { return json.Marshal(v.ToMap()) }

// Summary is all of them in a few lines.
func (v Visits) Summary() *Summary { return Summarize(v) }

// Summary is many visits in a few lines (visits merged into others do not count).
type Summary struct {
	Visits   int
	Vehicles int
	People   int
	Open     int
	Closed   int
	// Complete is how many are closed, with nothing in doubt (notes do not count).
	Complete int
	// First is the earliest start.
	First *time.Time
	// Last is the latest time anything was there.
	Last *time.Time
	// Types are the vehicles by type (unknown when it is not known).
	Types map[string]int
	// Loads are the visits with a load to ask for, by its state: loaded, empty, covered, hidden, or unknown.
	Loads map[string]int
	// LoadChanges are those of them that are closed, by what happened to the load here: loaded_here, unloaded_here,
	// none (it did not change), or unknown.
	LoadChanges map[string]int
	MeanS       *float64
	LongestS    *float64
	LongestID   *string
	Stops       int
	StoppedS    float64
	// StopZones are the stops on a zone, by the zone's name.
	StopZones map[string]int
	// Cameras are the visits every stream saw.
	Cameras map[string]int
	Places  map[string]int
	// Doubts say why closed visits are not complete, by code.
	Doubts map[string]int
}

// Summarize is the summary of these visits, in their order.
func Summarize(reports []*VisitReport) *Summary {
	s := &Summary{Types: map[string]int{}, Loads: map[string]int{}, LoadChanges: map[string]int{},
		StopZones: map[string]int{}, Cameras: map[string]int{}, Places: map[string]int{}, Doubts: map[string]int{}}
	stays, total, stopped := 0, 0.0, 0.0
	for _, r := range reports {
		v := r.Visit
		if v.State == "merged" {
			continue
		}
		s.Visits++
		s.Stops += len(v.Stops)
		if s.First == nil || v.Start.Before(*s.First) {
			s.First = Ptr(v.Start)
		}
		if last := Or(v.End, v.Start); s.Last == nil || last.After(*s.Last) {
			s.Last = &last
		}
		switch Or(v.Kind, "") {
		case "vehicle":
			s.Vehicles++
			s.Types[orText(v.Type, "unknown")]++
		case "person":
			s.People++
		}
		for _, stop := range v.Stops {
			stopped += Or(stop.DurationS, 0)
			if Or(stop.Zone, "") != "" {
				s.StopZones[r.Names.Zone(v.Place, *stop.Zone)]++
			}
		}
		for _, c := range r.Cameras() {
			s.Cameras[c]++
		}
		if v.Place != nil {
			s.Places[*v.Place]++
		}
		if hasLoad(v) {
			s.Loads[loadState(v, "unknown")]++
		}
		if v.State == "open" {
			s.Open++
		}
		if v.State != "closed" {
			continue
		}
		s.Closed++
		if hasLoad(v) {
			change := Or(v.LoadChange, "")
			if changeWords[change] == "" {
				change = "unknown"
			}
			s.LoadChanges[change]++
		}
		if v.Complete {
			s.Complete++
		} else {
			why, _ := visitDoubts(v)
			for code := range codesOf(why) {
				s.Doubts[code]++
			}
		}
		if v.DurationS != nil {
			stays++
			total += *v.DurationS
			if s.LongestS == nil || *v.DurationS > *s.LongestS {
				s.LongestS, s.LongestID = v.DurationS, &v.ID
			}
		}
	}
	if stays > 0 {
		s.MeanS = Ptr(round3(total / float64(stays)))
	}
	s.StoppedS = round3(stopped)
	return s
}

// Describe is a few lines of plain English.
func (s *Summary) Describe() string { return describeSummary(s) }

// ToMap is the same as data.
func (s *Summary) ToMap() map[string]any {
	return map[string]any{
		"visits":       s.Visits,
		"vehicles":     s.Vehicles,
		"people":       s.People,
		"open":         s.Open,
		"closed":       s.Closed,
		"complete":     s.Complete,
		"not_complete": s.Closed - s.Complete,
		"first":        isoOrNil(s.First),
		"last":         isoOrNil(s.Last),
		"types":        copyCounts(s.Types),
		"loads":        copyCounts(s.Loads),
		"load_changes": copyCounts(s.LoadChanges),
		"mean_s":       orNil(s.MeanS),
		"longest_s":    orNil(s.LongestS),
		"longest_id":   orNil(s.LongestID),
		"stops":        s.Stops,
		"stopped_s":    s.StoppedS,
		"stop_zones":   copyCounts(s.StopZones),
		"cameras":      copyCounts(s.Cameras),
		"places":       copyCounts(s.Places),
		"doubts":       copyCounts(s.Doubts),
	}
}

// MarshalJSON writes ToMap.
func (s *Summary) MarshalJSON() ([]byte, error) { return json.Marshal(s.ToMap()) }

// someText is a text, or nil when it is empty.
func someText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// orNil is a value as data, nil when there is none.
func orNil[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

// orEmpty is a list as data, an empty one when there is none.
func orEmpty(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func copyCounts(counts map[string]int) map[string]int {
	out := make(map[string]int, len(counts))
	for k, n := range counts {
		out[k] = n
	}
	return out
}

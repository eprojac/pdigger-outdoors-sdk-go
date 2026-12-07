package pdiggeroutdoors

import (
	"encoding/json"
	"strconv"
	"time"
)

// Base is what every object of the API has: the JSON it was read from. Every model can also be read from JSON with
// json.Unmarshal, and json.Marshal writes the JSON it was read from.
type Base struct {
	// Raw is the JSON object as the unit sent it, with fields that this SDK does not know. Numbers are json.Number, so
	// that none is changed.
	Raw map[string]any
}

// ToMap is a copy of the JSON object as the unit sent it.
func (b Base) ToMap() map[string]any { return copyMap(b.Raw) }

// MarshalJSON writes the JSON object as the unit sent it ({} when there is none).
func (b Base) MarshalJSON() ([]byte, error) {
	if b.Raw == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(b.Raw)
}

// ---- small parts ----------------------------------------------------------------------------------------------------

// ModelInfo is the neural network that reads the pictures.
type ModelInfo struct {
	Base
	Name    *string
	Version *string
}

func readModelInfo(data any) (*ModelInfo, error) {
	r := open(data, "ModelInfo")
	return done(r, &ModelInfo{Base: r.base(), Name: r.text("name"), Version: r.text("version")})
}

// Clock says where a stream's times come from.
type Clock struct {
	Base
	Source *string
	// Verified is false when the times are nominal (a recording whose true start time is not known).
	Verified *bool
}

func readClock(data any) (*Clock, error) {
	r := open(data, "Clock")
	return done(r, &Clock{Base: r.base(), Source: r.text("source"), Verified: r.flag("verified")})
}

// AlignmentBrief says in short how well a place's cameras are tied together.
type AlignmentBrief struct {
	Base
	State *string
	Text  *string
}

func readAlignmentBrief(data any) (*AlignmentBrief, error) {
	r := open(data, "AlignmentBrief")
	return done(r, &AlignmentBrief{Base: r.base(), State: r.text("state"), Text: r.text("text")})
}

// Load is what a vehicle carries in the bed, as seen.
type Load struct {
	Base
	// State is loaded, empty, covered (under a sheet), hidden (out of sight), or nil (not established).
	State *string
	// Band is how full, in percent: lowest and highest.
	Band *[2]float64
	// Sure is how sure the unit is, 0 to 1.
	Sure *float64
	Text *string
	// PerTrailer is each trailer's load of a rig of two whose load is established, front first; else empty.
	PerTrailer []TrailerLoad
}

func readLoad(data any) (*Load, error) {
	r := open(data, "Load")
	return done(r, &Load{
		Base:       r.base(),
		State:      r.text("state"),
		Band:       two(r.nums("band", 2)),
		Sure:       r.num("sure"),
		Text:       r.text("text"),
		PerTrailer: many(r, "per_trailer", readTrailerLoad),
	})
}

// TrailerLoad is the load of one trailer of a rig of two (Load.PerTrailer).
type TrailerLoad struct {
	Base
	// Position is front or rear.
	Position string
	// State is loaded, empty, covered, hidden (out of sight), or nil (not established).
	State *string
	// Band is how full, in percent: lowest and highest.
	Band *[2]float64
	// Text is the unit's own words, such as "loaded, about 75-100 % full".
	Text *string
}

func readTrailerLoad(data any) (*TrailerLoad, error) {
	r := open(data, "TrailerLoad")
	return done(r, &TrailerLoad{
		Base:     r.base(),
		Position: r.needText("position"),
		State:    r.text("state"),
		Band:     two(r.nums("band", 2)),
		Text:     r.text("text"),
	})
}

// Cargo is what kind of cargo it is, and how many block trays when it is those.
type Cargo struct {
	Base
	Kind  *string
	Count *int64
	// Fixed says whether the count is settled for the visit.
	Fixed bool
	Text  *string
}

func readCargo(data any) (*Cargo, error) {
	r := open(data, "Cargo")
	return done(r, &Cargo{
		Base:  r.base(),
		Kind:  r.text("kind"),
		Count: r.whole("count"),
		Fixed: r.on("fixed"),
		Text:  r.text("text"),
	})
}

// ---- streams and places ---------------------------------------------------------------------------------------------

// Stream is one camera's view over time: a live camera, or a recording gathered earlier.
type Stream struct {
	Base
	ID    string
	Name  *string
	Place *string
	// Kind is camera or recording.
	Kind *string
	// State is live, connecting, no_signal, offline, idle, replaying or stored.
	State      *string
	StateSince *time.Time
	// FPS is how many frames a second there were over the last 10 s.
	FPS    *float64
	Width  *int64
	Height *int64
	// Start is the first data there is (the API's from).
	Start *time.Time
	// End is the newest data there is (the API's to).
	End       *time.Time
	DurationS *float64
	Clock     *Clock
	// Calibrated says whether the camera's place in the yard was measured.
	Calibrated *bool
	// Picture says whether there are pictures of it.
	Picture bool
	// Visits is how many visits it saw.
	Visits *int64
	// Model is the name of the neural network that reads its pictures.
	Model *string
}

func readStream(data any) (*Stream, error) {
	r := open(data, "Stream")
	return done(r, &Stream{
		Base:       r.base(),
		ID:         r.needText("id"),
		Name:       r.text("name"),
		Place:      r.text("place"),
		Kind:       r.text("kind"),
		State:      r.text("state"),
		StateSince: r.time("state_since"),
		FPS:        r.num("fps"),
		Width:      r.whole("width"),
		Height:     r.whole("height"),
		Start:      r.time("from"),
		End:        r.time("to"),
		DurationS:  r.num("duration_s"),
		Clock:      one(r, "clock", readClock),
		Calibrated: r.flag("calibrated"),
		Picture:    r.on("picture"),
		Visits:     r.whole("visits"),
		Model:      modelName(r),
	})
}

// Describe is one line of plain English.
func (s *Stream) Describe() string { return describeStream(s) }

// Zone is a marked area of a place, such as the scale.
type Zone struct {
	Base
	ID      string
	Name    *string
	Polygon [][2]float64
}

func readZone(data any) (*Zone, error) {
	r := open(data, "Zone")
	return done(r, &Zone{Base: r.base(), ID: r.needText("id"), Name: r.text("name"), Polygon: points(r, "polygon")})
}

// Gate is a marked line of a place, such as a barrier.
type Gate struct {
	Base
	ID   string
	Name *string
	Line [][2]float64
}

func readGate(data any) (*Gate, error) {
	r := open(data, "Gate")
	return done(r, &Gate{Base: r.base(), ID: r.needText("id"), Name: r.text("name"), Line: points(r, "line")})
}

// PlaceCamera is where a camera stands and where it looks, in the place's coordinates.
type PlaceCamera struct {
	Base
	Stream   string
	X        *float64
	Y        *float64
	Height   *float64
	FOVDeg   *float64
	LooksDeg *float64
}

func readPlaceCamera(data any) (*PlaceCamera, error) {
	r := open(data, "PlaceCamera")
	return done(r, &PlaceCamera{
		Base:     r.base(),
		Stream:   r.needText("stream"),
		X:        r.num("x"),
		Y:        r.num("y"),
		Height:   r.num("height"),
		FOVDeg:   r.num("fov_deg"),
		LooksDeg: r.num("looks_deg"),
	})
}

// Place is one location of the yard, seen by one or more streams.
type Place struct {
	Base
	ID   string
	Name *string
	// Units is m, relative, or nil.
	Units     *string
	Streams   []string
	Live      *bool
	Start     *time.Time
	End       *time.Time
	Zones     []Zone
	Gates     []Gate
	Cameras   []PlaceCamera
	Alignment *AlignmentBrief
}

func readPlace(data any) (*Place, error) {
	r := open(data, "Place")
	return done(r, &Place{
		Base:      r.base(),
		ID:        r.needText("id"),
		Name:      r.text("name"),
		Units:     r.text("units"),
		Streams:   r.texts("streams"),
		Live:      r.flag("live"),
		Start:     r.time("from"),
		End:       r.time("to"),
		Zones:     many(r, "zones", readZone),
		Gates:     many(r, "gates", readGate),
		Cameras:   many(r, "cameras", readPlaceCamera),
		Alignment: one(r, "alignment", readAlignmentBrief),
	})
}

// Describe is one line of plain English.
func (p *Place) Describe() string { return describePlace(p) }

// ---- now ------------------------------------------------------------------------------------------------------------

// YardObject is a vehicle or a person at a place (the API's Object).
type YardObject struct {
	Base
	ID    string
	Visit *string
	// Kind is vehicle or person.
	Kind        *string
	Type        *string
	Label       *string
	TypeSure    *float64
	Description *string
	// X and Y are where it is, in the place's coordinates. Both as a pair: Position.
	X          *float64
	Y          *float64
	HeadingDeg *float64
	// SizeM is length, width and height.
	SizeM    *[3]float64
	SpeedMPS *float64
	// State is moving, standing or unknown.
	State *string
	// Since is when its present state (moving, standing) began.
	Since *time.Time
	// Seen is when it was last seen.
	Seen *time.Time
	// Cameras are the streams that see it now.
	Cameras []string
	// Tracks is its track on every stream.
	Tracks map[string]string
	// Boxes is where it is in every stream's picture: left, top, right, bottom, as shares of the picture.
	Boxes map[string][4]float64
	Zones []string
	Load  *Load
	Cargo *Cargo
}

func readYardObject(data any) (*YardObject, error) {
	r := open(data, "Object")
	position := r.sub("position")
	o := &YardObject{
		Base:        r.base(),
		ID:          r.needText("id"),
		Visit:       r.text("visit"),
		Kind:        r.text("kind"),
		Type:        r.text("type"),
		Label:       r.text("label"),
		TypeSure:    r.num("type_sure"),
		Description: r.text("description"),
		X:           position.num("x"),
		Y:           position.num("y"),
		HeadingDeg:  r.num("heading_deg"),
		SizeM:       three(r.nums("size_m", 3)),
		SpeedMPS:    r.num("speed_mps"),
		State:       r.text("state"),
		Since:       r.time("since"),
		Seen:        r.time("seen"),
		Cameras:     r.texts("cameras"),
		Tracks:      map[string]string{},
		Boxes:       map[string][4]float64{},
		Zones:       r.texts("zones"),
		Load:        one(r, "load", readLoad),
		Cargo:       one(r, "cargo", readCargo),
	}
	for stream, track := range r.obj("tracks") {
		if track, ok := track.(string); ok {
			o.Tracks[stream] = track
		}
	}
	for stream, sent := range r.obj("boxes") {
		if box := four(readNums(sent, 4)); box != nil {
			o.Boxes[stream] = *box
		}
	}
	return done(r, o)
}

// Position is where it is; ok is false when that is not known.
func (o *YardObject) Position() (x, y float64, ok bool) { return pair(o.X, o.Y) }

// Now is what is at a place at one time.
type Now struct {
	Base
	Place string
	// Time is nil when the place has no data yet.
	Time *time.Time
	// Live is false for what the history holds for that time.
	Live      bool
	AgeS      *float64
	Vehicles  int64
	People    int64
	Objects   []YardObject
	Alignment *AlignmentBrief
	// Names is what zones are called.
	Names *Names
}

func readNow(data any, names *Names) (*Now, error) {
	r := open(data, "Now")
	n := &Now{
		Base:      r.base(),
		Place:     r.needText("place"),
		Time:      r.time("time"),
		Live:      r.on("live"),
		AgeS:      r.num("age_s"),
		Objects:   many(r, "objects", readYardObject),
		Alignment: one(r, "alignment", readAlignmentBrief),
		Names:     names,
	}
	n.Vehicles, n.People = countKinds(n.Objects)
	n.Vehicles = Or(r.whole("vehicles"), n.Vehicles)
	n.People = Or(r.whole("people"), n.People)
	return done(r, n)
}

// countKinds is how many vehicles and people these are.
func countKinds(objects []YardObject) (vehicles, people int64) {
	for i := range objects {
		switch Or(objects[i].Kind, "") {
		case "vehicle":
			vehicles++
		case "person":
			people++
		}
	}
	return vehicles, people
}

// Describe is plain English: a line for the place and one for everything there.
func (n *Now) Describe() string { return describeNow(n) }

// ---- visits ---------------------------------------------------------------------------------------------------------

// Colors are the colours of a vehicle.
type Colors struct {
	Base
	Cab  *string
	Body *string
}

func readColors(data any) (*Colors, error) {
	r := open(data, "Colors")
	return done(r, &Colors{Base: r.base(), Cab: r.text("cab"), Body: r.text("body")})
}

// Sighting is how something came or left: when, and whether that was seen.
type Sighting struct {
	Base
	Time *time.Time
	// Seen says whether it was seen coming (or leaving) at an edge of a view.
	Seen   *bool
	Edge   *string
	Stream *string
	Load   *Load
}

func readSighting(data any) (*Sighting, error) {
	r := open(data, "Sighting")
	return done(r, &Sighting{
		Base:   r.base(),
		Time:   r.time("time"),
		Seen:   r.flag("seen"),
		Edge:   r.text("edge"),
		Stream: r.text("stream"),
		Load:   one(r, "load", readLoad),
	})
}

// Stop is a stretch of standing still.
type Stop struct {
	Base
	Start     time.Time
	End       *time.Time
	DurationS *float64
	Zone      *string
}

func readStop(data any) (*Stop, error) {
	r := open(data, "Stop")
	start, end := r.needTime("start"), r.time("end")
	return done(r, &Stop{Base: r.base(), Start: start, End: end, DurationS: stayS(r, start, end), Zone: r.text("zone")})
}

// ZoneStay is a stretch inside a zone.
type ZoneStay struct {
	Base
	Zone      string
	Start     time.Time
	End       *time.Time
	DurationS *float64
	// Whole says whether the whole vehicle was inside.
	Whole *bool
}

func readZoneStay(data any) (*ZoneStay, error) {
	r := open(data, "ZoneStay")
	start, end := r.needTime("start"), r.time("end")
	return done(r, &ZoneStay{
		Base:      r.base(),
		Zone:      r.needText("zone"),
		Start:     start,
		End:       end,
		DurationS: stayS(r, start, end),
		Whole:     r.flag("whole"),
	})
}

// GateCrossing is a line that was crossed.
type GateCrossing struct {
	Base
	Time time.Time
	// Gate is the place's gate; nil is the line drawn in a camera's own picture.
	Gate *string
	// Direction is left_to_right or right_to_left.
	Direction *string
}

func readGateCrossing(data any) (*GateCrossing, error) {
	r := open(data, "GateCrossing")
	return done(r, &GateCrossing{
		Base:      r.base(),
		Time:      r.needTime("time"),
		Gate:      r.text("gate"),
		Direction: r.text("direction"),
	})
}

// CameraView is one camera's part in a visit.
type CameraView struct {
	Base
	Stream string
	Start  *time.Time
	End    *time.Time
	Tracks []string
	// Share is the share of the visit this camera saw, 0 to 1.
	Share *float64
}

func readCameraView(data any) (*CameraView, error) {
	r := open(data, "CameraView")
	return done(r, &CameraView{
		Base:   r.base(),
		Stream: r.needText("stream"),
		Start:  r.time("start"),
		End:    r.time("end"),
		Tracks: r.texts("tracks"),
		Share:  r.num("share"),
	})
}

// Doubt is something about a visit that is not sure, or a note about it.
type Doubt struct {
	Base
	Code string
	Text *string
}

func readDoubt(data any) (*Doubt, error) {
	r := open(data, "Doubt")
	return done(r, &Doubt{Base: r.base(), Code: r.needText("code"), Text: r.text("text")})
}

// Person is what a person wears and does: true is worn, false is not worn, nil is not known.
type Person struct {
	Base
	HiVis   *bool
	HardHat *bool
	Posture *string
}

func readPerson(data any) (*Person, error) {
	r := open(data, "Person")
	return done(r, &Person{
		Base:    r.base(),
		HiVis:   worn(r, "hi_vis"),
		HardHat: worn(r, "hard_hat"),
		Posture: r.text("posture"),
	})
}

// Visit is one vehicle's or person's stay at a place, from first to last seen.
type Visit struct {
	Base
	ID    string
	Place *string
	// Kind is vehicle or person.
	Kind *string
	// State is open, closed or merged (it turned out to be part of MergedInto).
	State       string
	MergedInto  *string
	Start       time.Time
	End         *time.Time
	DurationS   *float64
	Type        *string
	Label       *string
	TypeSure    *float64
	Description *string
	Colors      *Colors
	Trailers    *int64
	Arrived     *Sighting
	Left        *Sighting
	Load        *Load
	// LoadChange is what happened to the load here: loaded_here, unloaded_here, none, or nil (not known).
	LoadChange  *string
	Cargo       *Cargo
	Stops       []Stop
	Zones       []ZoneStay
	Gates       []GateCrossing
	Cameras     []CameraView
	PathM       *float64
	TopSpeedMPS *float64
	// Complete is closed, and nothing in doubt (notes do not count).
	Complete bool
	// Doubts are what is not sure about it. (one_camera, stitched, merged, pieces and camera_id_reused count as notes.)
	Doubts []Doubt
	// Notes are what else to know about it.
	Notes []Doubt
	// Person is of a person.
	Person *Person
	// Source is unit, or precomputed (imported from a day analysed earlier).
	Source  *string
	Model   *string
	Picture bool
	// Rev goes up with every change of the visit.
	Rev *int64
}

func readVisit(data any) (*Visit, error) {
	r := open(data, "Visit")
	start, end := r.needTime("start"), r.time("end")
	v := &Visit{
		Base:        r.base(),
		State:       r.needText("state"),
		ID:          r.needText("id"),
		Place:       r.text("place"),
		Kind:        r.text("kind"),
		MergedInto:  r.text("merged_into"),
		Start:       start,
		End:         end,
		DurationS:   stayS(r, start, end),
		Type:        r.text("type"),
		Label:       r.text("label"),
		TypeSure:    r.num("type_sure"),
		Description: r.text("description"),
		Colors:      one(r, "colors", readColors),
		Trailers:    r.whole("trailers"),
		Arrived:     one(r, "arrived", readSighting),
		Left:        one(r, "left", readSighting),
		Load:        one(r, "load", readLoad),
		LoadChange:  r.text("load_change"),
		Cargo:       one(r, "cargo", readCargo),
		Stops:       many(r, "stops", readStop),
		Zones:       many(r, "zones", readZoneStay),
		Gates:       many(r, "gates", readGateCrossing),
		Cameras:     many(r, "cameras", readCameraView),
		PathM:       r.num("path_m"),
		TopSpeedMPS: r.num("top_speed_mps"),
		Doubts:      many(r, "doubts", readDoubt),
		Notes:       many(r, "notes", readDoubt),
		Person:      one(r, "person", readPerson),
		Source:      r.text("source"),
		Model:       modelName(r),
		Picture:     r.on("picture"),
		Rev:         r.whole("rev"),
	}
	v.Complete = Or(r.flag("complete"), v.State == "closed" && len(realDoubts(v.Doubts)) == 0)
	return done(r, v)
}

// Describe is plain English: a line for the visit, then what happened in it. Zones and gates are called by their ids;
// DescribeWith calls them by their names.
func (v *Visit) Describe() string { return describeVisit(v, nil) }

// DescribeWith is Describe with the names of zones and gates.
func (v *Visit) DescribeWith(names *Names) string { return describeVisit(v, names) }

// Event is something that happened at a time.
type Event struct {
	Base
	Time time.Time
	// Kind is arrived, left, moving, stopped, reversing, entered, exited, crossed, load, type, cargo, stream_up,
	// stream_down, aligned or alignment_weak.
	Kind   string
	ID     *string
	Place  *string
	Visit  *string
	Object *string
	Zone   *string
	Gate   *string
	Stream *string
	// Text is the unit's own words.
	Text *string
	// Data is what belongs to the kind; the fields below are read from it.
	Data map[string]any
	// Seen is of arrived and left: whether it was seen coming (or leaving) at an edge of a view.
	Seen *bool
	// DurationS is of left the stay, of exited the time in the zone, of moving the stop that ended.
	DurationS *float64
	// Direction is of crossed.
	Direction *string
	// Type is of type.
	Type *string
	// Load is of load: the load that was made out.
	Load *Load
	// LoadChange is of load: loaded_here or unloaded_here.
	LoadChange *string
	// Cargo is of cargo.
	Cargo *Cargo
	// State is of aligned and alignment_weak: the alignment's state.
	State *string
	// Reason is of stream_up and stream_down: why, in words.
	Reason *string
	// Names is what zones and gates are called.
	Names *Names
}

func readEvent(data any, names *Names) (*Event, error) {
	r := open(data, "Event")
	kind, more := r.needText("kind"), r.sub("data")
	e := &Event{
		Base:       r.base(),
		Time:       r.needTime("time"),
		Kind:       kind,
		ID:         r.text("id"),
		Place:      r.text("place"),
		Visit:      r.text("visit"),
		Object:     r.text("object"),
		Zone:       r.text("zone"),
		Gate:       r.text("gate"),
		Stream:     r.text("stream"),
		Text:       r.text("text"),
		Data:       more.o,
		Seen:       more.flag("seen"),
		DurationS:  more.num("duration_s"),
		Direction:  more.text("direction"),
		Type:       more.text("type"),
		Load:       one(more, "load", readLoad),
		LoadChange: more.text("load_change"),
		Cargo:      one(more, "cargo", readCargo),
		State:      more.text("state"),
		Reason:     more.text("reason"),
		Names:      names,
	}
	if number := r.whole("id"); number != nil {
		e.ID = Ptr(strconv.FormatInt(*number, 10))
	}
	if kind == "moving" {
		e.DurationS = more.num("stopped_s")
	}
	return done(r, e)
}

// Describe is one line of plain English.
func (e *Event) Describe() string { return describeEvent(e) }

// Point is where a visit's object was at a time.
type Point struct {
	Base
	Time       time.Time
	X          *float64
	Y          *float64
	HeadingDeg *float64
	SpeedMPS   *float64
	Cameras    []string
	// Mode is observed, or held (nobody saw it in that moment).
	Mode *string
}

func readPoint(data any) (*Point, error) {
	r := open(data, "Point")
	return done(r, &Point{
		Base:       r.base(),
		Time:       r.needTime("time"),
		X:          r.num("x"),
		Y:          r.num("y"),
		HeadingDeg: r.num("heading_deg"),
		SpeedMPS:   r.num("speed_mps"),
		Cameras:    r.texts("cameras"),
		Mode:       r.text("mode"),
	})
}

// Path is the way a visit's object took.
type Path struct {
	Base
	Visit  string
	Units  *string
	Points []Point
}

func readPath(data any) (*Path, error) {
	r := open(data, "Path")
	return done(r, &Path{
		Base:   r.base(),
		Visit:  r.needText("visit"),
		Units:  r.text("units"),
		Points: many(r, "points", readPoint),
	})
}

// ---- alignment ------------------------------------------------------------------------------------------------------

// Disagreement is how far apart two cameras place the same objects: the middle value before and after the correction,
// and the distance nine in ten stay under.
type Disagreement struct {
	Base
	Before *float64
	After  *float64
	P90    *float64
}

func readDisagreement(data any) (*Disagreement, error) {
	r := open(data, "Disagreement")
	return done(r, &Disagreement{Base: r.base(), Before: r.num("before"), After: r.num("after"), P90: r.num("p90")})
}

// AlignmentStream is how one stream is tied to the place.
type AlignmentStream struct {
	Base
	Stream string
	// Role is reference or member.
	Role  *string
	State *string
	// Method is calibrated, learned, or nil.
	Method       *string
	Reason       *string
	ClockOffsetS *float64
	// ClockState is fixed, measured or not_identifiable.
	ClockState  *string
	RangeScale  *float64
	ShiftM      *[2]float64
	RotationDeg *float64
	// Disagreement is the API's disagreement_m.
	Disagreement  *Disagreement
	SharedObjects *int64
	SharedS       *float64
}

func readAlignmentStream(data any) (*AlignmentStream, error) {
	r := open(data, "AlignmentStream")
	return done(r, &AlignmentStream{
		Base:          r.base(),
		Stream:        r.needText("stream"),
		Role:          r.text("role"),
		State:         r.text("state"),
		Method:        r.text("method"),
		Reason:        r.text("reason"),
		ClockOffsetS:  r.num("clock_offset_s"),
		ClockState:    r.text("clock_state"),
		RangeScale:    r.num("range_scale"),
		ShiftM:        two(r.nums("shift_m", 2)),
		RotationDeg:   r.num("rotation_deg"),
		Disagreement:  one(r, "disagreement_m", readDisagreement),
		SharedObjects: r.whole("shared_objects"),
		SharedS:       r.num("shared_s"),
	})
}

// AlignmentPair is how well two streams agree.
type AlignmentPair struct {
	Base
	A             string
	B             string
	SharedObjects *int64
	SharedS       *float64
	MedianM       *float64
	P90M          *float64
	State         *string
}

func readAlignmentPair(data any) (*AlignmentPair, error) {
	r := open(data, "AlignmentPair")
	return done(r, &AlignmentPair{
		Base:          r.base(),
		A:             r.needText("a"),
		B:             r.needText("b"),
		SharedObjects: r.whole("shared_objects"),
		SharedS:       r.num("shared_s"),
		MedianM:       r.num("median_m"),
		P90M:          r.num("p90_m"),
		State:         r.text("state"),
	})
}

// Alignment is how a place's streams are tied together in time and space. The unit does this, never the SDK.
type Alignment struct {
	Base
	Place string
	// State is single, learning, aligned, weak, failed or off.
	State     string
	Reference *string
	Units     *string
	Updated   *time.Time
	Text      *string
	Streams   []AlignmentStream
	Pairs     []AlignmentPair
}

func readAlignment(data any) (*Alignment, error) {
	r := open(data, "Alignment")
	return done(r, &Alignment{
		Base:      r.base(),
		Place:     r.needText("place"),
		State:     r.needText("state"),
		Reference: r.text("reference"),
		Units:     r.text("units"),
		Updated:   r.time("updated"),
		Text:      r.text("text"),
		Streams:   many(r, "streams", readAlignmentStream),
		Pairs:     many(r, "pairs", readAlignmentPair),
	})
}

// Describe is plain English: a line for the place and one for every camera tied to its reference.
func (a *Alignment) Describe() string { return describeAlignment(a) }

// ---- frames ---------------------------------------------------------------------------------------------------------

// FrameObject is one object as one stream sees it in one frame.
type FrameObject struct {
	Base
	ID string
	// Object is the id of the place's object it belongs to.
	Object *string
	Kind   *string
	Type   *string
	Label  *string
	// Box is left, top, right and bottom, as shares of the picture (0 to 1).
	Box        *[4]float64
	Mode       *string
	Score      *float64
	X          *float64
	Y          *float64
	HeadingDeg *float64
	SizeM      *[3]float64
	Action     *string
	// Load is what the model itself says about the load (not the Load of a visit), as it was sent; nil when nothing.
	Load map[string]any
}

func readFrameObject(data any) (*FrameObject, error) {
	r := open(data, "FrameObject")
	position := r.sub("position")
	return done(r, &FrameObject{
		Base:       r.base(),
		ID:         r.needText("id"),
		Object:     r.text("object"),
		Kind:       r.text("kind"),
		Type:       r.text("type"),
		Label:      r.text("label"),
		Box:        four(r.nums("box", 4)),
		Mode:       r.text("mode"),
		Score:      r.num("score"),
		X:          position.num("x"),
		Y:          position.num("y"),
		HeadingDeg: r.num("heading_deg"),
		SizeM:      three(r.nums("size_m", 3)),
		Action:     r.text("action"),
		Load:       r.obj("load"),
	})
}

// Position is where it is; ok is false when that is not known.
func (o *FrameObject) Position() (x, y float64, ok bool) { return pair(o.X, o.Y) }

// Frame is one interpreted picture of one stream.
type Frame struct {
	Base
	Stream string
	// G is the frame's number.
	G int64
	// Run is the stream's unbroken stretch it belongs to (0 when the unit does not say).
	Run  int64
	Time time.Time
	// T is how many seconds after the stream's start it was.
	T       *float64
	Objects []FrameObject
	// Packet is the model's raw packet (the API's raw), when it was asked for; nil when not.
	Packet map[string]any
}

func readFrame(data any) (*Frame, error) {
	r := open(data, "Frame")
	return done(r, &Frame{
		Base:    r.base(),
		Stream:  r.needText("stream"),
		G:       r.needWhole("g"),
		Run:     Or(r.whole("run"), 0),
		Time:    r.needTime("time"),
		T:       r.num("t"),
		Objects: many(r, "objects", readFrameObject),
		Packet:  r.obj("raw"),
	})
}

// ---- counts ---------------------------------------------------------------------------------------------------------

// CountBucket is what came and left in a stretch of time.
type CountBucket struct {
	Base
	Start    *time.Time
	End      *time.Time
	Arrived  int64
	Left     int64
	ByType   map[string]int64
	ByLoad   map[string]int64
	LongestS *float64
	MeanS    *float64
}

func readCountBucket(data any) (*CountBucket, error) {
	r := open(data, "CountBucket")
	return done(r, &CountBucket{
		Base:     r.base(),
		Start:    r.time("start"),
		End:      r.time("end"),
		Arrived:  Or(r.whole("arrived"), 0),
		Left:     Or(r.whole("left"), 0),
		ByType:   wholes(r.obj("by_type")),
		ByLoad:   wholes(r.obj("by_load")),
		LongestS: r.num("longest_s"),
		MeanS:    r.num("mean_s"),
	})
}

// Counts are how many came and left, in all and by the hour or day.
type Counts struct {
	Base
	Place   *string
	Kind    *string
	Start   *time.Time
	End     *time.Time
	Bucket  *string
	Buckets []CountBucket
	Total   CountBucket
}

func readCounts(data any) (*Counts, error) {
	r := open(data, "Counts")
	total, _ := readCountBucket(copyMap(r.obj("total")))
	return done(r, &Counts{
		Base:    r.base(),
		Place:   r.text("place"),
		Kind:    r.text("kind"),
		Start:   r.time("from"),
		End:     r.time("to"),
		Bucket:  r.text("bucket"),
		Buckets: many(r, "buckets", readCountBucket),
		Total:   *total,
	})
}

// Describe is plain English: a line with the totals, the types and loads, and a line for every busy bucket.
func (c *Counts) Describe() string { return describeCounts(c) }

// ---- the unit itself ------------------------------------------------------------------------------------------------

// Root is what the unit is.
type Root struct {
	Base
	API      *string
	Version  *string
	UnitID   *string
	UnitName *string
	// Boot changes whenever the unit starts.
	Boot   *string
	Time   *time.Time
	Model  *ModelInfo
	Links  map[string]any
	Limits map[string]any
}

func readRoot(data any) (*Root, error) {
	r := open(data, "Root")
	unit := r.sub("unit")
	return done(r, &Root{
		Base:     r.base(),
		API:      r.text("api"),
		Version:  r.text("version"),
		UnitID:   unit.text("id"),
		UnitName: unit.text("name"),
		Boot:     r.text("boot"),
		Time:     r.time("time"),
		Model:    one(r, "model", readModelInfo),
		Links:    r.obj("links"),
		Limits:   r.obj("limits"),
	})
}

// Describe is one line of plain English.
func (r *Root) Describe() string { return describeRoot(r) }

// Health says whether the unit works. The rest of what it says about itself is in Raw.
type Health struct {
	Base
	// Status is ok, starting, or what is wrong, in a word.
	Status  *string
	Boot    *string
	Time    *time.Time
	UptimeS *float64
}

func readHealth(data any) (*Health, error) {
	r := open(data, "Health")
	return done(r, &Health{
		Base:    r.base(),
		Status:  r.text("status"),
		Boot:    r.text("boot"),
		Time:    r.time("time"),
		UptimeS: r.num("uptime_s"),
	})
}

// ---- pages ----------------------------------------------------------------------------------------------------------

// Page is one page of a list.
type Page[T any] struct {
	Base
	Items []*T
	// Next is the cursor of the next page; nil on the last one.
	Next  *string
	Start *time.Time
	End   *time.Time
}

func readPage[T any](data any, read func(any) (*T, error)) (*Page[T], error) {
	r := open(data, "Page")
	if _, ok := r.o["items"].([]any); !ok && r.err == nil {
		r.err = decodeError("Page: no list 'items'")
	}
	p := &Page[T]{Base: r.base(), Next: r.text("next"), Start: r.time("from"), End: r.time("to")}
	for _, item := range r.items("items") {
		if v, err := read(item); err == nil {
			p.Items = append(p.Items, v)
		}
	}
	return done(r, p)
}

// ---- helpers --------------------------------------------------------------------------------------------------------

// Ptr makes a pointer to a value, for options that can be left out: Limit: Ptr(20).
func Ptr[T any](v T) *T { return &v }

// Or is the value, or another one when there is none: Or(visit.Type, "not known").
func Or[T any](value *T, other T) T {
	if value == nil {
		return other
	}
	return *value
}

func two(x []float64) *[2]float64 {
	if x == nil {
		return nil
	}
	return (*[2]float64)(x)
}

func three(x []float64) *[3]float64 {
	if x == nil {
		return nil
	}
	return (*[3]float64)(x)
}

func four(x []float64) *[4]float64 {
	if x == nil {
		return nil
	}
	return (*[4]float64)(x)
}

// points are the [x, y] pairs of an array (anything else in it is left out).
func points(r *reader, key string) [][2]float64 {
	var out [][2]float64
	for _, item := range r.items(key) {
		if p := two(readNums(item, 2)); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

func pair(x, y *float64) (float64, float64, bool) {
	if x == nil || y == nil {
		return 0, 0, false
	}
	return *x, *y, true
}

// stayS is duration_s, else the time from start to end; never below 0.
func stayS(r *reader, start time.Time, end *time.Time) *float64 {
	sent := r.num("duration_s")
	if sent == nil && end != nil {
		sent = Ptr(secondsBetween(start, *end))
	}
	if sent == nil {
		return nil
	}
	return Ptr(max(0, *sent))
}

// modelName is the model's name: a string, or an object's name.
func modelName(r *reader) *string {
	if info := one(r, "model", readModelInfo); info != nil {
		return info.Name
	}
	return r.text("model")
}

// worn is worn or not: a flag, or a likelihood (0.5 and more is worn).
func worn(r *reader, key string) *bool {
	if sure := r.num(key); sure != nil {
		return Ptr(*sure >= 0.5)
	}
	return r.flag(key)
}

// wholes are the whole numbers of an object.
func wholes(o map[string]any) map[string]int64 {
	out := map[string]int64{}
	for k, v := range o {
		if n := readInt(v); n != nil {
			out[k] = *n
		}
	}
	return out
}

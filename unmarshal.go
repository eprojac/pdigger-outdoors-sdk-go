package pdiggeroutdoors

// UnmarshalJSON reads the model from JSON.
func (m *ModelInfo) UnmarshalJSON(b []byte) error { return unmarshal(b, m, readModelInfo) }

// UnmarshalJSON reads the model from JSON.
func (c *Clock) UnmarshalJSON(b []byte) error { return unmarshal(b, c, readClock) }

// UnmarshalJSON reads the model from JSON.
func (a *AlignmentBrief) UnmarshalJSON(b []byte) error { return unmarshal(b, a, readAlignmentBrief) }

// UnmarshalJSON reads the model from JSON.
func (l *Load) UnmarshalJSON(b []byte) error { return unmarshal(b, l, readLoad) }

// UnmarshalJSON reads the model from JSON.
func (l *TrailerLoad) UnmarshalJSON(b []byte) error { return unmarshal(b, l, readTrailerLoad) }

// UnmarshalJSON reads the model from JSON.
func (c *Cargo) UnmarshalJSON(b []byte) error { return unmarshal(b, c, readCargo) }

// UnmarshalJSON reads the model from JSON.
func (s *Stream) UnmarshalJSON(b []byte) error { return unmarshal(b, s, readStream) }

// UnmarshalJSON reads the model from JSON.
func (z *Zone) UnmarshalJSON(b []byte) error { return unmarshal(b, z, readZone) }

// UnmarshalJSON reads the model from JSON.
func (g *Gate) UnmarshalJSON(b []byte) error { return unmarshal(b, g, readGate) }

// UnmarshalJSON reads the model from JSON.
func (c *PlaceCamera) UnmarshalJSON(b []byte) error { return unmarshal(b, c, readPlaceCamera) }

// UnmarshalJSON reads the model from JSON.
func (p *Place) UnmarshalJSON(b []byte) error { return unmarshal(b, p, readPlace) }

// UnmarshalJSON reads the model from JSON.
func (o *YardObject) UnmarshalJSON(b []byte) error { return unmarshal(b, o, readYardObject) }

// UnmarshalJSON reads the model from JSON. It has no names then.
func (n *Now) UnmarshalJSON(b []byte) error {
	return unmarshal(b, n, func(data any) (*Now, error) { return readNow(data, nil) })
}

// UnmarshalJSON reads the model from JSON.
func (c *Colors) UnmarshalJSON(b []byte) error { return unmarshal(b, c, readColors) }

// UnmarshalJSON reads the model from JSON.
func (s *Sighting) UnmarshalJSON(b []byte) error { return unmarshal(b, s, readSighting) }

// UnmarshalJSON reads the model from JSON.
func (s *Stop) UnmarshalJSON(b []byte) error { return unmarshal(b, s, readStop) }

// UnmarshalJSON reads the model from JSON.
func (z *ZoneStay) UnmarshalJSON(b []byte) error { return unmarshal(b, z, readZoneStay) }

// UnmarshalJSON reads the model from JSON.
func (g *GateCrossing) UnmarshalJSON(b []byte) error { return unmarshal(b, g, readGateCrossing) }

// UnmarshalJSON reads the model from JSON.
func (c *CameraView) UnmarshalJSON(b []byte) error { return unmarshal(b, c, readCameraView) }

// UnmarshalJSON reads the model from JSON.
func (d *Doubt) UnmarshalJSON(b []byte) error { return unmarshal(b, d, readDoubt) }

// UnmarshalJSON reads the model from JSON.
func (p *Person) UnmarshalJSON(b []byte) error { return unmarshal(b, p, readPerson) }

// UnmarshalJSON reads the model from JSON.
func (v *Visit) UnmarshalJSON(b []byte) error { return unmarshal(b, v, readVisit) }

// UnmarshalJSON reads the model from JSON. It has no names then.
func (e *Event) UnmarshalJSON(b []byte) error {
	return unmarshal(b, e, func(data any) (*Event, error) { return readEvent(data, nil) })
}

// UnmarshalJSON reads the model from JSON.
func (p *Point) UnmarshalJSON(b []byte) error { return unmarshal(b, p, readPoint) }

// UnmarshalJSON reads the model from JSON.
func (p *Path) UnmarshalJSON(b []byte) error { return unmarshal(b, p, readPath) }

// UnmarshalJSON reads the model from JSON.
func (d *Disagreement) UnmarshalJSON(b []byte) error { return unmarshal(b, d, readDisagreement) }

// UnmarshalJSON reads the model from JSON.
func (s *AlignmentStream) UnmarshalJSON(b []byte) error { return unmarshal(b, s, readAlignmentStream) }

// UnmarshalJSON reads the model from JSON.
func (p *AlignmentPair) UnmarshalJSON(b []byte) error { return unmarshal(b, p, readAlignmentPair) }

// UnmarshalJSON reads the model from JSON.
func (a *Alignment) UnmarshalJSON(b []byte) error { return unmarshal(b, a, readAlignment) }

// UnmarshalJSON reads the model from JSON.
func (o *FrameObject) UnmarshalJSON(b []byte) error { return unmarshal(b, o, readFrameObject) }

// UnmarshalJSON reads the model from JSON.
func (f *Frame) UnmarshalJSON(b []byte) error { return unmarshal(b, f, readFrame) }

// UnmarshalJSON reads the model from JSON.
func (b *CountBucket) UnmarshalJSON(text []byte) error { return unmarshal(text, b, readCountBucket) }

// UnmarshalJSON reads the model from JSON.
func (c *Counts) UnmarshalJSON(b []byte) error { return unmarshal(b, c, readCounts) }

// UnmarshalJSON reads the model from JSON.
func (r *Root) UnmarshalJSON(b []byte) error { return unmarshal(b, r, readRoot) }

// UnmarshalJSON reads the model from JSON.
func (h *Health) UnmarshalJSON(b []byte) error { return unmarshal(b, h, readHealth) }

// UnmarshalJSON reads the header from JSON.
func (h *RecordingHeader) UnmarshalJSON(b []byte) error { return unmarshal(b, h, readHeader) }

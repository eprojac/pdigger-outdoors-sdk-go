package pdiggeroutdoors

import (
	"strings"
	"unicode/utf8"
)

// maxLine is the longest line, and the most data of one event, a stream may send, in characters. More is a decode error
// that ends the connection.
const maxLine = 64 << 20

// sseEvent is one event of an event stream.
type sseEvent struct {
	// name is its type ("message" when it named none).
	name string
	// data are its data lines joined with line feeds.
	data string
	// id is the one this very event carried, nil when it carried none (the standard would keep the last one).
	id *string
}

// sseParser reads an event stream by the rules of the HTML standard: fields event, data, id and retry; lines that begin
// with a colon are comments; lines end with CRLF, LF or CR (also when a CRLF is cut in two); a byte order mark at the
// very start is ignored; an event that is not ended by a blank line is dropped.
type sseParser struct {
	// comments is how many comment lines came (the unit's sign of life).
	comments int

	limit    int
	pending  []byte // the first bytes of a character that is not complete
	started  bool
	skipLF   bool
	rest     strings.Builder // of a line that is not complete
	event    string
	id       *string
	data     []string
	dataSize int
}

func newSSE() *sseParser { return &sseParser{limit: maxLine} }

// feed reads a piece; it gives the events the piece completes.
func (p *sseParser) feed(piece []byte) ([]sseEvent, error) {
	bytes := append(p.pending, piece...)
	text, rest := decodePart(bytes)
	p.pending = append([]byte(nil), bytes[len(bytes)-rest:]...)
	if !p.started && text != "" {
		p.started = true
		text = strings.TrimPrefix(text, "\ufeff")
	}
	if p.skipLF && text != "" {
		p.skipLF = false
		text = strings.TrimPrefix(text, "\n")
	}
	var out []sseEvent
	for text != "" {
		at := strings.IndexAny(text, "\r\n")
		if at < 0 {
			p.rest.WriteString(text)
			return out, p.check(p.rest.String(), 0, "a line")
		}
		p.rest.WriteString(text[:at])
		line := p.rest.String()
		p.rest.Reset()
		if err := p.check(line, 0, "a line"); err != nil {
			return nil, err
		}
		if text[at] == '\r' && at+1 == len(text) {
			p.skipLF = true // this may be the first half of a CRLF that the next piece completes
		} else if text[at] == '\r' && text[at+1] == '\n' {
			at++
		}
		text = text[at+1:]
		event, err := p.line(line)
		if err != nil {
			return nil, err
		}
		if event != nil {
			out = append(out, *event)
		}
	}
	return out, nil
}

// check refuses a text that is, with so many characters more, too long.
func (p *sseParser) check(text string, more int, what string) error {
	if len(text)+more <= p.limit || utf8.RuneCountInString(text)+more <= p.limit {
		return nil
	}
	return decodeError("%s of the stream is longer than %d characters", what, p.limit)
}

// line reads a line; it gives the event that the line ends.
func (p *sseParser) line(line string) (*sseEvent, error) {
	if line == "" {
		var done *sseEvent
		if len(p.data) > 0 {
			name := p.event
			if name == "" {
				name = "message"
			}
			done = &sseEvent{name: name, data: strings.Join(p.data, "\n"), id: p.id}
		}
		p.event, p.id, p.data, p.dataSize = "", nil, nil, 0
		return done, nil
	}
	name, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	switch name {
	case "":
		p.comments++
	case "event":
		p.event = value
	case "data":
		p.dataSize += utf8.RuneCountInString(value) + min(1, len(p.data)) // and the line feed before it
		if err := p.check("", p.dataSize, "an event"); err != nil {
			return nil, err
		}
		p.data = append(p.data, value)
	case "id":
		if !strings.Contains(value, "\x00") {
			p.id = &value
		}
	}
	return nil, nil
}

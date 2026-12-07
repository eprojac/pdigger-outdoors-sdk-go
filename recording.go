package pdiggeroutdoors

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/defaults"
)

// Schema is the format of recordings this SDK reads and writes: a header line, then a line for every message, as NDJSON,
// plain or gzip. The unit's own export has it, and so has what Save and Record write.
const Schema = "om3-record-1"

const recordingTimeout = 30 * time.Second

// RecordingHeader is the first line of a recording.
type RecordingHeader struct {
	Base
	Schema   string
	UnitID   *string
	UnitName *string
	Boot     *string
	// Time is when it was made.
	Time *time.Time
	// Place is the one place it is of; nil for all of the unit's.
	Place *string
	// Start and End are the stretch of time that was asked for (the header's from and to).
	Start   *time.Time
	End     *time.Time
	Kinds   []string
	Places  []*Place
	Streams []*Stream
	// Alignments say how the places' cameras fitted together when it was made.
	Alignments []*Alignment
	// RecordedFrom says in words how it was made.
	RecordedFrom *string
	Notes        *string
}

func readHeader(data any) (*RecordingHeader, error) {
	r := open(data, "header")
	unit := r.sub("unit")
	return done(r, &RecordingHeader{
		Base:         r.base(),
		Schema:       r.needText("schema"),
		UnitID:       unit.text("id"),
		UnitName:     unit.text("name"),
		Boot:         r.text("boot"),
		Time:         r.time("time"),
		Place:        r.text("place"),
		Start:        r.time("from"),
		End:          r.time("to"),
		Kinds:        r.texts("kinds"),
		Places:       pointers(many(r, "places", readPlace)),
		Streams:      pointers(many(r, "streams", readStream)),
		Alignments:   pointers(many(r, "alignments", readAlignment)),
		RecordedFrom: r.text("recorded_from"),
		Notes:        r.text("notes"),
	})
}

func pointers[T any](items []T) []*T {
	out := make([]*T, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out
}

// Names is what its zones and gates are called.
func (h *RecordingHeader) Names() *Names {
	if h == nil {
		return nil
	}
	return NamesOf(h.Places, h.Streams)
}

// Recording is a recording as read.
type Recording struct {
	// Header is its first line; nil when it has none.
	Header *RecordingHeader
	// Messages are in the order of the log.
	Messages []Message
	// Skipped is how many lines were no message.
	Skipped int
}

// OpenOptions say how a recording is fetched from an address. Nil is no options.
type OpenOptions struct {
	// Transport sends the request.
	Transport http.RoundTripper
}

// ReadRecording reads a whole recording from a file, or from an address (http:// or https://, in any case), plain or
// gzip. What is no recording is a decode error. An address is checked before it is asked, and so is that of a redirect.
func ReadRecording(ctx context.Context, source string, o *OpenOptions) (*Recording, error) {
	if isAddress(source) {
		return fetchRecording(ctx, source, o)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return decodeRecording(source, &stoppable{ctx, f})
}

// stoppable reads until its context ends.
type stoppable struct {
	ctx context.Context
	r   io.Reader
}

func (s *stoppable) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.r.Read(p)
}

// DecodeRecording reads a whole recording, plain or gzip.
func DecodeRecording(r io.Reader) (*Recording, error) { return decodeRecording("recording", r) }

// isAddress says whether a recording's source is an address: it begins with http:// or https://, in any case.
func isAddress(source string) bool {
	for _, scheme := range []string{"http://", "https://"} {
		if len(source) >= len(scheme) && strings.EqualFold(source[:len(scheme)], scheme) {
			return true
		}
	}
	return false
}

// hostAndPort is what an address of a recording has between :// and the first /, ? or #: a host (ASCII letters,
// digits, -, ., _ and ~, or an IPv6 address in brackets), maybe with : and a port.
var hostAndPort = regexp.MustCompile(`^(?:[A-Za-z0-9._~-]+|\[[0-9A-Fa-f:.]+\])(?::([0-9]{0,5}))?$`)

// addressFault is what is wrong with an address of a recording, "" when nothing is. It is checked as text, before
// anything is asked: parsers of addresses differ on what they take.
func addressFault(source string) string {
	_, rest, _ := strings.Cut(source, "://")
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	found := hostAndPort.FindStringSubmatch(rest)
	switch {
	case isAddress(source) && strings.Contains(rest, "@"):
		return "no user or password in a recording's address"
	case !isAddress(source), found == nil, !validPort(found[1]), strings.ContainsFunc(source, notInAddress):
		return "not an address: " + quoted(withoutSecrets(source))
	}
	return ""
}

// notInAddress is what no address of a recording holds: a blank, a control character or a backslash.
func notInAddress(r rune) bool { return r <= ' ' || r == '\\' || r == 0x7f }

// redirected lets a redirect be followed at most ten times, and only to an address that passes the checks of the first.
func redirected(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if fault := addressFault(req.URL.String()); fault != "" {
		return errors.New("redirected: " + fault)
	}
	return nil
}

func fetchRecording(ctx context.Context, source string, o *OpenOptions) (*Recording, error) {
	if fault := addressFault(source); fault != "" {
		return nil, badParam("url", "%s", fault)
	}
	transport := defaults.Now().Transport
	if o != nil && o.Transport != nil {
		transport = o.Transport
	}
	if transport == nil {
		own := newTransport()
		defer own.CloseIdleConnections()
		transport = own
	}
	what := withoutSecrets(source)
	req, err := http.NewRequest(http.MethodGet, source, nil)
	if err != nil {
		return nil, badParam("url", "not an address: %s", quoted(what))
	}
	req.Header.Set("User-Agent", UserAgent)
	x := begin(ctx, context.Background(), what, recordingTimeout)
	defer x.end()
	client := &http.Client{Transport: transport, CheckRedirect: redirected}
	err = x.send(req, func(req *http.Request) (*http.Response, error) {
		resp, err := client.Do(req)
		var asked *url.Error
		if errors.As(err, &asked) {
			err = asked.Err
		}
		return resp, err
	})
	if err != nil {
		return nil, err
	}
	if x.resp.StatusCode >= 400 {
		content, err := io.ReadAll(io.LimitReader(x, maxErrorBody))
		if stopped := ctx.Err(); stopped != nil {
			return nil, x.why(stopped)
		}
		if err != nil {
			if AsError(err) == nil { // a transport supplied by a test can end its script
				return nil, err
			}
			content = nil
		}
		return nil, replyError(x.resp.StatusCode, content, x.resp.Header)
	}
	return decodeRecording(what, x)
}

// keeper keeps the first error of a reader (io.EOF is none).
type keeper struct {
	r   io.Reader
	err error
}

func (k *keeper) Read(p []byte) (int, error) {
	n, err := k.r.Read(p)
	if k.err == nil && err != io.EOF {
		k.err = err
	}
	return n, err
}

// unzipped gives what is in gzip data (several members too); any other data as it is.
func unzipped(r io.Reader) (io.Reader, error) {
	plain := bufio.NewReaderSize(r, 1<<16)
	if head, _ := plain.Peek(2); !bytes.Equal(head, []byte{0x1f, 0x8b}) {
		return plain, nil
	}
	z, err := gzip.NewReader(plain)
	if err != nil {
		return nil, err
	}
	z.Multistream(false)
	return &members{plain, z}, nil
}

// members reads gzip members one after the other, empty ones too. What follows a member must be another: bytes that say
// they are none are bad data (gzip.ErrHeader), bytes that end inside its head are cut off (io.ErrUnexpectedEOF).
type members struct {
	plain *bufio.Reader
	z     *gzip.Reader
}

func (m *members) Read(p []byte) (int, error) {
	for {
		n, err := m.z.Read(p)
		if err != io.EOF {
			return n, err
		}
		head, err := m.plain.Peek(4)
		switch {
		case len(head) == 0: // the end (io.EOF), or what failed when the next member was looked for
			return n, err
		case !mayBeGzip(head):
			return n, gzip.ErrHeader
		}
		if err := m.z.Reset(m.plain); err != nil {
			return n, err
		}
		m.z.Multistream(false)
		if n > 0 {
			return n, nil
		}
	}
}

// mayBeGzip says whether bytes may begin a gzip member, as far as they go: its two first bytes, its method (deflate),
// and no flags that gzip does not know.
func mayBeGzip(head []byte) bool {
	for i, want := range []byte{0x1f, 0x8b, 8} {
		if i < len(head) && head[i] != want {
			return false
		}
	}
	return len(head) < 4 || head[3]&0xe0 == 0
}

func decodeRecording(what string, r io.Reader) (*Recording, error) {
	source := &keeper{r: r}
	out, err := readLines(what, source)
	switch {
	case source.err != nil: // what the data came from failed: that is the error, whatever was made of what came
		return nil, source.err
	case err == nil, AsError(err) != nil:
		return out, err
	case errors.Is(err, io.ErrUnexpectedEOF):
		return nil, decodeError("%s: the gzip data ends early (the file is cut off)", what)
	}
	return nil, decodeError("%s: bad gzip data", what)
}

// readLines reads the lines of a recording.
func readLines(what string, r io.Reader) (*Recording, error) {
	text, err := unzipped(r)
	if err != nil {
		return nil, err
	}
	out := &Recording{}
	var names *Names
	lines := bufio.NewReaderSize(text, 1<<16)
	for first, ended := true, false; !ended; {
		b, err := lines.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, err
		}
		ended = err == io.EOF
		line := strings.Trim(decodeUTF8(b), " \t\r\n\ufeff")
		if line == "" {
			continue
		}
		data, _ := parseJSON(line)
		o, _ := data.(map[string]any)
		schema, has := o["schema"]
		if first && has {
			if schema != Schema {
				return nil, decodeError("%s: not an %s recording (its schema is %s)", what, Schema, shown(schema))
			}
			out.Header, _ = readHeader(o)
			names = out.Header.Names()
		} else if m := lineMessage(o, names); m != nil {
			out.Messages = append(out.Messages, m)
		} else {
			out.Skipped++
		}
		first = false
	}
	if out.Header == nil && len(out.Messages) == 0 {
		return nil, decodeError("%s: not an %s recording (nothing in it is a message)", what, Schema)
	}
	return out, nil
}

// shown is a JSON value in a few words: a text as JSON, null, true and false as they are, anything else by what it is.
func shown(v any) string {
	switch v := v.(type) {
	case string:
		return jsonText(v)
	case bool, nil:
		said, _ := writeJSON(v)
		return string(said)
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return "a number"
}

// jsonText is a text as JSON writes it in the other languages: only ", \ and the control characters are escaped (\b,
// \f, \n, \r and \t by their letters).
func jsonText(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// lineMessage is the message of a decoded line; nil when the line is none.
func lineMessage(o map[string]any, names *Names) Message {
	kind, ok := o["kind"].(string)
	if !ok {
		return nil
	}
	r := &reader{o: o}
	m, _ := readMessage(kind, o["data"], r.whole("id"), r.time("time"), names)
	return m
}

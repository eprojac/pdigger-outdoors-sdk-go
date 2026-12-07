package pdiggeroutdoors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryLineThatCannotBeWrittenEndsASave lets the first, the second, ... line fail.
func TestEveryLineThatCannotBeWrittenEndsASave(t *testing.T) {
	export := text(map[string]any{"schema": Schema}) + "\n" +
		text(map[string]any{"id": 1, "kind": "visit", "data": map[string]any{"visit": aVisit("v1", nil)}}) + "\n"
	stopped := map[string]any{"id": "e1", "time": t0, "kind": "stopped"}
	replies := map[string]string{
		"/api/v3/export":                       export,
		"/api/v3/places":                       `{"items": [{"id": "weighbridge"}]}`,
		"/api/v3/streams":                      `{"items": []}`,
		"/api/v3/places/weighbridge/alignment": `{"place": "weighbridge", "state": "single"}`,
		"/api/v3/visits":                       text(map[string]any{"items": []any{aVisit("v1", nil), aVisit("v2", nil)}}),
		"/api/v3/events":                       text(map[string]any{"items": []any{stopped}}),
	}
	y, err := NewYard("http://x", &Options{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		body, ok := replies[r.URL.Path]
		is(t, r.URL.Path, ok, true)
		if r.URL.Query().Get("state") != "" {
			body = `{"items": []}`
		}
		return answered(200, http.Header{}, []byte(body)), nil
	})})
	is(t, "error", err, nil)
	full := errors.New("no space left")
	save := func(room int) (written int, err error) {
		err = y.l.save(context.Background(), saveAsk{kinds: savedKinds}, func(map[string]any) error {
			if written == room {
				return full
			}
			written++
			return nil
		})
		return written, err
	}
	all, err := save(99)
	is(t, "error", err, nil)
	is(t, "lines", all, 4) // the header, a line of the export, a visit and an event that it lacks
	for room := range all {
		written, err := save(room)
		is(t, "written", written, room)
		is(t, "error", err, full)
	}
}

func TestTheEndOfAFileThatCannotBeWritten(t *testing.T) {
	for _, direct := range []bool{false, true} {
		for _, name := range []string{"x.ndjson", "x.ndjson.gz"} {
			folder := t.TempDir()
			w, err := newWriter(filepath.Join(folder, name), direct)
			is(t, "error", err, nil)
			is(t, "error", w.write(map[string]any{"kind": "visit"}), nil)
			w.file.Close()
			saved, err := w.finish()
			is(t, "error", errors.Is(err, os.ErrClosed) && saved == nil, true)
			entries, _ := os.ReadDir(folder)
			is(t, "files", len(entries), map[bool]int{false: 0, true: 1}[direct])
		}
	}
}

func TestAWriterThatIsStoppedLeavesNothingBehind(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "x.ndjson.gz")
	w, err := newWriter(path, false)
	is(t, "error", err, nil)
	is(t, "error", w.write(map[string]any{"kind": "visit"}), nil)
	is(t, "error", w.flush(), nil)
	entries, _ := os.ReadDir(folder)
	is(t, "file", entries[0].Name(), "x.ndjson.gz.part")
	w.abort()
	entries, _ = os.ReadDir(folder)
	is(t, "files", len(entries), 0)
	w, err = newWriter(path, true)
	is(t, "error", err, nil)
	w.abort()
	entries, _ = os.ReadDir(folder)
	is(t, "file", entries[0].Name(), "x.ndjson.gz")
}

func TestWhatIsFlushedCanBeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.ndjson.gz")
	w, err := newWriter(path, true)
	is(t, "error", err, nil)
	is(t, "error", w.write(map[string]any{"kind": "odd", "data": map[string]any{}}), nil)
	is(t, "error", w.flush(), nil)
	f, err := os.Open(path)
	is(t, "error", err, nil)
	defer f.Close()
	zipped, err := unzipped(f)
	is(t, "error", err, nil)
	line := make([]byte, 100)
	n, _ := zipped.Read(line)
	is(t, "line", string(line[:n]), `{"kind":"odd","data":{}}`+"\n")
	w.abort()
}

// WritingTo makes every save write its working file (`.part`) to this file instead, until the test ends.
func WritingTo(t *testing.T, device string) {
	before := openFile
	t.Cleanup(func() { openFile = before })
	openFile = func(name string, flag int, perm os.FileMode) (*os.File, error) {
		if strings.HasSuffix(name, ".part") {
			return os.OpenFile(device, os.O_WRONLY, 0)
		}
		return before(name, flag, perm)
	}
}

// TestHistoryIsWrittenPageByPage: a page is handed on before the next one is asked for.
func TestHistoryIsWrittenPageByPage(t *testing.T) {
	var events []any
	for n := range 201 {
		events = append(events, map[string]any{"id": fmt.Sprintf("e%03d", n), "time": t0, "kind": "stopped"})
	}
	handed, handedWhenAsked := 0, -1
	replies := map[string]string{
		"/api/v3/export":                       text(map[string]any{"schema": Schema}) + "\n",
		"/api/v3/places":                       `{"items": [{"id": "weighbridge"}]}`,
		"/api/v3/streams":                      `{"items": []}`,
		"/api/v3/places/weighbridge/alignment": `{"place": "weighbridge", "state": "single"}`,
	}
	y, err := NewYard("http://x", &Options{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v3/events" {
			return answered(200, http.Header{}, []byte(replies[r.URL.Path])), nil
		}
		if r.URL.Query().Get("cursor") == "" {
			page := map[string]any{"items": events[:200], "next": "A"}
			return answered(200, http.Header{}, []byte(text(page))), nil
		}
		handedWhenAsked = handed
		refused := `{"error": {"code": "invalid_param", "message": "no", "field": "cursor"}}`
		return answered(400, http.Header{}, []byte(refused)), nil
	})})
	is(t, "error", err, nil)
	err = y.l.save(context.Background(), saveAsk{kinds: []string{"event"}}, func(map[string]any) error {
		handed++
		return nil
	})
	is(t, "refused", AsError(err) != nil && AsError(err).Code == CodeInvalidParam, true)
	is(t, "handed on before the next page was asked for", handedWhenAsked, 1+200)
}

// TestTwoWritersOfOneFile: the second fails at once and leaves the first's working file alone; the first ends whole.
func TestTwoWritersOfOneFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.ndjson")
	first, err := newWriter(path, false)
	is(t, "error", err, nil)
	is(t, "error", first.write(map[string]any{"schema": Schema}), nil)
	_, err = newWriter(path, false)
	is(t, "the second", errors.Is(err, os.ErrExist), true)
	is(t, "error", first.write(map[string]any{"kind": "visit"}), nil)
	saved, err := first.finish()
	is(t, "error", err, nil)
	is(t, "messages", saved.Messages, 1)
}

// TestDefaultTransportsOfOtherKinds: a program may put any transport in http.DefaultTransport; the SDK still makes its
// own.
func TestDefaultTransportsOfOtherKinds(t *testing.T) {
	before := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = before })
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) { return before.RoundTrip(r) })
	l, err := newLink("http://x", nil)
	is(t, "error", err, nil)
	_, own := l.transport.(*http.Transport)
	is(t, "its own", own, true)
	_, err = ReadRecording(context.Background(), "http://127.0.0.1:9/x", nil)
	is(t, "nothing listens there", AsError(err) != nil && AsError(err).Code == CodeTransport, true)
}

// cancelling gives its text, and ends the context when it is read.
type cancelling struct {
	text   string
	cancel context.CancelFunc
}

func (c *cancelling) Read(p []byte) (int, error) {
	c.cancel()
	n := copy(p, c.text)
	if c.text = c.text[n:]; n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

// TestAReadThatIsStoppedInTheMiddle: what is read stops when the caller's context ends.
func TestAReadThatIsStoppedInTheMiddle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	lines := strings.Repeat(text(map[string]any{"id": 1, "kind": "visit", "data": map[string]any{}})+"\n", 1000)
	_, err := decodeRecording("x", &stoppable{ctx, &cancelling{lines, cancel}})
	is(t, "stopped", errors.Is(err, context.Canceled), true)
}

// TestFilesAreOnlyWritten: a recording's file is opened to be written, not read.
func TestFilesAreOnlyWritten(t *testing.T) {
	before := openFile
	t.Cleanup(func() { openFile = before })
	var flags []int
	openFile = func(name string, flag int, perm os.FileMode) (*os.File, error) {
		flags = append(flags, flag)
		return before(name, flag, perm)
	}
	for _, direct := range []bool{false, true} {
		w, err := newWriter(filepath.Join(t.TempDir(), "x.ndjson"), direct)
		is(t, "error", err, nil)
		w.abort()
	}
	want := []int{os.O_WRONLY | os.O_CREATE | os.O_EXCL, os.O_WRONLY | os.O_CREATE | os.O_TRUNC}
	is(t, "flags", fmt.Sprint(flags), fmt.Sprint(want))
}

// TestEventKeys: an event is told by its id; one without an id, or with an empty one, by its time, kind, place, stream
// and visit, which no id is taken for.
func TestEventKeys(t *testing.T) {
	e := func(id, visit *string) *Event { return &Event{Kind: "stopped", ID: id, Visit: visit} }
	is(t, "an empty id is none", eventKey(e(Ptr(""), nil)), eventKey(e(nil, nil)))
	is(t, "no visit is not one called None", eventKey(e(nil, nil)) == eventKey(e(nil, Ptr("None"))), false)
	is(t, "an id is no time", eventKey(e(Ptr(eventKey(e(nil, nil))), nil)) == eventKey(e(nil, nil)), false)
	is(t, "an id is all", eventKey(e(Ptr("e1"), Ptr("v"))), eventKey(e(Ptr("e1"), nil)))
}

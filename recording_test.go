package pdiggeroutdoors_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	outdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

// zipped is gzip data.
func zipped(t testing.TB, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, err := w.Write(data)
	if err := errors.Join(err, w.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// described are the texts of all messages.
func described(r *outdoors.Recording) string {
	var out []string
	for _, m := range r.Messages {
		out = append(out, m.Describe())
	}
	return strings.Join(out, "\n")
}

// readText reads a recording of some text.
func readText(text string) (*outdoors.Recording, error) {
	return outdoors.DecodeRecording(strings.NewReader(text))
}

func TestAFileAnAddressAndLinesGiveTheSame(t *testing.T) {
	data, err := os.ReadFile(yard)
	must(t, data, err)
	var asked []string
	o := &outdoors.OpenOptions{Transport: refusing(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.String()+" "+r.Header.Get("User-Agent"))
		if r.URL.Path == "/moved" {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"/yard.ndjson.gz"}}, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(zipped(t, data)))}, nil
	})}
	here, err := outdoors.ReadRecording(ctx, yard, nil)
	must(t, here, err)
	there, err := outdoors.ReadRecording(ctx, "http://files/moved", o)
	must(t, there, err)
	text, err := outdoors.DecodeRecording(bytes.NewReader(data))
	must(t, text, err)
	same(t, "asked", asked, []string{"http://files/moved " + outdoors.UserAgent,
		"http://files/yard.ndjson.gz " + outdoors.UserAgent})
	equal(t, "messages", len(here.Messages), 72)
	for _, other := range []*outdoors.Recording{there, text} {
		equal(t, "messages", described(other), described(here))
		same(t, "header", other.Header.Raw, here.Header.Raw)
	}
	replay, err := outdoors.OpenReplay(ctx, "https://files/x", o)
	equal(t, "source", must(t, replay, err).Source, "https://files/x")
}

// TestAMessageHidesSecretsOfAnAddress checks that an error names a file's address without its user and password, and
// without what follows ? or #.
func TestAMessageHidesSecretsOfAnAddress(t *testing.T) {
	o := &outdoors.OpenOptions{Transport: refusing(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\x1f\x8bno gzip data"))}, nil
	})}
	_, err := outdoors.ReadRecording(ctx, "https://files/x.ndjson.gz?key=hidden#hidden", o)
	equal(t, "bad data", fails(t, err, outdoors.CodeDecode).Message, "https://files/x.ndjson.gz: bad gzip data")
	_, err = outdoors.ReadRecording(ctx, "https://me:hidden@files/x.ndjson.gz", o)
	said := "no user or password in a recording's address"
	equal(t, "a password", fails(t, err, outdoors.CodeInvalidParam).Message, said)
	_, err = outdoors.ReadRecording(ctx, "https://me:hid/den@files/x.ndjson.gz", o)
	equal(t, "no address", fails(t, err, outdoors.CodeInvalidParam).Message, "not an address: 'https://files/x.ndjson.gz'")
}

// TestALibraryThatNamesASignedAddressDoesNotGiveItAway: the words of Go's own errors are cut as the recording's name is;
// errors.Is still finds what they wrap.
func TestALibraryThatNamesASignedAddressDoesNotGiveItAway(t *testing.T) {
	refused := errors.New("refused")
	for _, c := range []struct {
		transport refusing
		said      string
	}{
		{func(r *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("cannot reach %s (%w)", r.URL, refused)
		},
			"https://files/x.ndjson.gz: cannot reach https://files/x.ndjson.gz (refused)"},
		{func(r *http.Request) (*http.Response, error) { // a redirect to an address that is none
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"http://[::1/?sig=hidden2"}},
				Body: io.NopCloser(strings.NewReader(""))}, nil
		}, ""},
	} {
		transport, said := c.transport, c.said
		_, err := outdoors.ReadRecording(ctx, "https://files/x.ndjson.gz?sig=hidden", &outdoors.OpenOptions{Transport: transport})
		e := fails(t, err, outdoors.CodeTransport)
		if said != "" {
			equal(t, "message", e.Message, said)
			equal(t, "cause", errors.Is(err, refused), true)
		}
		shown := fmt.Sprintf("%v %+v %#v %v", err, err, err, errors.Unwrap(err))
		equal(t, "hidden: "+shown, strings.Contains(shown, "hidden"), false)
	}
}

// TestAReplayDoesNotShowTheSecretsOfItsAddress: printed, it names its address as messages do; Source is the address.
func TestAReplayDoesNotShowTheSecretsOfItsAddress(t *testing.T) {
	data, err := os.ReadFile(yard)
	must(t, data, err)
	o := &outdoors.OpenOptions{Transport: refusing(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	replay, err := outdoors.OpenReplay(ctx, "https://files/x?sig=hidden", o)
	must(t, replay, err)
	equal(t, "printed", fmt.Sprint(replay), "Replay(https://files/x)")
	equal(t, "%#v", fmt.Sprintf("%#v", replay), "Replay(https://files/x)")
	equal(t, "source", replay.Source, "https://files/x?sig=hidden")
	replay, err = outdoors.OpenReplay(ctx, "HTTPS://files/x?sig=hidden", o)
	equal(t, "in capitals", fmt.Sprint(must(t, replay, err)), "Replay(HTTPS://files/x)")
	local, err := outdoors.OpenReplay(ctx, yard, nil)
	equal(t, "a file", fmt.Sprint(must(t, local, err)), "Replay("+yard+")")
}

// TestAFileReadThatIsStopped: an ended context stops the reading of a file, as it does of an address.
func TestAFileReadThatIsStopped(t *testing.T) {
	ended, cancel := context.WithCancel(ctx)
	cancel()
	_, err := outdoors.ReadRecording(ended, yard, nil)
	equal(t, "read", errors.Is(err, context.Canceled), true)
	_, err = outdoors.OpenReplay(ended, yard, nil)
	equal(t, "replay", errors.Is(err, context.Canceled), true)
}

func TestAnAddressOverTheNetwork(t *testing.T) {
	data, err := os.ReadFile(yard)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(zipped(t, data))
	}))
	defer server.Close()
	r, err := outdoors.ReadRecording(ctx, must(t, server, err).URL+"/x", nil)
	equal(t, "messages", len(must(t, r, err).Messages), 72)
}

func TestAnAddressThatDoesNotAnswer(t *testing.T) {
	refused := errors.New("connection refused")
	_, err := outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{
		Transport: refusing(func(*http.Request) (*http.Response, error) { return nil, refused })})
	e := fails(t, err, outdoors.CodeTransport)
	equal(t, "message", e.Message, "http://files/x: connection refused")
	equal(t, "cause", errors.Is(e, refused), true)
	_, err = outdoors.ReadRecording(ctx, "http://127.0.0.1:9/x", nil)
	fails(t, err, outdoors.CodeTransport) // nothing listens there
	_, err = outdoors.ReadRecording(ctx, "http://files:port/x", nil)
	equal(t, "field", fails(t, err, outdoors.CodeInvalidParam).Field, "url")
	ended, cancel := context.WithCancel(ctx)
	cancel()
	_, err = outdoors.ReadRecording(ended, "http://files/x", &outdoors.OpenOptions{
		Transport: refusing(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })})
	equal(t, "cause", errors.Is(fails(t, err, outdoors.CodeTransport), context.Canceled), true)
}

func TestAnAddressWithNothingThere(t *testing.T) {
	for status, code := range map[int]outdoors.ErrorCode{400: outdoors.CodeInvalidParam, 404: outdoors.CodeNotFound} {
		_, err := outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{
			Transport: refusing(func(*http.Request) (*http.Response, error) { return body(status, "", "nothing"), nil })})
		e := fails(t, err, code)
		equal(t, "error", fmt.Sprintln(e.Status, e.Message), fmt.Sprintln(status, "nothing"))
	}
}

func TestARecordingKeepsTheHTTPErrorWhenItsBodyBreaks(t *testing.T) {
	for _, c := range []struct {
		status int
		prefix string
		code   outdoors.ErrorCode
	}{
		{503, `{"error":{"code":"incomplete"}}`, outdoors.CodeNotReady},
		{404, "", outdoors.CodeNotFound},
	} {
		t.Run(fmt.Sprint(c.status), func(t *testing.T) {
			transport := refusing(func(*http.Request) (*http.Response, error) {
				broken := readerOf(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF })
				body := io.NopCloser(io.MultiReader(strings.NewReader(c.prefix), broken))
				return &http.Response{StatusCode: c.status, Header: http.Header{"Retry-After": {"7"}}, Body: body}, nil
			})
			_, err := outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{Transport: transport})
			e := fails(t, err, c.code)
			equal(t, "status", e.Status, c.status)
			equal(t, "message", e.Message, fmt.Sprintf("HTTP %d", c.status))
			same(t, "retry", e.RetryMS, outdoors.Ptr[int64](7000))
		})
	}
}

func TestARecordingErrorBodyCanBeStopped(t *testing.T) {
	for _, readErr := range []error{io.ErrUnexpectedEOF, io.EOF} {
		t.Run(readErr.Error(), func(t *testing.T) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			transport := refusing(func(*http.Request) (*http.Response, error) {
				body := readerOf(func([]byte) (int, error) {
					cancel()
					return 0, readErr
				})
				return &http.Response{StatusCode: 503, Body: io.NopCloser(body)}, nil
			})
			_, err := outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{Transport: transport})
			equal(t, "caller cancelled", errors.Is(err, context.Canceled), true)
		})
	}
	transport := refusing(func(*http.Request) (*http.Response, error) {
		body := readerOf(func([]byte) (int, error) { return 0, outdoorstest.ErrExhausted })
		return &http.Response{StatusCode: 503, Body: io.NopCloser(body)}, nil
	})
	_, err := outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{Transport: transport})
	equal(t, "fake ended", errors.Is(err, outdoorstest.ErrExhausted), true)
}

// closing is a body that says when it was closed.
type closing struct {
	io.Reader
	closed *int
}

func (c closing) Close() error { *c.closed++; return nil }

func TestTheBodyIsClosed(t *testing.T) {
	data, err := os.ReadFile(yard)
	must(t, data, err)
	for _, status := range []int{200, 404} {
		n := 0
		_, err := outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{
			Transport: refusing(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Body: closing{bytes.NewReader(data), &n}}, nil
			})})
		equal(t, fmt.Sprint(status, " works"), err == nil, status == 200)
		equal(t, fmt.Sprint(status, " is closed"), n > 0, true)
	}
}

func TestABodyThatBreaks(t *testing.T) {
	data, err := os.ReadFile(yard)
	must(t, data, err)
	for _, sent := range [][]byte{data[:5000], zipped(t, data)[:1000], zipped(t, data)[:5], data[:1], nil, zipped(t, data)} {
		_, err = outdoors.ReadRecording(ctx, "http://files/x", &outdoors.OpenOptions{
			Transport: refusing(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(bytes.NewReader(sent),
					readerOf(func([]byte) (int, error) { return 0, errors.New("cut off") })))}, nil
			})})
		equal(t, fmt.Sprint(len(sent)), fails(t, err, outdoors.CodeTransport).Message, "http://files/x: cut off")
	}
}

func TestAFileThatIsNotThere(t *testing.T) {
	_, err := outdoors.ReadRecording(ctx, filepath.Join("fixtures", "recordings", "nothing.ndjson"), nil)
	equal(t, "error", errors.Is(err, os.ErrNotExist), true)
	_, err = outdoors.ReadRecording(ctx, "fixtures", nil)
	equal(t, "a folder", err != nil && outdoors.AsError(err) == nil, true)
}

func TestManySmallPieces(t *testing.T) {
	data, err := os.ReadFile(yard)
	for _, sent := range [][]byte{zipped(t, must(t, data, err)), data} {
		at := 0
		r, err := outdoors.DecodeRecording(readerOf(func(p []byte) (int, error) {
			if at == len(sent) {
				return 0, io.EOF
			}
			p[0] = sent[at]
			at++
			return 1, nil
		}))
		equal(t, "messages", len(must(t, r, err).Messages), 72)
	}
}

// TestEmptyGzipMembers: gzip data may hold members with nothing in them, as many as there are.
func TestEmptyGzipMembers(t *testing.T) {
	data, err := os.ReadFile(yard)
	sent := append(bytes.Repeat(zipped(t, nil), 105), zipped(t, must(t, data, err))...)
	r, err := outdoors.DecodeRecording(bytes.NewReader(append(sent, zipped(t, nil)...)))
	equal(t, "messages", len(must(t, r, err).Messages), 72)
}

func TestSeveralGzipMembers(t *testing.T) {
	data, err := os.ReadFile(yard)
	must(t, data, err)
	var sent []byte
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		sent = append(sent, zipped(t, line)...)
	}
	r, err := outdoors.DecodeRecording(bytes.NewReader(sent))
	equal(t, "messages", len(must(t, r, err).Messages), 72)
}

const event = `{"kind":"event","data":{"time":"2026-12-03T05:00:00Z","kind":"stopped","place":"weighbridge","zone":"scale"}}`

func TestLinesWithoutTheBlankOnes(t *testing.T) {
	r, err := readText("\n\ufeff {\"schema\":\"om3-record-1\"}\r\n \t\r\n\n" + event + "\n[]\n{\"kind\":5}\nno json\n" + event)
	must(t, r, err)
	equal(t, "what came", fmt.Sprint(r.Header != nil, len(r.Messages), r.Skipped), "true 2 3")
	r, err = readText(event + "\n{\"schema\":\"om3-record-1\"}")
	must(t, r, err)
	equal(t, "only the first line is a header", fmt.Sprint(r.Header != nil, len(r.Messages), r.Skipped), "false 1 1")
}

func TestWhatIsNoRecording(t *testing.T) {
	for text, want := range map[string]string{
		"":                          "recording: not an om3-record-1 recording (nothing in it is a message)",
		"no json\n":                 "recording: not an om3-record-1 recording (nothing in it is a message)",
		"\x1f":                      "recording: not an om3-record-1 recording (nothing in it is a message)",
		`{"schema":"om3-record-2"}`: `recording: not an om3-record-1 recording (its schema is "om3-record-2")`,
		`{"schema":5}`:              "recording: not an om3-record-1 recording (its schema is a number)",
		`{"schema":[1]}`:            "recording: not an om3-record-1 recording (its schema is an array)",
		`{"schema":{"a":1}}`:        "recording: not an om3-record-1 recording (its schema is an object)",
		`{"schema":true}`:           "recording: not an om3-record-1 recording (its schema is true)",
		`{"schema":"a\b\f\n\r\t\u0001\u2028\"\\ü"}`: `recording: not an om3-record-1 recording (its schema is "a\b\f\n\r\t\u0001 \"\\ü")`,
		"\x1f\x8bno gzip data":                      "recording: bad gzip data",
		"\x1f\x8b":                                  "recording: the gzip data ends early (the file is cut off)",
		string(zipped(t, []byte(event))) + "\x1f\x8b\x08\x00\x00": "recording: the gzip data ends early (the file is cut off)",
		string(zipped(t, []byte(event))) + "\x1f\x8b\x07":         "recording: bad gzip data",
	} {
		_, err := readText(text)
		equal(t, text, fails(t, err, outdoors.CodeDecode).Message, want)
	}
	for what, sent := range map[string]string{
		"recording: the gzip data ends early (the file is cut off)": string(zipped(t, []byte(event))[:40]),
		"recording: bad gzip data":                                  corrupt(string(zipped(t, []byte(event)))),
	} {
		_, err := readText(sent)
		equal(t, what, fails(t, err, outdoors.CodeDecode).Message, what)
	}
	path := filepath.Join(t.TempDir(), "x.ndjson.gz")
	must(t, 0, os.WriteFile(path, zipped(t, []byte(event))[:40], 0o644))
	_, err := outdoors.ReadRecording(ctx, path, nil)
	equal(t, "file", fails(t, err, outdoors.CodeDecode).Message, path+": the gzip data ends early (the file is cut off)")
}

func TestGzipDataWithAFault(t *testing.T) {
	data, err := os.ReadFile(yard)
	sent := zipped(t, must(t, data, err))
	for at := len(sent) / 2; at < len(sent); at++ {
		sent[at] = 0xff
	}
	_, err = readText(string(sent))
	equal(t, "message", strings.HasPrefix(fails(t, err, outdoors.CodeDecode).Message, "recording: bad gzip data"), true)
}

func TestEveryFieldOfAHeader(t *testing.T) {
	const sent = `{"schema":"om3-record-1","unit":{"id":"u","name":"Unit"},"boot":"b","time":"2026-12-03T07:00:00.000Z",` +
		`"from":"2026-12-03T05:00:00.000Z","to":"2026-12-03T06:00:00.000Z","place":"p","kinds":["visit","event"],` +
		`"places":[{"id":"p"}],"streams":[{"id":"s"}],"alignments":[{"place":"p","state":"single"}],` +
		`"recorded_from":"the live stream","notes":"a test"}`
	r, err := readText(sent + "\n" + event)
	h := must(t, r, err).Header
	same(t, "all", h, json.RawMessage(sent))
	equal(t, "words", strings.Join([]string{h.Schema, *h.UnitID, *h.UnitName, *h.Boot, *h.Place, strings.Join(h.Kinds, " "),
		*h.RecordedFrom, *h.Notes}, ", "), "om3-record-1, u, Unit, b, p, visit event, the live stream, a test")
	equal(t, "times", fmt.Sprint(h.Time.Hour(), h.Start.Hour(), h.End.Hour()), "7 5 6")
	equal(t, "what there is", h.Places[0].ID+" "+h.Streams[0].ID+" "+h.Alignments[0].Place+" "+h.Alignments[0].State,
		"p s p single")
}

// corrupt is gzip data whose checksum is wrong.
func corrupt(data string) string {
	at := len(data) - 8
	return data[:at] + string(data[at]^1) + data[at+1:]
}

func TestNamesAreMadeOnceForARecording(t *testing.T) {
	data, err := os.ReadFile(yard)
	header, _, _ := strings.Cut(string(must(t, data, err)), "\n")
	r, err := readText(header + "\n" + event + "\n" + event)
	must(t, r, err)
	a, b := r.Messages[0].(*outdoors.EventMessage), r.Messages[1].(*outdoors.EventMessage)
	equal(t, "zone", a.Event.Names.Zone(a.Event.Place, "scale"), "Scale")
	equal(t, "the same", a.Event.Names, b.Event.Names)
}

func TestARecordingWithoutAHeaderHasNoNames(t *testing.T) {
	r := recordingOf(t, "no-header.ndjson.gz")
	equal(t, "header", r.Header == nil, true)
	equal(t, "names", r.Header.Names() == nil, true)
	equal(t, "zone", r.Header.Names().Zone(nil, "scale"), "scale")
	names := recordingOf(t, "yard-synthetic.ndjson").Header.Names()
	equal(t, "zone", names.Zone(outdoors.Ptr("weighbridge"), "scale"), "Scale")
}

// TestALongLineIsPutTogetherOnce reads a line of 24 MB, which takes a moment when each piece is copied once, and minutes
// when all that came before is copied with every piece.
func TestALongLineIsPutTogetherOnce(t *testing.T) {
	const size = 24 << 20
	r, err := readText(`{"schema":"om3-record-1","notes":"` + strings.Repeat("x", size) + "\"}\n")
	equal(t, "notes", len(*must(t, r, err).Header.Notes), size)
}

func TestBytesThatAreNoTextInARecording(t *testing.T) {
	r, err := readText(strings.Replace(event, "stopped", "\xff", 1))
	equal(t, "kind", must(t, r, err).Messages[0].(*outdoors.EventMessage).Event.Kind, "�")
}

// TestNoSecretDownTheCauses: no error down the causes names an address with its secrets, and errors.Is finds what the
// library's error wraps; of a request to the unit and of a recording's address.
func TestNoSecretDownTheCauses(t *testing.T) {
	refused := errors.New("connection refused")
	failing := refusing(func(*http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Get", URL: "https://me:hidden@files.example/x?sig=SECRET", Err: refused}
	})
	c, err := outdoors.NewClient("http://unit", &outdoors.Options{Transport: failing, Retries: outdoors.Ptr(0)})
	t.Cleanup(must(t, c, err).Close)
	_, unit := c.API.GetHealth(ctx)
	_, read := outdoors.ReadRecording(ctx, "https://files.example/x", &outdoors.OpenOptions{Transport: failing})
	for _, err := range []error{unit, read} {
		fails(t, err, outdoors.CodeTransport)
		equal(t, "cause", errors.Is(err, refused), true)
		for e := err; e != nil; e = errors.Unwrap(e) {
			shown := fmt.Sprintf("%v %+v %#v", e, e, e)
			equal(t, shown, strings.Contains(shown, "hidden") || strings.Contains(shown, "SECRET"), false)
		}
	}
}

// TestARedirectIsCheckedAsTheAddressWas: a redirect to an address that is refused is a transport error, and that
// address is not asked; nor is an eleventh one.
func TestARedirectIsCheckedAsTheAddressWas(t *testing.T) {
	for target, said := range map[string]string{
		"https://me:hidden@files/y":     "redirected: no user or password in a recording's address",
		"ftp://files/y":                 "redirected: not an address: 'ftp://files/y'",
		"https://b\u00fccher.example/y": "redirected: not an address: ",
		"/again":                        "stopped after 10 redirects",
	} {
		asked := 0
		transport := refusing(func(*http.Request) (*http.Response, error) {
			asked++
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {target}},
				Body: io.NopCloser(strings.NewReader(""))}, nil
		})
		_, err := outdoors.ReadRecording(ctx, "https://files/x", &outdoors.OpenOptions{Transport: transport})
		e := fails(t, err, outdoors.CodeTransport)
		equal(t, target, strings.HasPrefix(e.Message, "https://files/x: "+said), true)
		equal(t, target+": asked", asked, map[bool]int{false: 1, true: 10}[target == "/again"])
	}
	_, err := outdoors.ReadRecording(ctx, "https://files/a%zz.ndjson", nil)
	said := "not an address: 'https://files/a%zz.ndjson'"
	equal(t, "no address", fails(t, err, outdoors.CodeInvalidParam).Message, said)
}

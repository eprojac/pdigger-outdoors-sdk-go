package pdiggeroutdoors

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// addressCase is a recording's address and what reading it gives (inputs.json, recording_addresses).
type addressCase struct {
	Source, Code, Field, Message string
	Read                         bool
}

// headerCase is a token and headers, and what a request carries or the error of making the client (inputs.json,
// headers).
type headerCase struct {
	Token                *string
	Headers              map[string]string
	Sent                 map[string]*string
	Code, Field, Message string
}

// inputs are the vectors of inputs.json that are checked inside the package (the fake's are in outdoorstest).
type inputs struct {
	Secrets, Scrub     [][2]string
	RecordingAddresses []addressCase `json:"recording_addresses"`
	Headers            []headerCase
}

func TestWhatMessagesShowOfAnAddress(t *testing.T) {
	v := loadInner[inputs](t, "vectors/inputs.json")
	is(t, "vectors", len(v.Secrets) > 0 && len(v.Scrub) > 0, true)
	for _, row := range v.Secrets {
		is(t, row[0], withoutSecrets(row[0]), row[1])
	}
	for _, row := range v.Scrub {
		is(t, row[0], scrub(row[0]), row[1])
	}
}

func TestTheAddressesOfRecordings(t *testing.T) {
	v := loadInner[inputs](t, "vectors/inputs.json")
	data, err := os.ReadFile(filepath.Join("fixtures", "recordings", "yard-synthetic.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	is(t, "vectors", len(v.RecordingAddresses) > 0, true)
	for _, c := range v.RecordingAddresses {
		asked := 0
		transport := roundTrip(func(*http.Request) (*http.Response, error) {
			asked++
			return answered(200, http.Header{}, data), nil
		})
		r, err := ReadRecording(context.Background(), c.Source, &OpenOptions{Transport: transport})
		if c.Read {
			is(t, c.Source, err == nil && len(r.Messages) > 0 && asked == 1, true)
			continue
		}
		e := AsError(err)
		if e == nil {
			t.Fatalf("%q: %v", c.Source, err)
		}
		is(t, c.Source+" was asked", asked, 0)
		is(t, c.Source, fmt.Sprintln(e.Code, e.Field, e.Message), fmt.Sprintln(c.Code, c.Field, c.Message))
	}
}

func TestTheHeadersThatAreSent(t *testing.T) {
	v := loadInner[inputs](t, "vectors/inputs.json")
	is(t, "vectors", len(v.Headers) > 0, true)
	for _, c := range v.Headers {
		var sent []http.Header
		transport := roundTrip(func(r *http.Request) (*http.Response, error) {
			sent = append(sent, r.Header)
			return nil, errRefused
		})
		o := &Options{Token: Or(c.Token, ""), Headers: c.Headers, Retries: Ptr(0), Transport: transport}
		what := fmt.Sprintf("%q %q", Or(c.Token, "nil"), c.Headers)
		client, err := NewClient("http://fake", o)
		if c.Code != "" {
			e := AsError(err)
			if e == nil {
				t.Fatalf("%s: %v", what, err)
			}
			is(t, what, fmt.Sprintln(e.Code, e.Field, e.Message), fmt.Sprintln(c.Code, c.Field, c.Message))
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		client.API.GetHealth(context.Background())
		client.Close()
		is(t, what+" requests", len(sent), 1)
		for name, want := range c.Sent {
			values := sent[0].Values(name)
			if want == nil {
				is(t, what+" "+name, len(values), 0)
				continue
			}
			is(t, what+" "+name, strings.Join(values, ", "), *want)
			is(t, what+" "+name+" once", len(values), 1)
		}
	}
}

// muted is an error whose words do not tell what it wraps.
type muted struct{ err error }

func (m muted) Error() string { return "muted" }

func (m muted) Unwrap() error { return m.err }

// TestCauses: an error keeps a library's error as its cause only when no address with a secret is named in its words,
// nor in those of all it wraps; else the first error below it that names none, or nothing.
func TestCauses(t *testing.T) {
	secret := &os.PathError{Op: "open", Path: "https://me:hidden@files/x", Err: errRefused}
	is(t, "nothing", clean(nil), nil)
	is(t, "no secret", clean(errRefused), errRefused)
	is(t, "below a secret", clean(fmt.Errorf("at https://files/x?sig=1: %w", secret)), errRefused)
	is(t, "below muted words", clean(muted{secret}), errRefused)
	is(t, "joined", clean(errors.Join(errors.New("plain"), secret)), nil)
	is(t, "joined, muted", namesSecret(errors.Join(errors.New("plain"), muted{secret})), true)
	is(t, "joined, no secret", namesSecret(errors.Join(errRefused, errors.New("plain"))), false)
	is(t, "muted, no secret", namesSecret(muted{errRefused}), false)
}

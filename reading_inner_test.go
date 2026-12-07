package pdiggeroutdoors

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// member is one gzip member with a text.
func member(t *testing.T, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, err := w.Write([]byte(text))
	if err := errors.Join(err, w.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// TestWhatFailsAfterAMember: when reading fails where the next member would begin, that is the error, not the end.
func TestWhatFailsAfterAMember(t *testing.T) {
	z, err := unzipped(io.MultiReader(bytes.NewReader(member(t, "a line\n")), iotest.ErrReader(errBroken)))
	is(t, "error", err, nil)
	text, err := io.ReadAll(z)
	is(t, "text", string(text), "a line\n")
	is(t, "error", err, errBroken)
}

// flaky fails once, then gives a byte at every read.
type flaky struct{ failed bool }

func (f *flaky) Read(p []byte) (int, error) {
	if !f.failed {
		f.failed = true
		return 0, errBroken
	}
	return copy(p, "x"), nil
}

// TestTheFirstErrorIsKept: a reader that works again after it failed has still failed.
func TestTheFirstErrorIsKept(t *testing.T) {
	k := &keeper{r: &flaky{}}
	for range 2 {
		k.Read(make([]byte, 1))
	}
	is(t, "error", k.err, errBroken)
}

func TestAnExportLineThatIsTooLong(t *testing.T) {
	lines := bufio.NewReaderSize(strings.NewReader(strings.Repeat("x", 40)+"\n"+strings.Repeat("y", 41)), 16)
	line, err := readLine(lines, 40, "exportLog")
	is(t, "the first", string(line), strings.Repeat("x", 40)+"\n")
	is(t, "error", err, nil)
	_, err = readLine(lines, 40, "exportLog")
	is(t, "the second", err.Error(), "decode: exportLog: a line is longer than 40 bytes")
}

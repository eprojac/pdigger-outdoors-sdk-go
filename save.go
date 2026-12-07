package pdiggeroutdoors

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

// Saved is a recording that was written.
type Saved struct {
	Path     string
	Messages int
	// Kinds is how many messages of each kind; a kind that is not a text counts as None.
	Kinds map[string]int
}

// Describe is one line of plain English.
func (s *Saved) Describe() string { return describeSaved(s.Path, s.Messages, s.Kinds) }

// ToMap is the same as data.
func (s *Saved) ToMap() map[string]any {
	return map[string]any{"path": s.Path, "messages": s.Messages, "kinds": copyCounts(s.Kinds)}
}

// MarshalJSON writes ToMap.
func (s *Saved) MarshalJSON() ([]byte, error) { return json.Marshal(s.ToMap()) }

// writer writes the lines of a recording (gzip when the name ends in .gz). The file has its name only once it is whole:
// until then it is <name>.part, unless it is written directly.
type writer struct {
	path, part string
	file       *os.File
	zip        *gzip.Writer
	saved      Saved
}

// openFile opens the file that is written (a test opens another).
var openFile = os.OpenFile

func newWriter(path string, direct bool) (*writer, error) {
	w := &writer{path: path, part: path + ".part", saved: Saved{Path: path, Kinds: map[string]int{}}}
	if direct {
		w.part = path
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !direct {
		flags = os.O_WRONLY | os.O_CREATE | os.O_EXCL // only one save at a time writes the working file
	}
	file, err := openFile(w.part, flags, 0o666)
	if err != nil {
		return nil, err
	}
	w.file = file
	if strings.HasSuffix(path, ".gz") {
		w.zip = gzip.NewWriter(file)
	}
	return w, nil
}

// write writes one line: the header, or a message.
func (w *writer) write(line map[string]any) error {
	out := io.Writer(w.file)
	if w.zip != nil {
		out = w.zip
	}
	if _, err := out.Write(encodeLine(line)); err != nil {
		return err
	}
	if line["schema"] != Schema {
		kind, isText := line["kind"].(string)
		if !isText {
			kind = "None"
		}
		w.saved.Kinds[kind]++
		w.saved.Messages++
	}
	return nil
}

// flush hands what was written to the system.
func (w *writer) flush() error {
	if w.zip == nil {
		return nil
	}
	return w.zip.Flush()
}

func (w *writer) close() error {
	var err error
	if w.zip != nil {
		err = w.zip.Close()
	}
	return errors.Join(err, w.file.Close())
}

// finish: the file is whole. When its end cannot be written, or it cannot be renamed, it is removed.
func (w *writer) finish() (*Saved, error) {
	err := w.close()
	if err == nil && w.part != w.path {
		err = os.Rename(w.part, w.path)
	}
	if err != nil {
		w.remove()
		return nil, err
	}
	return &w.saved, nil
}

// abort: something went wrong. The file that is not whole is removed, unless it was written directly.
func (w *writer) abort() {
	w.close()
	w.remove()
}

// remove removes the working file, unless the file is written directly.
func (w *writer) remove() {
	if w.part != w.path {
		os.Remove(w.part)
	}
}

// firstKeys are the keys a line of a recording begins with, for people who look at it.
var firstKeys = []string{"schema", "unit", "boot", "id", "time", "kind", "place", "from", "to", "kinds"}

// encodeLine is a JSON object on one line. It was read as JSON, or made by the SDK: it can be written.
func encodeLine(line map[string]any) []byte {
	rest := maps.Clone(line)
	var parts [][]byte
	add := func(key string) {
		name, _ := writeJSON(key)
		value, _ := writeJSON(rest[key])
		parts = append(parts, slices.Concat(name, []byte(":"), value))
		delete(rest, key)
	}
	for _, key := range firstKeys {
		if _, ok := rest[key]; ok {
			add(key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(rest)) {
		add(key)
	}
	return slices.Concat([]byte("{"), bytes.Join(parts, []byte(",")), []byte("}\n"))
}

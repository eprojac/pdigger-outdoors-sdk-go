package pdiggeroutdoors

import (
	"strings"
	"unicode/utf8"
)

// decodeUTF8 reads bytes as UTF-8. What is none reads as U+FFFD: one for every start of a character that breaks off
// (Go's own conversion gives one for every byte).
func decodeUTF8(b []byte) string {
	text, rest := decodePart(b)
	if rest > 0 {
		text += "�"
	}
	return text
}

// decodePart reads bytes as decodeUTF8 does, but leaves a character that is not complete at the end: rest is how many
// bytes of it there are (0 to 3).
func decodePart(b []byte) (text string, rest int) {
	if utf8.Valid(b) {
		return string(b), 0
	}
	var out strings.Builder
	out.Grow(len(b))
	for len(b) > 0 {
		if r, size := utf8.DecodeRune(b); r != utf8.RuneError || size > 1 {
			out.Write(b[:size])
			b = b[size:]
			continue
		}
		n, whole := brokenLength(b)
		if !whole {
			return out.String(), n
		}
		out.WriteRune(utf8.RuneError)
		b = b[n:]
	}
	return out.String(), 0
}

// brokenLength is how many bytes at the start of b, which does not begin with a character, belong to one that breaks
// off. ended is false when b stops before that is known: more bytes may complete it.
func brokenLength(b []byte) (n int, ended bool) {
	low, high, more := byte(0x80), byte(0xBF), 0
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		more = 1
	case c >= 0xE0 && c <= 0xEF:
		more = 2
		if c == 0xE0 {
			low = 0xA0
		} else if c == 0xED {
			high = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		more = 3
		if c == 0xF0 {
			low = 0x90
		} else if c == 0xF4 {
			high = 0x8F
		}
	}
	for n = 1; n <= more; n++ {
		if n == len(b) {
			return n, false
		}
		if b[n] < low || b[n] > high {
			return n, true
		}
		low, high = 0x80, 0xBF
	}
	return n, true
}

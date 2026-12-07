package pdiggeroutdoors

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrorCode says what went wrong. Decide on the code, never on the message: the codes stay the same between versions,
// the words may not. A unit may send a code that is not listed here; the SDK passes it on as it is.
type ErrorCode string

const (
	// CodeInvalidParam: a parameter is missing, unknown, repeated or out of range (Error.Field names it).
	CodeInvalidParam ErrorCode = "invalid_param"
	// CodeNotFound: there is no such stream, place, visit or page.
	CodeNotFound ErrorCode = "not_found"
	// CodeNoData: nothing is stored for what was asked.
	CodeNoData ErrorCode = "no_data"
	// CodeMethodNotAllowed: the unit does not take this method.
	CodeMethodNotAllowed ErrorCode = "method_not_allowed"
	// CodeTooManyRequests: too many requests or open streams. Wait RetryMS.
	CodeTooManyRequests ErrorCode = "too_many_requests"
	// CodeInternal: the unit failed.
	CodeInternal ErrorCode = "internal"
	// CodeNotReady: the unit is starting. Wait RetryMS.
	CodeNotReady ErrorCode = "not_ready"
	// CodeForbidden: the unit does not answer this address or token (HTTP 401 or 403).
	CodeForbidden ErrorCode = "forbidden"
	// CodeTransport: no usable HTTP reply. The connection failed, broke, timed out, or ctx ended.
	CodeTransport ErrorCode = "transport"
	// CodeDecode: a reply, or a file, that is not what the API documents.
	CodeDecode ErrorCode = "decode"
	// CodeStreamClosed: a live stream gave up connecting again, or a closed client was used.
	CodeStreamClosed ErrorCode = "stream_closed"
	// CodeTimeout: WaitFor waited in vain.
	CodeTimeout ErrorCode = "timeout"
	// CodeWhichPlace: there are several places. Say which one.
	CodeWhichPlace ErrorCode = "which_place"
)

// Error is the SDK's one error type: an error of the unit's API, or of the SDK. Get it with errors.As, or with AsError.
type Error struct {
	// Code says what went wrong.
	Code ErrorCode
	// Message says it in words.
	Message string
	// Status is the HTTP status, or 0 when there was no HTTP reply.
	Status int
	// Field is the parameter at fault, or "".
	Field string
	// RetryMS is how many milliseconds the unit asks to wait before trying again; nil when it did not say.
	RetryMS *int64
	// Body is the JSON object of the error reply, when there was one.
	Body map[string]any
	// Err is what caused it, when there is more to know: a network error, context.Canceled, a file error. Never one
	// that names an address with what may be a secret: then the first error below it that names none, or nil.
	Err error
	// ended is true when the caller's context ended the call: nothing to try again.
	ended bool
}

// Error is "HTTP 400 invalid_param: ... (field kind)", without the parts that are not there.
func (e *Error) Error() string {
	text := string(e.Code) + ": " + e.Message
	if e.Status != 0 {
		text = "HTTP " + strconv.Itoa(e.Status) + " " + text
	}
	if e.Field != "" {
		text += " (field " + e.Field + ")"
	}
	return text
}

// Unwrap gives what caused the error.
func (e *Error) Unwrap() error { return e.Err }

// IsRetryable says whether the same call may work a little later: no reply at all, or HTTP 429, 502, 503 or 504. It is
// false when the caller's own context ended the call.
func (e *Error) IsRetryable() bool {
	if e.ended {
		return false
	}
	switch e.Status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return e.Code == CodeTransport
}

// AsError gives the SDK's error in err, or nil when there is none.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// failure makes an error without a status or a field.
func failure(code ErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// decodeError makes a decode error.
func decodeError(format string, args ...any) *Error { return failure(CodeDecode, format, args...) }

// badParam makes an invalid_param error that names the parameter.
func badParam(field, format string, args ...any) *Error {
	e := failure(CodeInvalidParam, format, args...)
	e.Field = field
	return e
}

// statusCodes are the codes of error replies without the API's JSON error body (a proxy's page, say).
var statusCodes = map[int]ErrorCode{
	400: CodeInvalidParam,
	401: CodeForbidden,
	403: CodeForbidden,
	404: CodeNotFound,
	405: CodeMethodNotAllowed,
	429: CodeTooManyRequests,
	503: CodeNotReady,
}

// replyError is the error of an HTTP error reply: its JSON error body when it has one, else a code from the status.
// RetryMS is the body's, else the Retry-After header's when that is a number of seconds.
func replyError(status int, content []byte, header http.Header) *Error {
	after := retryAfterMS(header)
	var body, sent map[string]any
	if utf8.Valid(content) {
		data, _ := parseJSON(string(content))
		body, _ = data.(map[string]any)
		sent, _ = body["error"].(map[string]any)
	}
	code, ok := sent["code"].(string)
	if !ok {
		known, listed := statusCodes[status]
		switch {
		case listed:
		case status >= 500 && status < 600:
			known = CodeInternal
		default:
			known = CodeDecode
		}
		text := firstRunes(trim(decodeUTF8(content)), 200)
		if text == "" {
			text = "HTTP " + strconv.Itoa(status)
		}
		return &Error{Code: known, Message: text, Status: status, RetryMS: after}
	}
	message, _ := sent["message"].(string)
	if message == "" {
		message = code
	}
	field, _ := sent["field"].(string)
	return &Error{Code: ErrorCode(code), Message: message, Status: status, Field: field,
		RetryMS: waitMS(sent["retry_ms"], after), Body: body}
}

// waitMS is a number of milliseconds that can be waited, else what is given.
func waitMS(v any, otherwise *int64) *int64 {
	x, ok := number(v)
	if !ok || !(x >= 0 && x < 1e12) {
		return otherwise
	}
	ms := int64(x)
	return &ms
}

// retryAfterMS reads "Retry-After: <seconds>" (an HTTP date there is not read).
func retryAfterMS(header http.Header) *int64 {
	text := trim(strings.Join(header.Values("Retry-After"), ", "))
	if text == "" || len(text) > 6 || strings.Trim(text, "0123456789") != "" {
		return nil
	}
	seconds, _ := strconv.ParseInt(text, 10, 64)
	ms := seconds * 1000
	return &ms
}

// isBlank is what trim cuts off: Unicode white space, and the four separators U+001C to U+001F.
func isBlank(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// trim cuts blanks off both ends.
func trim(s string) string { return strings.TrimFunc(s, isBlank) }

// firstRunes is the text's first n characters.
func firstRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// quoted puts a text between quotes for an error message.
func quoted(s string) string { return "'" + s + "'" }

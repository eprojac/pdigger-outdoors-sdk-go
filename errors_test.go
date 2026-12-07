package pdiggeroutdoors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestWhatErrorsSay(t *testing.T) {
	e := &Error{Code: CodeInvalidParam, Message: "kind is vehicle, person", Status: 400, Field: "kind"}
	is(t, "all of it", e.Error(), "HTTP 400 invalid_param: kind is vehicle, person (field kind)")
	is(t, "a part", failure(CodeTransport, "no %s", "reply").Error(), "transport: no reply")
}

func TestErrorsAreFound(t *testing.T) {
	cause := errors.New("cause")
	e := &Error{Code: CodeNoData, Message: "m", Err: cause}
	wrapped := fmt.Errorf("in my program: %w", e)
	var found *Error
	is(t, "errors.As", errors.As(wrapped, &found) && found == e, true)
	is(t, "AsError", AsError(wrapped), e)
	is(t, "its cause", errors.Is(wrapped, cause), true)
	is(t, "another error", AsError(cause), nil)
	is(t, "no error", AsError(nil), nil)
}

func TestWhatMayWorkALittleLater(t *testing.T) {
	for _, c := range []struct {
		e    Error
		want bool
	}{
		{Error{Code: CodeTransport}, true},
		{Error{Code: CodeTransport, ended: true}, false},
		{Error{Code: CodeTooManyRequests, Status: 429}, true},
		{Error{Code: CodeInternal, Status: 502}, true},
		{Error{Code: CodeNotReady, Status: 503}, true},
		{Error{Code: "own", Status: 504}, true},
		{Error{Code: CodeInternal, Status: 500}, false},
		{Error{Code: CodeNotFound, Status: 404}, false},
		{Error{Code: CodeDecode}, false},
		{Error{Code: CodeTimeout}, false},
	} {
		is(t, c.e.Error(), c.e.IsRetryable(), c.want)
	}
}

func TestErrorReplies(t *testing.T) {
	deep := strings.Repeat("[", 100_000)
	for _, c := range []struct {
		status         int
		body, header   string
		code           ErrorCode
		retryMS        int64 // -1 is none
		retryable      bool
		message, field string
	}{
		{503, `{"error": {"code": "not_ready", "message": "m", "field": "f", "retry_ms": 1500}}`, "", "not_ready", 1500, true, "m", "f"},
		{429, `{"error": {"code": "too_many_requests"}}`, "2", "too_many_requests", 2000, true, "too_many_requests", ""},
		{429, `{"error": {"code": "x", "retry_ms": 1.9}}`, "2", "x", 1, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": true}}`, "soon", "x", -1, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": -1}}`, "", "x", -1, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": 1e12}}`, "", "x", -1, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": -1}}`, "7", "x", 7000, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": 0}}`, "7", "x", 0, true, "x", ""},
		{429, `{"error": {"code": "x"}}`, "\u00b2", "x", -1, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": 1e12}}`, "999999", "x", 999_999_000, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": 999999999999.9}}`, "", "x", 999_999_999_999, true, "x", ""},
		{429, `{"error": {"code": "x", "retry_ms": 1e11}}`, "", "x", 100_000_000_000, true, "x", ""},
		{418, `{"error": {"code": "teapot", "message": ""}}`, "", "teapot", -1, false, "teapot", ""},
		{404, `{"error": {"code": 5}}`, "", CodeNotFound, -1, false, `{"error": {"code": 5}}`, ""},
		{404, `{"error": "x"}`, "", CodeNotFound, -1, false, `{"error": "x"}`, ""},
		{404, `{"error": {"a": NaN}}`, "", CodeNotFound, -1, false, `{"error": {"a": NaN}}`, ""},
		{404, ` `, "", CodeNotFound, -1, false, "HTTP 404", ""},
		{400, "[]", "", CodeInvalidParam, -1, false, "[]", ""},
		{401, "", "", CodeForbidden, -1, false, "HTTP 401", ""},
		{403, "", "", CodeForbidden, -1, false, "HTTP 403", ""},
		{405, "", "", CodeMethodNotAllowed, -1, false, "HTTP 405", ""},
		{429, "busy", "1", CodeTooManyRequests, 1000, true, "busy", ""},
		{503, "starting", "", CodeNotReady, -1, true, "starting", ""},
		{503, "<html>", " 7 ", CodeNotReady, 7000, true, "<html>", ""},
		{500, " \n" + strings.Repeat("x", 300), "", CodeInternal, -1, false, strings.Repeat("x", 200), ""},
		{500, "\xff", "", CodeInternal, -1, false, "�", ""},
		{502, "<html>", "1234567", CodeInternal, -1, true, "<html>", ""},
		{502, "<html>", " 999999 ", CodeInternal, 999_999_000, true, "<html>", ""},
		{410, "gone", "", CodeDecode, -1, false, "gone", ""},
		{599, "", "", CodeInternal, -1, false, "HTTP 599", ""},
		{600, "", "", CodeDecode, -1, false, "HTTP 600", ""},
		{500, deep, "", CodeInternal, -1, false, deep[:200], ""},
		{500, strings.Repeat("ä", 201), "", CodeInternal, -1, false, strings.Repeat("ä", 200), ""},
		{500, "\x1c x \u2003", "", CodeInternal, -1, false, "x", ""},
	} {
		header := http.Header{}
		if c.header != "" {
			header.Set("Retry-After", c.header)
		}
		e := replyError(c.status, []byte(c.body), header)
		what := fmt.Sprint(c.status, " ", firstRunes(c.body, 60))
		is(t, what, e.Code, c.code)
		is(t, what, e.Status, c.status)
		is(t, what, e.Message, c.message)
		is(t, what, e.Field, c.field)
		is(t, what, Or(e.RetryMS, -1), c.retryMS)
		is(t, what, e.IsRetryable(), c.retryable)
		is(t, what, (e.Body != nil), strings.Contains(c.body, `"code": "`))
	}
}

func TestTheBodyOfAnErrorIsKept(t *testing.T) {
	e := replyError(400, []byte(`{"error": {"code": "x", "message": "m", "field": "f"}, "more": [1]}`), http.Header{})
	sameData(t, "body", e.Body, object(t, `{"error": {"code": "x", "message": "m", "field": "f"}, "more": [1]}`))
	is(t, "words", e.Error(), "HTTP 400 x: m (field f)")
	e = replyError(404, []byte(`{"error": {"code": "x", "a": NaN}}`), http.Header{})
	is(t, "what is no JSON is not kept", e.Body == nil, true)
	is(t, "its words", e.Error(), `HTTP 404 not_found: {"error": {"code": "x", "a": NaN}}`)
}

func TestAnEndedContextIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	y, err := NewYard("http://unit", &Options{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Error("a request was sent")
		return nil, r.Context().Err()
	})})
	if err != nil {
		t.Fatal(err)
	}
	_, err = y.About(ctx)
	e := AsError(err)
	is(t, "code", e.Code, CodeTransport)
	is(t, "message", e.Message, "getRoot: context canceled")
	is(t, "retryable", e.IsRetryable(), false)
	is(t, "its cause", errors.Is(err, context.Canceled), true)
}

func TestCodesOfTheUnitPass(t *testing.T) {
	e := replyError(400, []byte(`{"error": {"code": "a_new_code", "message": "m"}}`), http.Header{})
	is(t, "code", e.Code, "a_new_code")
	b, err := json.Marshal(e.Code)
	is(t, "as JSON", string(b), `"a_new_code"`)
	is(t, "error", err, nil)
}

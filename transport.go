package pdiggeroutdoors

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/defaults"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/halt"
)

// DefaultURL is where a unit answers when nothing else is said.
const DefaultURL = "http://outdoors-orin.local:8130"

// EnvURL is the environment variable with the unit's address.
const EnvURL = "PDIGGER_OUTDOORS_URL"

const (
	apiBase        = "/api/v3"
	defaultTimeout = 10 * time.Second
	connectTimeout = 5 * time.Second
	// defaultSilence: a live stream that is silent for this long is dead. The unit sends a sign of life every 5 s.
	defaultSilence = 15 * time.Second
	defaultRetries = 3
	// maxWaitS: a unit that asks to wait longer than this, in seconds, is not waited for.
	maxWaitS = 30
	// what is waited before try k is between 0 and min(longestWaitS, firstWaitS * 2^k) seconds
	firstWaitS   = 0.25
	longestWaitS = 5
	// maxErrorBody: of the body of an error reply at most so many bytes are read.
	maxErrorBody = 1 << 20
)

// Options are how a Yard or an OutdoorsClient reaches its unit. Everything may be left out, and nil is no options.
type Options struct {
	// Token is a bearer token, when a proxy in front of the unit asks for one. Blanks and tabs at its ends are not
	// sent, and a token of nothing else is none.
	Token string
	// Timeout is the longest a request may take without any news (10 s by default).
	Timeout time.Duration
	// StreamTimeout is the longest a live stream may be silent before it counts as broken (15 s by default).
	StreamTimeout time.Duration
	// Retries is how often a failed request is sent again (3 by default; Ptr(0) is never).
	Retries *int
	// Headers are more headers to send. They may replace the user agent. A name is a token of RFC 9110; blanks and
	// tabs at the ends of a value are not sent.
	Headers map[string]string
	// Transport sends the requests: a proxy, or the fake unit of package outdoorstest.
	Transport http.RoundTripper
	// Sleep waits, instead of the clock. It returns an error when ctx ends.
	Sleep func(ctx context.Context, d time.Duration) error
	// Seed is a seed for the random part of the waits (0 takes a random one).
	Seed int64
	// Logger gets the SDK's log (slog.Default() when nil): connections that broke, messages that did not decode.
	Logger *slog.Logger
}

// baseURL is the unit's address without /api/v3 at its end (a path before that stays): what was given, else the
// environment's, else DefaultURL.
func baseURL(given string) (string, error) {
	text := given
	if text == "" {
		text = os.Getenv(EnvURL)
	}
	if text == "" {
		text = DefaultURL
	}
	text = trim(text)
	if !strings.Contains(text, "://") {
		text = "http://" + text
	}
	text = strings.TrimSuffix(strings.TrimRight(text, "/"), apiBase)
	if _, rest, _ := strings.Cut(text, "://"); strings.Contains(rest, "@") {
		return "", badParam("url", "no user or password in the address: use token or headers")
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || !validPort(u.Port()) ||
		strings.ContainsAny(text, "?#") {
		return "", badParam("url", "not an address like %s: %s", DefaultURL, quoted(withoutSecrets(text)))
	}
	return text, nil
}

// validPort says whether a port is none, or a number up to 65535.
func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return port == "" || err == nil && n <= 65535
}

// withoutSecrets is an address as a message shows it: of what follows :// (of all without it), only what lies between
// the last @ and the first ? or #; nothing of that when the @ comes after the ? or # (3.2 of the contract).
func withoutSecrets(address string) string {
	start := 0
	if i := strings.Index(address, "://"); i >= 0 {
		start = i + len("://")
	}
	cut := len(address)
	if i := strings.IndexAny(address[start:], "?#"); i >= 0 {
		cut = start + i
	}
	switch at := strings.LastIndex(address[start:], "@"); {
	case at < 0:
		return address[:cut]
	case start+at < cut:
		return address[:start] + address[start+at+1:cut]
	}
	return address[:start]
}

// address is an address inside a text: a scheme and ://, up to the next blank, ', ", < or >.
var address = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^ \t\r\n\f\v'"<>]*`)

// scrub is a text with every address in it as withoutSecrets makes it.
func scrub(text string) string { return address.ReplaceAllStringFunc(text, withoutSecrets) }

// clean is what an error of the SDK keeps of a library's error as its cause: err, when no address in its words or in
// those of all it wraps has a secret; else the first error below it that is so (nil when there is none).
func clean(err error) error {
	for namesSecret(err) {
		err = errors.Unwrap(err)
	}
	return err
}

// namesSecret says whether the words of an error, or of an error it wraps, name an address with what may be a secret.
func namesSecret(err error) bool {
	if err == nil {
		return false
	}
	if text := err.Error(); scrub(text) != text {
		return true
	}
	switch e := err.(type) {
	case interface{ Unwrap() error }:
		return namesSecret(e.Unwrap())
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(e.Unwrap(), namesSecret)
	}
	return false
}

// link is the connection that a yard and its narrowed yards share, or that a client has.
type link struct {
	base      string
	header    http.Header
	timeout   time.Duration
	silence   time.Duration
	retries   int
	transport http.RoundTripper
	sleep     func(ctx context.Context, d time.Duration) error
	random    func() float64
	log       *slog.Logger
	ctx       context.Context // ends when the link is closed
	cancel    context.CancelCauseFunc
	names     atomic.Pointer[Names]
}

func newLink(address string, o *Options) (*link, error) {
	base, err := baseURL(address)
	if err != nil {
		return nil, err
	}
	if o == nil {
		o = &Options{}
	}
	set := defaults.Now()
	l := &link{
		base:      base,
		header:    http.Header{"User-Agent": {UserAgent}},
		timeout:   orDuration(o.Timeout, defaultTimeout),
		silence:   orDuration(o.StreamTimeout, defaultSilence),
		retries:   max(0, Or(o.Retries, defaultRetries)),
		transport: o.Transport,
		sleep:     o.Sleep,
		random:    randomOf(o.Seed, set.Seed),
		log:       o.Logger,
	}
	for _, name := range slices.Sorted(maps.Keys(o.Headers)) { // in an order that is the same every time
		if !headerName.MatchString(name) {
			return nil, badParam("headers", "headers: %s is no name of a header", quoted(name))
		}
		if !sendable(o.Headers[name]) {
			return nil, notSendable("headers")
		}
		l.header.Set(name, strings.Trim(o.Headers[name], " \t"))
	}
	if !sendable(o.Token) {
		return nil, notSendable("token")
	}
	if token := strings.Trim(o.Token, " \t"); token != "" {
		l.header.Set("Authorization", "Bearer "+token)
	}
	if l.transport == nil {
		l.transport = set.Transport
	}
	if l.transport == nil {
		l.transport = newTransport()
	}
	if l.sleep == nil {
		l.sleep = set.Sleep
	}
	if l.sleep == nil {
		l.sleep = sleep
	}
	if l.log == nil {
		l.log = slog.Default()
	}
	l.ctx, l.cancel = context.WithCancelCause(context.Background())
	return l, nil
}

// headerName is the name of a header: a token of RFC 9110.
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// sendable says whether a header takes a value: printable ASCII and tabs.
func sendable(value string) bool {
	return strings.IndexFunc(value, func(r rune) bool { return r != '\t' && (r < ' ' || r > '~') }) < 0
}

// notSendable does not show the value, because it may be a secret.
func notSendable(field string) error {
	return badParam(field, "%s: a line end or a character no header takes", field)
}

func orDuration(d, other time.Duration) time.Duration {
	if d <= 0 {
		return other
	}
	return d
}

// dialer makes the connections to a unit.
func dialer() *net.Dialer { return &net.Dialer{Timeout: connectTimeout, KeepAlive: 15 * time.Second} }

// newTransport reaches a unit over the network: like Go's default transport, also when a program put another one there.
func newTransport() *http.Transport {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok || t == nil {
		t = &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, MaxIdleConns: 100,
			IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ExpectContinueTimeout: time.Second}
	}
	t = t.Clone()
	t.DialContext = dialer().DialContext
	return t
}

// sleep waits by the clock.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// randomOf gives random numbers from 0 to under 1, the same ones for the same seed (the first that is not 0).
func randomOf(seeds ...int64) func() float64 {
	for _, seed := range seeds {
		if seed != 0 {
			var mu sync.Mutex
			r := rand.New(rand.NewPCG(uint64(seed), 0))
			return func() float64 {
				mu.Lock()
				defer mu.Unlock()
				return r.Float64()
			}
		}
	}
	return rand.Float64
}

// close ends what is open, and closes the connections.
func (l *link) close() {
	l.cancel(errClosed)
	if t, ok := l.transport.(interface{ CloseIdleConnections() }); ok {
		t.CloseIdleConnections()
	}
}

var (
	errClosed = errors.New("the client is closed")
	errSilent = errors.New("no news for too long")
)

// call is one request.
type call struct {
	op     string
	path   string
	query  url.Values
	accept string
	// last is the number for Last-Event-ID, or nil.
	last *int64
}

// with is the same call with another parameter.
func (c call) with(name, value string) call {
	query := url.Values{}
	for k, v := range c.query {
		query[k] = v
	}
	query.Set(name, value)
	c.query = query
	return c
}

// reply is an HTTP reply, whole.
type reply struct {
	status  int
	header  http.Header
	content []byte
}

// json reads the reply as JSON.
func (r *reply) json(op string) (any, error) {
	content := bytes.TrimPrefix(r.content, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(content) {
		return nil, decodeError("%s: the reply is not JSON (it is not UTF-8)", op)
	}
	data, err := parseJSON(string(content))
	if err != nil {
		return nil, decodeError("%s: the reply is not JSON (%s)", op, err)
	}
	return data, nil
}

// exchange is a request that was sent. Silence for longer than the limit ends it, and so do the end of the caller's
// context and the closing of the link.
type exchange struct {
	what   string          // what is asked for, in error texts
	caller context.Context // the caller's
	ctx    context.Context // the request's
	cancel context.CancelCauseFunc
	unlink func() bool
	limit  time.Duration
	timer  *time.Timer
	resp   *http.Response
	body   io.Reader // the body without its gzip; nil until it is read
}

// begin prepares an exchange; end must be called.
func begin(ctx, link context.Context, what string, limit time.Duration) *exchange {
	x := &exchange{what: what, caller: ctx, limit: limit}
	x.ctx, x.cancel, x.unlink = joined(ctx, link)
	x.timer = time.AfterFunc(limit, func() { x.cancel(errSilent) })
	return x
}

// joined is a context that ends with the caller's, and (with errClosed) when the link is closed.
func joined(ctx, link context.Context) (own context.Context, cancel context.CancelCauseFunc, unlink func() bool) {
	own, cancel = context.WithCancelCause(ctx)
	if link.Err() != nil {
		cancel(errClosed)
	}
	return own, cancel, context.AfterFunc(link, func() { cancel(errClosed) })
}

// send sends the request and waits for the head of its reply.
func (x *exchange) send(req *http.Request, do func(*http.Request) (*http.Response, error)) error {
	resp, err := do(req.WithContext(x.ctx))
	x.timer.Stop()
	if err != nil {
		return x.why(err)
	}
	if resp.Body == nil {
		resp.Body = http.NoBody
	}
	x.resp = resp
	return nil
}

// Read reads the body.
func (x *exchange) Read(p []byte) (int, error) {
	x.timer.Reset(x.limit)
	n, err := x.read(p)
	x.timer.Stop()
	if err != nil && err != io.EOF {
		err = x.why(err)
	}
	return n, err
}

func (x *exchange) read(p []byte) (int, error) {
	if x.body == nil {
		x.body = x.resp.Body
		if !x.resp.Uncompressed && strings.EqualFold(x.resp.Header.Get("Content-Encoding"), "gzip") {
			unzipped, err := gzip.NewReader(x.resp.Body)
			if err != nil {
				return 0, err
			}
			x.body = unzipped
		}
	}
	return x.body.Read(p)
}

// end closes the exchange.
func (x *exchange) end() {
	x.timer.Stop()
	x.unlink()
	x.cancel(nil)
	if x.resp != nil {
		x.resp.Body.Close()
	}
}

// why is the error of an exchange that failed.
func (x *exchange) why(err error) error { return whyFailed(x.caller, x.ctx, x.what, x.limit, err) }

// whyFailed is the error of something that failed, or was waited for in vain: the caller's context ended, the link was
// closed, there was silence for too long, or what err says.
func whyFailed(caller, own context.Context, what string, limit time.Duration, err error) error {
	var corrupt flate.CorruptInputError
	switch {
	case errors.Is(err, halt.Err):
		return err
	case caller.Err() != nil:
		return &Error{Code: CodeTransport, Message: what + ": " + caller.Err().Error(), Err: caller.Err(), ended: true}
	case context.Cause(own) == errClosed:
		return failure(CodeStreamClosed, "%s: %s", what, errClosed)
	case context.Cause(own) == errSilent:
		return failure(CodeTransport, "%s: no news for %s", what, limit)
	case errors.Is(err, gzip.ErrHeader), errors.Is(err, gzip.ErrChecksum), errors.As(err, &corrupt):
		return decodeError("%s: %s", what, err)
	}
	e := failure(CodeTransport, "%s: %s", what, scrub(err.Error()))
	e.Err = clean(err)
	return e
}

// documented refuses a reply whose status or type is not what the API documents. A redirect is not, nor is a web page in
// the place of a picture or a stream (JSON is what reads as JSON, whatever its type).
func documented(c call, r *http.Response) error {
	kind, _, _ := strings.Cut(strings.Join(r.Header.Values("Content-Type"), ", "), ";")
	kind = strings.ToLower(trim(kind))
	var e *Error
	switch {
	case r.StatusCode != http.StatusOK && r.StatusCode != http.StatusNonAuthoritativeInfo:
		e = decodeError("%s: this is no reply of the API", c.op)
	case kind != "" && kind != c.accept && c.accept != acceptJSON:
		e = decodeError("%s: %s is expected, not %s", c.op, c.accept, kind)
	default:
		return nil
	}
	e.Status = r.StatusCode
	return e
}

// send sends a request once. An error reply is an error, and so is one that the API does not document; the body of any
// other is open.
func (l *link) send(ctx context.Context, c call, limit time.Duration) (*exchange, error) {
	req, _ := http.NewRequest(http.MethodGet, l.base+apiBase+c.path, nil) // the address was checked: baseURL
	req.URL.RawQuery = c.query.Encode()
	req.Header = l.header.Clone()
	req.Header.Set("Accept", c.accept)
	if c.last != nil {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(*c.last, 10))
	}
	x := begin(ctx, l.ctx, c.op, limit)
	if cause := context.Cause(x.ctx); cause != nil {
		x.end()
		return nil, x.why(cause)
	}
	if err := x.send(req, l.transport.RoundTrip); err != nil {
		x.end()
		return nil, err
	}
	if x.resp.StatusCode < 400 {
		if err := documented(c, x.resp); err != nil {
			x.end()
			return nil, err
		}
		return x, nil
	}
	content, err := io.ReadAll(io.LimitReader(x, maxErrorBody))
	x.end()
	if e := AsError(err); e != nil && (e.ended || e.Code == CodeStreamClosed) {
		return nil, err // the caller, or the closing of the client, ended the reading: that is what failed
	}
	if err != nil {
		content = nil
	}
	return nil, replyError(x.resp.StatusCode, content, x.resp.Header)
}

// tried sends a request, and again when that may help: no reply, 429, 502, 503, 504.
func tried[T any](ctx context.Context, l *link, op string, retries int, once func() (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		v, err := once()
		if err == nil {
			return v, nil
		}
		e := AsError(err)
		if e == nil || !e.IsRetryable() || attempt >= retries || askedWait(e) > maxWaitS {
			return v, err
		}
		wait := l.delay(attempt, e)
		l.log.Debug("trying again", "operation", op, "error", err, "try", attempt+2, "wait_s", wait)
		if err := l.wait(ctx, op, wait); err != nil {
			return v, err
		}
	}
}

// fetch sends a request, trying again when that may help, and reads its reply.
func (l *link) fetch(ctx context.Context, c call) (*reply, error) {
	return tried(ctx, l, c.op, l.retries, func() (*reply, error) {
		x, err := l.send(ctx, c, l.timeout)
		if err != nil {
			return nil, err
		}
		defer x.end()
		content, err := io.ReadAll(x)
		if err != nil {
			return nil, err
		}
		return &reply{x.resp.StatusCode, x.resp.Header, content}, nil
	})
}

// connect opens a stream, trying again when that may help. The caller ends it.
func (l *link) connect(ctx context.Context, c call, retries int) (*exchange, error) {
	return tried(ctx, l, c.op, retries, func() (*exchange, error) { return l.send(ctx, c, l.silence) })
}

// askedWait is how many seconds a unit asks to wait.
func askedWait(e *Error) float64 {
	if e == nil {
		return 0
	}
	return float64(Or(e.RetryMS, 0)) / 1000
}

// delay is how many seconds to wait before try number attempt (0 for the first): what the unit asks for, and a random
// time on top, so that those who were sent away together do not all come back together.
func (l *link) delay(attempt int, e *Error) float64 {
	ceiling := firstWaitS
	for range attempt {
		ceiling = min(longestWaitS, ceiling*2)
	}
	return askedWait(e) + float64(l.random()*ceiling)
}

// wait waits so many seconds.
func (l *link) wait(ctx context.Context, what string, seconds float64) error {
	own, cancel, unlink := joined(ctx, l.ctx)
	defer cancel(nil)
	defer unlink()
	if err := l.sleep(own, time.Duration(seconds*float64(time.Second))); err != nil {
		return whyFailed(ctx, own, what, 0, err)
	}
	return nil
}

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// dialTimeout bounds the websocket handshake with Chrome, as chromedp's own dialers do.
const dialTimeout = 10 * time.Second

/*
NewExecAllocator is chromedp.NewExecAllocator for a Chrome that other processes attach to: Chrome
opens a debugging port (and writes DevToolsActivePort) rather than talking over a pipe, and the
allocator drives it through a Biloba connection (see transport.go).  slowf, when not nil, is told
about listeners that hold their target's messages too long.
*/
func NewExecAllocator(parent context.Context, slowf func(string, ...any), opts ...chromedp.ExecAllocatorOption) (context.Context, context.CancelFunc) {
	allocator := &connectionAllocator{}
	opts = append(opts, chromedp.WithDialer(func(ctx context.Context, wsURL string) (chromedp.Transport, error) {
		dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
		defer cancel()
		ws, err := remote.DialContext(dialCtx, wsURL)
		if err != nil {
			return nil, err
		}
		conn := newConnection(ws, slowf)
		allocator.mu.Lock()
		allocator.dialed = conn
		allocator.mu.Unlock()
		return conn, nil
	}))
	execCtx, cancelExec := chromedp.NewExecAllocator(parent, opts...)
	allocator.Allocator = chromedp.FromContext(execCtx).Allocator
	allocCtx, cancelAlloc := chromedp.NewAllocatorContext(execCtx, allocator)
	return allocCtx, func() {
		cancelAlloc()
		cancelExec() // waits for the browser process, as chromedp.NewExecAllocator's cancel does
	}
}

// connectionAllocator registers each browser its allocator starts with the connection the dialer made
// for it.
type connectionAllocator struct {
	chromedp.Allocator
	mu       sync.Mutex
	allocate sync.Mutex // one Allocate at a time, so each picks up its own connection
	dialed   *connection
}

func (a *connectionAllocator) Allocate(ctx context.Context, opts ...chromedp.BrowserOption) (*chromedp.Browser, error) {
	a.allocate.Lock()
	defer a.allocate.Unlock()
	browser, err := a.Allocator.Allocate(ctx, opts...)
	a.mu.Lock()
	conn := a.dialed
	a.dialed = nil
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, errors.New("the browser's connection did not go through Biloba's dialer")
	}
	registerConnection(browser, conn)
	return browser, nil
}

/*
NewRemoteAllocator is remote.NewAllocator, attaching to a running Chrome at wsURL through a Biloba
connection (see transport.go).  modifyURL resolves the address with modifyWebSocketURL, which looks
a bare debugging-port address up at /json/version and leaves every other address as given; without
it the address is used as given.
*/
func NewRemoteAllocator(parent context.Context, wsURL string, modifyURL bool, slowf func(string, ...any)) (context.Context, context.CancelFunc) {
	return chromedp.NewAllocatorContext(parent, &attachAllocator{wsURL: wsURL, modifyURL: modifyURL, slowf: slowf})
}

// attachAllocator is remote.Allocator with the websocket wrapped in a Biloba connection;
// remote.Allocator dials inside Allocate, which leaves nowhere to wrap it.  Each Allocate is a
// connection of its own: one that goes away (a retried bootstrap's first attempt) takes only its own
// state with it.
type attachAllocator struct {
	wsURL     string
	modifyURL bool
	slowf     func(string, ...any)
	wg        sync.WaitGroup
}

func (a *attachAllocator) Allocate(ctx context.Context, opts ...chromedp.BrowserOption) (*chromedp.Browser, error) {
	if chromedp.FromContext(ctx) == nil {
		return nil, chromedp.ErrInvalidContext
	}
	wsURL := a.wsURL
	if _, err := parseAddress(wsURL); err != nil {
		return nil, err
	}
	if a.modifyURL {
		var err error
		if wsURL, err = modifyWebSocketURL(ctx, wsURL); err != nil {
			return nil, fmt.Errorf("modifying the websocket address: %w", err)
		}
		if _, err := parseAddress(wsURL); err != nil {
			return nil, err
		}
	}
	// The connection gets its own context so the pages close before it does.
	wctx, cancel := context.WithCancel(context.Background())
	a.wg.Go(func() {
		<-ctx.Done()
		chromedp.Cancel(ctx) // blocks until the pages are closed
		cancel()
	})
	dialCtx, dialCancel := context.WithTimeout(wctx, dialTimeout)
	defer dialCancel()
	ws, err := remote.DialContext(dialCtx, wsURL)
	if err != nil {
		return nil, fmt.Errorf("could not dial %q: %w", redactURL(wsURL), redactError{err, wsURL})
	}
	conn := newConnection(ws, a.slowf)
	browser, err := chromedp.NewBrowserTransport(wctx, conn, opts...)
	if err != nil {
		return nil, err
	}
	registerConnection(browser, conn)
	return browser, nil
}

func (a *attachAllocator) Wait()          { a.wg.Wait() }
func (a *attachAllocator) Attaches() bool { return true }

// discoveryTimeout bounds the request to /json/version.
const discoveryTimeout = 20 * time.Second

// finder resolves the address of a browser.  The tests set its fields; modifyWebSocketURL uses
// defaultFinder.
type finder struct {
	lookupIP func(ctx context.Context, host string) ([]net.IPAddr, error)
	client   *http.Client
}

var defaultFinder = finder{lookupIP: net.DefaultResolver.LookupIPAddr, client: http.DefaultClient}

/*
modifyWebSocketURL returns the address to dial for wsURL, following chromedp's remote allocator:

  - A bare address of Chrome's debugging port (no query, and a path of "", "/", "/json" or
    "/json/version") is looked up at /json/version, over https for wss.  If the answer is not 200 OK
    the address is used as given.
  - An address with /devtools/browser/ in its path is used as given, except that for ws a host name
    is replaced by its IP, since Chrome refuses a Host header that is neither an IP nor localhost.
    wss keeps its host name: TLS needs it, and the rule exists only for the debugging port.
  - Any other address, with another path or a query (a hosted browser service), is used as given.
*/
func modifyWebSocketURL(ctx context.Context, wsURL string) (string, error) {
	return defaultFinder.find(ctx, wsURL)
}

func (f finder) find(ctx context.Context, wsURL string) (string, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return "", err
	}
	secure := u.Scheme == "wss" || u.Scheme == "https"
	switch {
	case strings.Contains(u.Path, "/devtools/browser/"):
		if secure {
			return wsURL, nil
		}
		host, err := f.resolveHost(ctx, u.Hostname())
		if err != nil {
			return "", err
		}
		u.Host = joinHostPort(host, u.Port())
		return u.String(), nil
	case u.RawQuery != "" || u.ForceQuery || !isBarePath(u.Path):
		return wsURL, nil
	}
	return f.discover(ctx, wsURL, u, secure)
}

func isBarePath(path string) bool {
	switch strings.TrimSuffix(path, "/") {
	case "", "/json", "/json/version":
		return true
	}
	return false
}

// discover asks the debugging port at u for the browser's websocket address.  The request carries
// no query, user or fragment.
func (f finder) discover(ctx context.Context, wsURL string, u *url.URL, secure bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()

	d := &url.URL{Scheme: "http", Host: u.Host, Path: "/json/version"}
	if secure {
		d.Scheme = "https"
	} else {
		host, err := f.resolveHost(ctx, u.Hostname())
		if err != nil {
			return "", err
		}
		d.Host = joinHostPort(host, u.Port())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Chrome always answers, so this is another service and the address is its websocket.
		return wsURL, nil
	}
	var result struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("reading %s: %w", d, err)
	}
	if result.WebSocketDebuggerURL == "" {
		return "", fmt.Errorf("reading %s: no webSocketDebuggerUrl", d)
	}
	return result.WebSocketDebuggerURL, nil
}

func (f finder) resolveHost(ctx context.Context, host string) (string, error) {
	if host == "localhost" || net.ParseIP(host) != nil {
		return host, nil
	}
	addrs, err := f.lookupIP(ctx, host)
	if err != nil {
		return "", err
	}
	if len(addrs) == 0 {
		return "", &net.DNSError{Err: "no addresses", Name: host, IsNotFound: true}
	}
	return addrs[0].IP.String(), nil
}

func joinHostPort(host, port string) string {
	if port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

// parseAddress parses a websocket address.  A parse error quotes the address, and its reason can
// quote part of it (a password with a "/" becomes the "port"), so the error returned carries only the
// reason with its quoted text dropped, and wraps nothing.
func parseAddress(wsURL string) (*url.URL, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		reason := "the address does not parse"
		var uerr *url.Error
		if errors.As(err, &uerr) {
			reason = quotedText.ReplaceAllString(uerr.Err.Error(), `"…"`)
		}
		return nil, errors.New("the websocket address is not a valid URL: " + reason)
	}
	return u, nil
}

var quotedText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// redactError is err with every occurrence of the address wsURL in its message replaced by the
// address without its user, query and fragment: the dialer's errors quote the whole address, and the
// query can hold a token.  The dialer shows it with an http or https scheme, without its fragment, with a password
// replaced by "***", and with the quotes of a %q escaped.  wsURL must parse (see parseAddress).
type redactError struct {
	err   error
	wsURL string
}

func (e redactError) Error() string {
	msg := e.err.Error()
	u, err := url.Parse(e.wsURL)
	if err != nil {
		return msg
	}
	quoted := func(s string) string { return strings.Trim(strconv.Quote(s), `"`) }
	replace := func(shown, form string) {
		if form != shown {
			msg = strings.ReplaceAll(msg, form, shown)
			msg = strings.ReplaceAll(msg, quoted(form), quoted(shown))
		}
	}
	replace(redactURL(e.wsURL), e.wsURL)
	for _, scheme := range []string{u.Scheme, map[string]string{"ws": "http", "wss": "https"}[u.Scheme]} {
		if scheme == "" {
			continue
		}
		v := *u
		v.Scheme = scheme
		v.Fragment, v.RawFragment = "", "" // a request has none
		shown := redactURL(v.String())
		replace(shown, v.String())
		replace(shown, v.Redacted())
		if _, hasPassword := u.User.Password(); hasPassword {
			// net/http shows a password as ***
			replace(shown, strings.Replace(v.Redacted(), ":xxxxx@", ":***@", 1))
		}
	}
	return msg
}

func (e redactError) Unwrap() error { return e.err }

// redactURL drops the user, query and fragment, so an error never shows a token a hosted browser
// service puts in its address.
func redactURL(wsURL string) string {
	u, err := url.Parse(wsURL)
	if err != nil {
		return "the websocket address"
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return u.String()
}

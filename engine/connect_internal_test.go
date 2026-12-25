package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/chromedp/chromedp"
	ginkgo "github.com/onsi/ginkgo/v2"
	gomega "github.com/onsi/gomega"
)

// connectionRefused is the errno of a refused dial.  Windows has its own, WSAECONNREFUSED, which
// syscall's ECONNREFUSED is not there.
var connectionRefused = func() syscall.Errno {
	if runtime.GOOS == "windows" {
		return 10061
	}
	return syscall.ECONNREFUSED
}()

// modifyWebSocketURL is the address resolution the Go client's ConnectToChrome keeps from chromedp's
// remote allocator, which leaves it unexported.  These pin each rule of it without a browser.
var _ = ginkgo.Describe("modifyWebSocketURL", ginkgo.Label("no-browser"), func() {
	const versionAnswer = `{"Browser":"HeadlessChrome","webSocketDebuggerUrl":"ws://127.0.0.1:1234/devtools/browser/xyz"}`

	// debuggingPort is a stand-in for Chrome's debugging port that records each request it gets.
	type debuggingPort struct {
		*httptest.Server
		mu       sync.Mutex
		requests []string
		status   int
		answer   string
	}
	newPort := func(start func(http.Handler) *httptest.Server) *debuggingPort {
		port := &debuggingPort{status: http.StatusOK, answer: versionAnswer}
		port.Server = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			port.mu.Lock()
			port.requests = append(port.requests, r.Host+" "+r.URL.RequestURI())
			port.mu.Unlock()
			w.WriteHeader(port.status)
			if port.status == http.StatusOK {
				_, _ = w.Write([]byte(port.answer))
			}
		}))
		ginkgo.DeferCleanup(port.Close)
		return port
	}
	seen := func(port *debuggingPort) []string {
		port.mu.Lock()
		defer port.mu.Unlock()
		return append([]string(nil), port.requests...)
	}
	portOf := func(port *debuggingPort) string {
		return port.URL[strings.LastIndex(port.URL, ":")+1:]
	}
	// lookupFailsSpec stands in for a lookup that no address in the spec should cause.
	lookupFailsSpec := func(_ context.Context, host string) ([]net.IPAddr, error) {
		ginkgo.Fail("unexpected lookup of " + host)
		return nil, nil
	}

	// tlsFinder sends every https request to port, whatever its host name, and records the server name
	// of the handshake.  The test server's certificate names example.com.
	tlsFinder := func(port *debuggingPort, serverName *string) finder {
		client := port.Client()
		transport := client.Transport.(*http.Transport).Clone()
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, port.Listener.Addr().String())
		}
		transport.TLSClientConfig.VerifyConnection = func(state tls.ConnectionState) error {
			*serverName = state.ServerName
			return nil
		}
		client.Transport = transport
		return finder{client: client, lookupIP: lookupFailsSpec}
	}

	ginkgo.It("uses a browser endpoint on an IP address or localhost as given", func() {
		for _, address := range []string{"ws://127.0.0.1:9222/devtools/browser/abc", "ws://localhost:9222/devtools/browser/abc", "ws://[::1]:9222/devtools/browser/abc"} {
			gomega.Expect(modifyWebSocketURL(context.Background(), address)).To(gomega.Equal(address))
		}
	})

	ginkgo.It("resolves any other host name for ws, since Chrome only accepts an IP or localhost as the Host", func() {
		failing := finder{lookupIP: func(context.Context, string) ([]net.IPAddr, error) { return nil, errors.New("no such host") }}
		_, err := failing.find(context.Background(), "ws://biloba.test:9222/devtools/browser/abc")
		gomega.Expect(err).To(gomega.MatchError("no such host"))

		f := finder{lookupIP: func(_ context.Context, host string) ([]net.IPAddr, error) {
			gomega.Expect(host).To(gomega.Equal("browser.test"))
			return []net.IPAddr{{IP: net.ParseIP("192.0.2.7")}}, nil
		}}
		gomega.Expect(f.find(context.Background(), "ws://browser.test:9222/devtools/browser/abc?x=1")).To(gomega.Equal("ws://192.0.2.7:9222/devtools/browser/abc?x=1"))
	})

	ginkgo.It("keeps the host name of a wss browser endpoint, which TLS needs", func() {
		address := "wss://browser.invalid/devtools/browser/abc?token=T"
		gomega.Expect(modifyWebSocketURL(context.Background(), address)).To(gomega.Equal(address))
	})

	ginkgo.It("looks a bare address of the debugging port up from /json/version, without a query", func() {
		port := newPort(httptest.NewServer)
		p := portOf(port)
		for _, address := range []string{
			port.URL, "http://127.0.0.1:" + p + "/", "ws://127.0.0.1:" + p, "ws://127.0.0.1:" + p + "/",
			"ws://127.0.0.1:" + p + "/json", "ws://127.0.0.1:" + p + "/json/", "ws://127.0.0.1:" + p + "/json/version", "ws://127.0.0.1:" + p + "/json/version/",
		} {
			gomega.Expect(modifyWebSocketURL(context.Background(), address)).To(gomega.Equal("ws://127.0.0.1:1234/devtools/browser/xyz"), address)
		}
		gomega.Expect(seen(port)).To(gomega.HaveLen(8))
		for _, request := range seen(port) {
			gomega.Expect(request).To(gomega.Equal("127.0.0.1:" + p + " /json/version"))
		}
	})

	ginkgo.It("replaces the host name of a bare ws address by its IP for the lookup", func() {
		port := newPort(httptest.NewServer)
		f := finder{client: http.DefaultClient, lookupIP: func(_ context.Context, host string) ([]net.IPAddr, error) {
			gomega.Expect(host).To(gomega.Equal("headless.test"))
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}}
		gomega.Expect(f.find(context.Background(), "ws://headless.test:"+portOf(port))).To(gomega.Equal("ws://127.0.0.1:1234/devtools/browser/xyz"))
		gomega.Expect(seen(port)).To(gomega.Equal([]string{"127.0.0.1:" + portOf(port) + " /json/version"}))
	})

	ginkgo.It("looks a bare wss address up over https, keeping the host name and not resolving it", func() {
		port := newPort(httptest.NewTLSServer)
		var serverName string
		f := tlsFinder(port, &serverName)

		// the test server's certificate names example.com
		gomega.Expect(f.find(context.Background(), "wss://example.com:8443/")).To(gomega.Equal("ws://127.0.0.1:1234/devtools/browser/xyz"))
		gomega.Expect(seen(port)).To(gomega.Equal([]string{"example.com:8443 /json/version"}))
		gomega.Expect(serverName).To(gomega.Equal("example.com"))

		// a token in the query makes the address a complete one: no lookup at all
		address := "wss://example.com:8443/?token=T"
		gomega.Expect(f.find(context.Background(), address)).To(gomega.Equal(address))
		gomega.Expect(seen(port)).To(gomega.HaveLen(1))
	})

	ginkgo.It("uses an address with another path or a query as given, without a lookup of the browser or of its host name", func() {
		port := newPort(httptest.NewServer)
		f := finder{client: http.DefaultClient, lookupIP: lookupFailsSpec}
		p := portOf(port)
		for _, address := range []string{
			"ws://127.0.0.1:" + p + "/gateway/session?grant=G",
			"ws://browser.invalid:" + p + "/gateway/session?grant=G",
			"ws://browser.invalid:" + p + "/?token=T",
			"ws://browser.invalid:" + p + "/?",
			"wss://browser.invalid/session/ID?token=T",
			"wss://browser.invalid:443/session/ID",
			"wss://browser.invalid/session",
			"wss://browser.invalid/?token=T",
			"wss://browser.invalid:443/json/other",
		} {
			gomega.Expect(f.find(context.Background(), address)).To(gomega.Equal(address), address)
		}
		gomega.Expect(seen(port)).To(gomega.BeEmpty())
	})

	ginkgo.It("uses a bare wss address as given when its https lookup answers 404", func() {
		port := newPort(httptest.NewTLSServer)
		port.status = http.StatusNotFound
		var serverName string
		f := tlsFinder(port, &serverName)
		gomega.Expect(f.find(context.Background(), "wss://example.com:8443/")).To(gomega.Equal("wss://example.com:8443/"))
		gomega.Expect(seen(port)).To(gomega.Equal([]string{"example.com:8443 /json/version"}))
		gomega.Expect(serverName).To(gomega.Equal("example.com"))
	})

	ginkgo.It("uses the address as given when the lookup does not answer 200 OK", func() {
		for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
			port := newPort(httptest.NewServer)
			port.status = status
			address := "ws://127.0.0.1:" + portOf(port) + "/"
			gomega.Expect(modifyWebSocketURL(context.Background(), address)).To(gomega.Equal(address))
			gomega.Expect(seen(port)).To(gomega.Equal([]string{"127.0.0.1:" + portOf(port) + " /json/version"}))
		}
	})

	ginkgo.It("fails on a 200 OK answer that names no browser or is not JSON, or on a port that does not answer", func() {
		port := newPort(httptest.NewServer)
		port.answer = `{}`
		_, err := modifyWebSocketURL(context.Background(), "ws://127.0.0.1:"+portOf(port))
		gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring("no webSocketDebuggerUrl")))

		port.answer = `Chrome says hello`
		_, err = modifyWebSocketURL(context.Background(), "ws://127.0.0.1:"+portOf(port))
		gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring("reading http://127.0.0.1:" + portOf(port) + "/json/version")))

		_, err = modifyWebSocketURL(context.Background(), "ws://127.0.0.1:1")
		gomega.Expect(err).To(gomega.HaveOccurred())
	})

	// allocateError is the error of an attach to address, which nothing listens at.
	allocateError := func(address string, modifyURL bool) error {
		allocator := &attachAllocator{wsURL: address, modifyURL: modifyURL}
		// The context is never cancelled: cancelling one that never got a browser waits for one.
		browserCtx, _ := chromedp.NewContext(context.Background())
		_, err := allocator.Allocate(browserCtx)
		gomega.Expect(err).To(gomega.HaveOccurred())
		return err
	}
	// expectHidden fails if err, or any error it wraps, shows one of secrets.
	expectHidden := func(err error, address string, secrets ...string) {
		for e := err; e != nil; e = errors.Unwrap(e) {
			for _, secret := range secrets {
				gomega.Expect(e.Error()).NotTo(gomega.ContainSubstring(secret), address)
			}
		}
	}

	ginkgo.It("leaves the query out of a dial error, since it can hold a token", func() {
		for _, modifyURL := range []bool{false, true} {
			err := allocateError("ws://127.0.0.1:1/devtools/browser/abc?token=SECRET", modifyURL)
			gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring("could not dial")))
			gomega.Expect(err.Error()).To(gomega.ContainSubstring("ws://127.0.0.1:1/devtools/browser/abc"))
			expectHidden(err, "", "SECRET")
			gomega.Expect(errors.Is(err, connectionRefused)).To(gomega.BeTrue(), err.Error())
		}
	})

	ginkgo.It("leaves the user, password, a quoted query and a fragment out of a dial error and every error it wraps, and nothing else", func() {
		for _, address := range []string{
			`ws://alice:hunter2@127.0.0.1:1/devtools/browser/abc?token="SECRET"&a=1b`,
			`ws://alice@127.0.0.1:1/devtools/browser/abc?token=SECRET\"x#frag`,
			`wss://alice:hunter2@127.0.0.1:1/devtools/browser/abc?token=SECRET`,
		} {
			err := allocateError(address, false)
			expectHidden(err, address, "SECRET", "hunter2", "alice", "frag")
			gomega.Expect(err.Error()).To(gomega.ContainSubstring("127.0.0.1:1/devtools/browser/abc"), address)
			gomega.Expect(errors.Is(err, connectionRefused)).To(gomega.BeTrue(), err.Error())
		}
	})

	ginkgo.It("keeps the address out of the error of one that does not parse", func() {
		for _, address := range []string{"wss://h.example/session?token=SECRET\n", "wss://h.example:x/session?token=SECRET"} {
			for _, modifyURL := range []bool{false, true} {
				err := allocateError(address, modifyURL)
				gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring("not a valid URL")))
				expectHidden(err, address, "SECRET")
			}
		}
	})

	ginkgo.It("keeps a password out of the reason an address does not parse", func() {
		for address, secret := range map[string]string{
			"wss://alice:ab/cd@h.example/session":   "ab",
			"wss://alice:12ab?cd@h.example/session": "12ab",
			"wss://alice:p%zzw@h.example/session":   "zz",
		} {
			for _, modifyURL := range []bool{false, true} {
				err := allocateError(address, modifyURL)
				gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring("not a valid URL")), address)
				expectHidden(err, address, secret)
			}
		}
	})
})

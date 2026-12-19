package protocol_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/onsi/biloba/protocol"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestProtocol(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Protocol Suite")
}

var _ = Describe("driver protocol", func() {
	It("negotiates the version and advertises capabilities", func() {
		client, cleanup := startTestServer(&fakeBackend{})
		DeferCleanup(cleanup)

		var response protocol.HandshakeResponse
		Expect(client.call("handshake", protocol.HandshakeRequest{ProtocolVersion: protocol.Version}, &response)).To(Succeed())
		Expect(response.ProtocolVersion).To(Equal(protocol.Version))
		Expect(response.Capabilities).NotTo(BeEmpty())
		Expect(response.Capabilities).To(ContainElements("lifecycle.tabs", "lifecycle.cookies", "lifecycle.storage", "lifecycle.emulation", "lifecycle.frames", "lifecycle.clock"))

		err := client.call("handshake", protocol.HandshakeRequest{ProtocolVersion: "999"}, nil)
		Expect(err).To(MatchError(ContainSubstring("protocol version mismatch")))
		Expect(err.Code).To(Equal(protocol.CodeProtocolMismatch))
	})

	It("reports the daemon version when the backend implements DaemonVersionProvider", func() {
		client, cleanup := startTestServer(&daemonVersionBackend{})
		DeferCleanup(cleanup)

		var response protocol.HandshakeResponse
		Expect(client.call("handshake", protocol.HandshakeRequest{ProtocolVersion: protocol.Version}, &response)).To(Succeed())
		Expect(response.DaemonVersion).To(Equal("1.2.3"))
	})

	It("omits the daemon version from the wire, rather than sending an empty string, when the backend does not implement DaemonVersionProvider", func() {
		server := protocol.NewServer(&fakeBackend{})
		response, dispatchErr := server.Dispatch(context.Background(), "handshake", json.RawMessage(`{"protocolVersion":"2"}`))
		Expect(dispatchErr).To(BeNil())
		encoded, err := json.Marshal(response)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).NotTo(ContainSubstring("daemonVersion"))
	})

	It("keeps empty launch arguments an array on the handshake wire", func() {
		server := protocol.NewServer(&launchBackend{})
		response, dispatchErr := server.Dispatch(context.Background(), "handshake", json.RawMessage(`{"protocolVersion":"2"}`))
		Expect(dispatchErr).To(BeNil())
		encoded, err := json.Marshal(response)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(`"chromeArgs":[]`))
	})

	It("opens, prepares, and closes a session", func() {
		backend := &fakeBackend{}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)

		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		Expect(opened.SessionID).NotTo(BeEmpty())
		Expect(client.call("prepareSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)).To(Succeed())
		Expect(client.call("closeSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)).To(Succeed())
		err := client.call("prepareSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)
		Expect(err.Code).To(Equal(protocol.CodeTargetNotFound))
		Expect(backend.opened).To(Equal(1))
		Expect(backend.session.prepared).To(Equal(1))
		Expect(backend.session.closed).To(Equal(1))
	})

	It("keeps a session registered when close is rejected", func() {
		backend := &fakeBackend{session: &fakeSession{closeErr: errors.New("active downloads")}}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("closeSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)).To(MatchError(ContainSubstring("active downloads")))
		Expect(client.call("prepareSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)).To(Succeed())
		backend.session.closeErr = nil
		Expect(client.call("closeSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)).To(Succeed())
	})

	It("serves typed lifecycle state operations", func() {
		client, cleanup := startTestServer(&fakeBackend{session: &fakeSession{result: protocol.Result{Matched: true, Attempts: 1, ObservedJSON: `[]`}}})
		DeferCleanup(cleanup)

		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		var cookies struct {
			Cookies []protocol.WireCookie `json:"cookies"`
		}
		Expect(client.call("getCookies", protocol.SessionRequest{SessionID: opened.SessionID}, &cookies)).To(Succeed())
		Expect(cookies.Cookies).To(BeEmpty())
	})

	It("validates and carries typed eventful operation categories", func() {
		recorder := &recordingEventfulSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("eventful", protocol.EventfulRequest{
			SessionID: opened.SessionID,
			Operation: &protocol.WireEventfulOperation{Kind: "DIALOGS"},
		}, nil)).To(Succeed())
		Expect(recorder.operation.Kind).To(Equal(protocol.EventfulDialogs))

		Expect(client.call("eventful", protocol.EventfulRequest{
			SessionID: opened.SessionID,
			Operation: &protocol.WireEventfulOperation{Kind: "REQUESTS", Status: &protocol.WireExpectation{Kind: "EQUAL", ExpectedJSON: "404"}, Failed: true},
		}, nil)).To(Succeed())
		Expect(recorder.operation.Kind).To(Equal(protocol.EventfulRequests))
		Expect(recorder.operation.Status).NotTo(BeNil())
		Expect(recorder.operation.Status.Kind).To(Equal(protocol.ExpectEqual))
		Expect(recorder.operation.Failed).To(BeTrue())
	})

	It("carries page-error lifecycle reads and accepts pageError event subscriptions", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		Expect(client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "PAGE_ERRORS"}}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(protocol.LifecyclePageErrors))

		events := &eventSession{events: make(chan protocol.SessionEvent, 1)}
		server := protocol.NewServer(&fakeBackend{custom: events})
		openedValue, openErr := server.Dispatch(context.Background(), "openSession", json.RawMessage(`{}`))
		Expect(openErr).To(BeNil())
		_, subscribeErr := server.Dispatch(context.Background(), "subscribeEvents", mustJSON(protocol.SubscribeEventsRequest{SessionID: openedValue.(protocol.OpenSessionResponse).SessionID, Types: []string{"pageError"}}))
		Expect(subscribeErr).To(BeNil())
	})

	It("validates and carries screenshot capture and comparison operations", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		limit := 1024
		pixel, channel := 0.02, 8

		Expect(client.call("screenshot", protocol.ScreenshotRequest{SessionID: opened.SessionID, Operation: &protocol.WireScreenshotOperation{
			Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "ELEMENT", Locator: &protocol.WireLocator{Kind: "TEST_ID", Value: "card"}},
			Output: "BYTES", Masks: []protocol.WireLocator{{Kind: "CSS", Value: ".clock"}}, ColorScheme: "dark", MaxBytes: &limit,
		}}, nil)).To(Succeed())
		capture := recorder.lastOperation().Screenshot
		Expect(capture.Kind).To(Equal(protocol.ScreenshotCapture))
		Expect(capture.Target.Kind).To(Equal(protocol.ScreenshotElement))
		Expect(capture.Target.Locator.Kind).To(Equal(protocol.LocatorTestID))
		Expect(capture.Masks).To(HaveLen(1))
		Expect(capture.MaxBytes).To(Equal(1024))

		Expect(client.call("screenshot", protocol.ScreenshotRequest{SessionID: opened.SessionID, Operation: &protocol.WireScreenshotOperation{
			Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Frozen: true, HideCaret: true, Viewport: true,
			Clip: &protocol.WireScreenshotClip{X: 1, Y: 2, Width: 30, Height: 40},
		}}, nil)).To(Succeed())
		options := recorder.lastOperation().Screenshot
		Expect([]bool{options.Frozen, options.HideCaret, options.Viewport}).To(Equal([]bool{true, true, true}))
		Expect(options.Clip).To(Equal(&protocol.ScreenshotClip{X: 1, Y: 2, Width: 30, Height: 40}))

		Expect(client.call("screenshot", protocol.ScreenshotRequest{SessionID: opened.SessionID, Operation: &protocol.WireScreenshotOperation{
			Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "checkout/receipt", Masks: []protocol.WireLocator{{Kind: "CSS", Value: ".clock"}},
			ColorSchemes: []string{"light", "dark"}, PixelTolerance: &pixel, ChannelTolerance: &channel, MaxBytes: &limit,
		}, Poll: protocol.PollOptions{Mode: "EVENTUALLY", TimeoutMS: 500, IntervalMS: 20}}, nil)).To(Succeed())
		expect := recorder.lastOperation().Screenshot
		Expect(expect.Kind).To(Equal(protocol.ScreenshotExpect))
		Expect(expect.Name).To(Equal("checkout/receipt"))
		Expect(expect.ColorSchemes).To(Equal([]string{"light", "dark"}))
		Expect(expect.PixelTolerance).To(Equal(0.02))
		Expect(expect.ChannelTolerance).To(Equal(8))
		Expect(recorder.lastOperation().Poll.Timeout).To(Equal(500 * time.Millisecond))
	})

	It("validates and carries all-tab context diagnostic options", func() {
		recorder := &diagnosticSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		var response protocol.ContextDiagnosticsResponse
		Expect(client.call("captureContextDiagnostics", protocol.CaptureDiagnosticsRequest{
			SessionID: opened.SessionID, Purpose: "progress", Name: "slow checkout", Screenshots: true,
			Outlines: true, Width: 640, Height: 480, MaxBytes: 1024, IncludeScreenshotBytes: true,
		}, &response)).To(Succeed())
		Expect(recorder.options).To(Equal(protocol.ContextDiagnosticsOptions{
			Purpose: "progress", Name: "slow checkout", Screenshots: true, Outlines: true,
			Width: 640, Height: 480, MaxBytes: 1024, IncludeScreenshotBytes: true,
		}))
		Expect(response.Tabs).To(HaveLen(1))
		Expect(response.Tabs[0].ScreenshotBase64).To(Equal("iVBORw=="))
	})

	It("subscribes and unsubscribes typed session events", func() {
		emitted := make(chan protocol.EventEnvelope, 1)
		events := &eventSession{events: make(chan protocol.SessionEvent, 1)}
		server := protocol.NewServer(&fakeBackend{custom: events})
		server.SetEventEmitter(func(event protocol.EventEnvelope) error {
			emitted <- event
			return nil
		})
		openedValue, openErr := server.Dispatch(context.Background(), "openSession", json.RawMessage(`{}`))
		Expect(openErr).To(BeNil())
		opened := openedValue.(protocol.OpenSessionResponse)
		value, subscribeErr := server.Dispatch(context.Background(), "subscribeEvents", mustJSON(protocol.SubscribeEventsRequest{SessionID: opened.SessionID, Types: []string{"console", "warning"}}))
		Expect(subscribeErr).To(BeNil())
		subscription := value.(protocol.SubscribeEventsResponse)
		events.events <- protocol.SessionEvent{Type: "console", Generation: 2, Payload: map[string]any{"text": "ready"}}
		Eventually(emitted).Should(Receive(SatisfyAll(
			WithTransform(func(value protocol.EventEnvelope) string { return value.SubscriptionID }, Equal(subscription.SubscriptionID)),
			WithTransform(func(value protocol.EventEnvelope) uint64 { return value.Generation }, Equal(uint64(2))),
		)))
		_, unsubscribeErr := server.Dispatch(context.Background(), "unsubscribeEvents", mustJSON(protocol.UnsubscribeEventsRequest{SubscriptionID: subscription.SubscriptionID}))
		Expect(unsubscribeErr).To(BeNil())
		Expect(events.closed.Load()).To(BeTrue())
	})

	It("closes session subscriptions without deadlocking the event drain", func() {
		events := &eventSession{events: make(chan protocol.SessionEvent)}
		server := protocol.NewServer(&fakeBackend{custom: events})
		openedValue, openErr := server.Dispatch(context.Background(), "openSession", json.RawMessage(`{}`))
		Expect(openErr).To(BeNil())
		opened := openedValue.(protocol.OpenSessionResponse)
		_, subscribeErr := server.Dispatch(context.Background(), "subscribeEvents", mustJSON(protocol.SubscribeEventsRequest{SessionID: opened.SessionID, Types: []string{"console"}}))
		Expect(subscribeErr).To(BeNil())
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			_, closeErr := server.Dispatch(context.Background(), "closeSession", mustJSON(protocol.SessionRequest{SessionID: opened.SessionID}))
			Expect(closeErr).To(BeNil())
		}()
		Eventually(closed).Should(BeClosed())
		Expect(events.closed.Load()).To(BeTrue())
	})

	DescribeTable("rejects invalid context diagnostics",
		func(request protocol.CaptureDiagnosticsRequest) {
			client, cleanup := startTestServer(&fakeBackend{custom: &diagnosticSession{}})
			DeferCleanup(cleanup)
			var opened protocol.OpenSessionResponse
			Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
			request.SessionID = opened.SessionID
			err := client.call("captureContextDiagnostics", request, nil)
			Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		},
		Entry("purpose", protocol.CaptureDiagnosticsRequest{Purpose: "periodic"}),
		Entry("one-sided viewport", protocol.CaptureDiagnosticsRequest{Purpose: "failure", Width: 640}),
		Entry("negative bound", protocol.CaptureDiagnosticsRequest{Purpose: "on-demand", MaxBytes: -1}),
		Entry("oversized bound", protocol.CaptureDiagnosticsRequest{Purpose: "on-demand", MaxBytes: protocol.MaxScreenshotBytes + 1}),
	)

	maxZero, maxTooLarge := 0, protocol.MaxScreenshotBytes+1
	pixelNegative, pixelTooLarge := -0.01, 1.01
	channelNegative, channelTooLarge := -1, 256
	DescribeTable("rejects invalid screenshot requests",
		func(operation *protocol.WireScreenshotOperation, poll protocol.PollOptions) {
			client, cleanup := startTestServer(&fakeBackend{})
			DeferCleanup(cleanup)
			var opened protocol.OpenSessionResponse
			Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
			err := client.call("screenshot", protocol.ScreenshotRequest{SessionID: opened.SessionID, Operation: operation, Poll: poll}, nil)
			Expect(err).NotTo(BeNil())
			Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		},
		Entry("nil operation", nil, protocol.PollOptions{}),
		Entry("unknown kind", &protocol.WireScreenshotOperation{Kind: "NOPE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}}, protocol.PollOptions{}),
		Entry("page locator", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE", Locator: &protocol.WireLocator{Kind: "CSS", Value: "body"}}}, protocol.PollOptions{}),
		Entry("element missing locator", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "ELEMENT"}}, protocol.PollOptions{}),
		Entry("capture visual name", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x"}, protocol.PollOptions{}),
		Entry("expect output", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", Output: "BYTES"}, protocol.PollOptions{}),
		Entry("unsafe name", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "../x"}, protocol.PollOptions{}),
		Entry("absolute name", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "/x"}, protocol.PollOptions{}),
		Entry("empty name segment", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x//y"}, protocol.PollOptions{}),
		Entry("unusable name segment", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "***"}, protocol.PollOptions{}),
		Entry("invalid mask locator", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Masks: []protocol.WireLocator{{Kind: "NOPE", Value: "x"}}}, protocol.PollOptions{}),
		Entry("zero max bytes", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, MaxBytes: &maxZero}, protocol.PollOptions{}),
		Entry("max bytes above hard bound", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, MaxBytes: &maxTooLarge}, protocol.PollOptions{}),
		Entry("negative pixel tolerance", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", PixelTolerance: &pixelNegative}, protocol.PollOptions{}),
		Entry("pixel tolerance above one", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", PixelTolerance: &pixelTooLarge}, protocol.PollOptions{}),
		Entry("negative channel tolerance", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", ChannelTolerance: &channelNegative}, protocol.PollOptions{}),
		Entry("channel tolerance above 255", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", ChannelTolerance: &channelTooLarge}, protocol.PollOptions{}),
		Entry("unsupported capture scheme", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, ColorScheme: "sepia"}, protocol.PollOptions{}),
		Entry("unsupported visual scheme", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", ColorSchemes: []string{"sepia"}}, protocol.PollOptions{}),
		Entry("more than two visual schemes", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", ColorSchemes: []string{"light", "dark", "light"}}, protocol.PollOptions{}),
		Entry("duplicate schemes", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", ColorSchemes: []string{"dark", "dark"}}, protocol.PollOptions{}),
		Entry("capture comparison schemes", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, ColorSchemes: []string{"dark"}}, protocol.PollOptions{}),
		Entry("capture pixel tolerance", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, PixelTolerance: &pixelNegative}, protocol.PollOptions{}),
		Entry("capture channel tolerance", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, ChannelTolerance: &channelNegative}, protocol.PollOptions{}),
		Entry("expect capture scheme", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", ColorScheme: "dark"}, protocol.PollOptions{}),
		Entry("capture animated", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Animated: true}, protocol.PollOptions{}),
		Entry("element clip", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "ELEMENT", Locator: &protocol.WireLocator{Kind: "CSS", Value: "body"}}, Clip: &protocol.WireScreenshotClip{Width: 1, Height: 1}}, protocol.PollOptions{}),
		Entry("empty clip", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Clip: &protocol.WireScreenshotClip{Width: 0, Height: 1}}, protocol.PollOptions{}),
		Entry("negative clip origin", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Clip: &protocol.WireScreenshotClip{X: -1, Width: 1, Height: 1}}, protocol.PollOptions{}),
		Entry("expect frozen", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", Frozen: true}, protocol.PollOptions{}),
		Entry("expect viewport", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", Viewport: true}, protocol.PollOptions{}),
		Entry("expect clip", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x", Clip: &protocol.WireScreenshotClip{Width: 1, Height: 1}}, protocol.PollOptions{}),
		Entry("raw poll mode", &protocol.WireScreenshotOperation{Kind: "CAPTURE", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}}, protocol.PollOptions{Mode: "EVENTUALLY"}),
		Entry("visual consistently", &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "x"}, protocol.PollOptions{Mode: "CONSISTENTLY"}),
	)

	It("preserves a visual result on fatal screenshot errors", func() {
		visual := &protocol.WireVisualResult{Match: false, AttemptCount: 1, Warnings: []string{"clipped"}, Schemes: []protocol.WireVisualSchemeResult{{Status: "missing", BaselinePath: "/baselines/card.png", ActualPath: "/artifacts/card.actual.png"}}}
		backend := &fakeBackend{session: &fakeSession{result: protocol.Result{Visual: visual}, executeErr: protocol.NewError(protocol.CodeVisualBaseline, "missing baseline")}}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		err := client.call("screenshot", protocol.ScreenshotRequest{SessionID: opened.SessionID, Operation: &protocol.WireScreenshotOperation{Kind: "EXPECT", Target: protocol.WireScreenshotTarget{Kind: "PAGE"}, Name: "card"}}, nil)

		Expect(err.Code).To(Equal(protocol.CodeVisualBaseline))
		Expect(err.Diagnostics).NotTo(BeNil())
		Expect(err.Diagnostics.Visual).To(Equal(visual))
	})

	It("validates and carries lifecycle operation categories", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("lifecycle", protocol.LifecycleRequest{
			SessionID:   opened.SessionID,
			Operation:   &protocol.WireLifecycleOperation{Kind: "STORAGE_GET", Area: "localStorage", Key: "ready"},
			Expectation: &protocol.WireExpectation{Kind: "EQUAL", ExpectedJSON: `true`},
			Poll:        protocol.PollOptions{Mode: "EVENTUALLY", TimeoutMS: 250},
		}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(protocol.LifecycleStorageGet))
		Expect(recorder.lastOperation().Lifecycle.Key).To(Equal("ready"))
		Expect(recorder.lastOperation().Poll.Timeout).To(Equal(250 * time.Millisecond))

		Expect(client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "SET_DEVICE_METRICS", Device: &protocol.WireDeviceMetrics{Width: 390, Height: 844, DeviceScaleFactor: 3, Mobile: true, Touch: true, Landscape: true}}}, nil)).To(Succeed())
		device := recorder.lastOperation().Lifecycle
		Expect([]any{device.Kind, device.Width, device.Height, device.DeviceScaleFactor, device.Mobile, device.Touch, device.Landscape}).To(Equal([]any{protocol.LifecycleSetDeviceMetrics, 390, 844, 3.0, true, true, true}))
		Expect(client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "SET_USER_AGENT", UserAgent: "BilobaPhone/1.0"}}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(protocol.LifecycleSetUserAgent))
		Expect(recorder.lastOperation().Lifecycle.UserAgent).To(Equal("BilobaPhone/1.0"))
		Expect(client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "CLEAR_USER_AGENT"}}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(protocol.LifecycleClearUserAgent))

		err := client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "STORAGE_GET", Area: "indexedDB"}}, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		err = client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "RAW_CDP"}}, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		err = client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "SET_PERMISSIONS", Permissions: map[string]string{"not-a-cdp-permission": "granted"}}}, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		err = client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "SET_PERMISSIONS", Permissions: map[string]string{"clipboard-read": "sometimes"}}}, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		Expect(client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "SET_PERMISSIONS", Permissions: map[string]string{"camera": "granted", "microphone": "denied"}}}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Permissions).To(Equal(map[string]string{"camera": "granted", "microphone": "denied"}))
		err = client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: "SET_PERMISSIONS", Permissions: map[string]string{"videoCapture": "granted"}}}, nil)
		Expect(err.Message).To(ContainSubstring("unsupported permission videoCapture"), "Chrome rejects CDP's internal names")
	})

	It("carries the page-clock operations and their arguments", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		lifecycle := func(kind string, clock *protocol.WireClockOperation) *protocol.ProtocolError {
			return client.call("lifecycle", protocol.LifecycleRequest{SessionID: opened.SessionID, Operation: &protocol.WireLifecycleOperation{Kind: kind, Clock: clock}}, nil)
		}
		ms := func(value int64) *int64 { return &value }
		t0 := time.Date(2024, 2, 2, 8, 0, 0, 0, time.UTC)

		for kind, expected := range map[string]protocol.LifecycleOperationKind{"INSTALL_CLOCK": protocol.LifecycleInstallClock, "PAUSE_CLOCK_AT": protocol.LifecyclePauseClockAt, "SET_CLOCK_FIXED_TIME": protocol.LifecycleSetClockFixedTime, "SET_CLOCK_SYSTEM_TIME": protocol.LifecycleSetClockSystemTime} {
			Expect(lifecycle(kind, &protocol.WireClockOperation{TimeMs: ms(t0.UnixMilli())})).To(Succeed())
			Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(expected))
			Expect(recorder.lastOperation().Lifecycle.ClockTime).To(Equal(t0))
			Expect(lifecycle(kind, nil).Message).To(ContainSubstring("clock.timeMs is required"))
		}
		Expect(lifecycle("INSTALL_CLOCK", &protocol.WireClockOperation{TimeMs: ms(0)})).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.ClockTime).To(Equal(time.Unix(0, 0).UTC()), "the epoch is a time, not a missing one")

		Expect(lifecycle("RUN_CLOCK_FOR", &protocol.WireClockOperation{DurationMs: ms(1500), TimeoutMs: 20_000})).To(Succeed())
		run := recorder.lastOperation().Lifecycle
		Expect([]any{run.Kind, run.ClockDuration, run.ClockTimeout}).To(Equal([]any{protocol.LifecycleRunClockFor, 1500 * time.Millisecond, 20 * time.Second}))
		Expect(lifecycle("FAST_FORWARD_CLOCK", &protocol.WireClockOperation{DurationMs: ms(0)})).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(protocol.LifecycleFastForwardClock))
		Expect(lifecycle("RESUME_CLOCK", nil)).To(Succeed())
		Expect(recorder.lastOperation().Lifecycle.Kind).To(Equal(protocol.LifecycleResumeClock))

		Expect(lifecycle("FAST_FORWARD_CLOCK", nil).Code).To(Equal(protocol.CodeInvalidArgument))
		Expect(lifecycle("RUN_CLOCK_FOR", &protocol.WireClockOperation{DurationMs: ms(-1)}).Message).To(ContainSubstring("clock.durationMs must be a non-negative number of milliseconds"))
		Expect(lifecycle("RUN_CLOCK_FOR", &protocol.WireClockOperation{DurationMs: ms(1), TimeoutMs: -1}).Message).To(ContainSubstring("clock.timeoutMs must not be negative"))
	})

	It("registers discovered handles once and invalidates context siblings on prepare", func() {
		child := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "child", OpenerID: "root"}}
		root := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "root", OwnsContext: true}, tabs: []protocol.Session{child}}
		client, cleanup := startTestServer(&fakeBackend{custom: root})
		DeferCleanup(cleanup)

		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		Expect(opened.ContextID).To(Equal("context-a"))
		var first, second protocol.HandleListResponse
		Expect(client.call("listTabs", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &first)).To(Succeed())
		Expect(client.call("listTabs", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &second)).To(Succeed())
		Expect(first.Handles).To(HaveLen(1))
		Expect(second.Handles[0].SessionID).To(Equal(first.Handles[0].SessionID))
		Expect(child.closed).To(Equal(0), "a duplicate tab wrapper refers to the published shared backend handle")

		var prepared protocol.InvalidationResponse
		Expect(client.call("prepareSession", protocol.SessionRequest{SessionID: opened.SessionID}, &prepared)).To(Succeed())
		Expect(prepared.InvalidatedSessionIDs).To(ConsistOf(first.Handles[0].SessionID))
		err := client.call("prepareSession", protocol.SessionRequest{SessionID: first.Handles[0].SessionID}, nil)
		Expect(err.Code).To(Equal(protocol.CodeTargetNotFound))
	})

	It("keeps same-target frame documents distinct", func() {
		first := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "tab", FrameID: "frame-a", DocumentID: "loader-a", Frame: true, URL: "https://child.test/a"}}
		second := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "tab", FrameID: "frame-b", DocumentID: "loader-b", Frame: true, URL: "https://child.test/b"}}
		root := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "tab", OwnsContext: true}, frames: []protocol.Session{first, second}}
		client, cleanup := startTestServer(&fakeBackend{custom: root})
		DeferCleanup(cleanup)

		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		var handles protocol.HandleListResponse
		Expect(client.call("listFrames", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &handles)).To(Succeed())
		Expect(handles.Handles).To(HaveLen(2))
		Expect(handles.Handles[0].SessionID).NotTo(Equal(handles.Handles[1].SessionID))
		Expect(handles.Handles[0].FrameID).To(Equal("frame-a"))

		replacement := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "tab", FrameID: "frame-a", DocumentID: "loader-replaced", Frame: true, URL: "https://child.test/replaced"}}
		root.frames = []protocol.Session{replacement}
		var replaced protocol.HandleListResponse
		Expect(client.call("listFrames", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &replaced)).To(Succeed())
		Expect(replaced.Handles).To(HaveLen(1))
		Expect(replaced.Handles[0].SessionID).NotTo(Equal(handles.Handles[0].SessionID))
	})

	It("closes a redundant fresh backend handle without closing the published frame", func() {
		metadata := protocol.SessionMetadata{ContextID: "context-a", TargetID: "tab", FrameID: "frame-a", DocumentID: "loader-a", Frame: true, URL: "https://child.test/a"}
		first := &discoverableSession{metadata: metadata}
		root := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "tab", OwnsContext: true}, frames: []protocol.Session{first}}
		client, cleanup := startTestServer(&fakeBackend{custom: root})
		DeferCleanup(cleanup)

		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		var firstList protocol.HandleListResponse
		Expect(client.call("listFrames", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &firstList)).To(Succeed())

		second := &discoverableSession{metadata: metadata}
		root.frames = []protocol.Session{second}
		var secondList protocol.HandleListResponse
		Expect(client.call("listFrames", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &secondList)).To(Succeed())
		Expect(secondList.Handles[0].SessionID).To(Equal(firstList.Handles[0].SessionID))
		Expect(first.closed).To(Equal(0))
		Expect(second.closed).To(Equal(1))
	})

	It("keeps an owning session live when a discovered child closes and rejects prepare on the child", func() {
		child := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "child", OpenerID: "root"}}
		root := &discoverableSession{metadata: protocol.SessionMetadata{ContextID: "context-a", TargetID: "root", OwnsContext: true}, tabs: []protocol.Session{child}}
		client, cleanup := startTestServer(&fakeBackend{custom: root})
		DeferCleanup(cleanup)

		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		var handles protocol.HandleListResponse
		Expect(client.call("listTabs", protocol.ListHandlesRequest{SessionID: opened.SessionID}, &handles)).To(Succeed())
		Expect(handles.Handles).To(HaveLen(1))

		err := client.call("prepareSession", protocol.SessionRequest{SessionID: handles.Handles[0].SessionID}, nil)
		Expect(err).NotTo(BeNil())
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		Expect(client.call("closeSession", protocol.SessionRequest{SessionID: handles.Handles[0].SessionID}, nil)).To(Succeed())
		Expect(client.call("prepareSession", protocol.SessionRequest{SessionID: opened.SessionID}, nil)).To(Succeed())
	})

	// `invoke` is what makes an expression's meaning explicit on the wire: without it the daemon has
	// to guess from the argument count, and the same string means two different things.
	It("carries an explicit invoke flag through to the session", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("evaluate", json.RawMessage(`{"sessionId":"`+opened.SessionID+`","expression":"(a) => a + 1","argumentsJson":"[]","invoke":true}`), nil)).To(BeNil())
		Expect(recorder.lastOperation().Invoke).To(HaveValue(BeTrue()))

		Expect(client.call("evaluate", protocol.EvaluateRequest{SessionID: opened.SessionID, Expression: "document.title", ArgumentsJSON: "[]"}, nil)).To(BeNil())
		Expect(recorder.lastOperation().Invoke).To(BeNil(), "a client that says nothing must stay distinguishable from one that says false")
	})

	It("propagates request deadlines to the session", func() {
		backend := &fakeBackend{session: &fakeSession{blockNavigate: true, cancelled: make(chan struct{})}}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		err := client.callWithTimeout("navigate", protocol.NavigateRequest{SessionID: opened.SessionID, URL: "https://example.test"}, 25, nil)
		Expect(err.Code).To(Equal(protocol.CodeTimeout))
		Eventually(backend.session.cancelled).Should(BeClosed())
	})

	It("cancels an in-flight request explicitly", func() {
		backend := &fakeBackend{session: &fakeSession{blockNavigate: true, cancelled: make(chan struct{})}}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		requestID, response := client.begin("navigate", protocol.NavigateRequest{SessionID: opened.SessionID, URL: "https://example.test"}, 0)
		Eventually(backend.session.started).Should(BeClosed())
		client.cancel(requestID)
		protocolResponse := <-response
		Expect(protocolResponse.Error.Code).To(Equal(protocol.CodeCancelled))
		Eventually(backend.session.cancelled).Should(BeClosed())
	})

	It("reports many internal poll attempts from one request", func() {
		backend := &fakeBackend{session: &fakeSession{result: protocol.Result{
			Matched: true, ObservedJSON: `"ready"`, Attempts: 3,
			Trajectory: []protocol.Observation{{Attempt: 1}, {Attempt: 2}, {Attempt: 3}},
		}}}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		var result protocol.OperationResult
		Expect(client.call("assert", protocol.AssertRequest{
			SessionID: opened.SessionID,
			Assertion: &protocol.WireAssertion{Kind: "TEXT", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#status"}, ExpectedString: "ready"},
		}, &result)).To(Succeed())
		Expect(result.AttemptCount).To(Equal(uint32(3)))
		Expect(result.Trajectory).To(HaveLen(3))
		Expect(result.RPCRequestCount).To(Equal(uint32(1)))
		Expect(result.RPCResponseCount).To(Equal(uint32(1)))
	})

	It("carries composed locators without flattening their structure", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator: &protocol.WireLocator{
				Kind: "CSS", Value: ".row", Nth: 1, NthSet: true,
				Within:  &protocol.WireLocator{Kind: "TEST_ID", Value: "results"},
				Filters: []protocol.WireLocatorFilter{{Kind: "CONTAINS_TEXT", Value: "Ada", Match: "CONTAINS"}},
			},
		}, nil)).To(Succeed())

		locator := recorder.lastOperation().Locator
		Expect(locator.NthSet).To(BeTrue())
		Expect(locator.Nth).To(Equal(1))
		Expect(locator.Within).NotTo(BeNil())
		Expect(locator.Within.Kind).To(Equal(protocol.LocatorTestID))
		Expect(locator.Filters).To(HaveLen(1))
		Expect(locator.Filters[0].Kind).To(Equal(protocol.LocatorFilterContainsText))
		Expect(locator.Filters[0].Value).To(Equal("Ada"))
	})

	It("carries attribute filters, telling an empty value from none", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator: &protocol.WireLocator{
				Kind: "CSS", Value: "a",
				Filters: []protocol.WireLocatorFilter{
					{Kind: "HAS_ATTRIBUTE", Name: "target"},
					{Kind: "HAS_ATTRIBUTE", Name: "target", ValueSet: true, Negate: true},
				},
			},
		}, nil)).To(Succeed())

		filters := recorder.lastOperation().Locator.Filters
		Expect(filters).To(HaveLen(2))
		Expect(filters[0].Kind).To(Equal(protocol.LocatorFilterHasAttribute))
		Expect(filters[0].Name).To(Equal("target"))
		Expect(filters[0].ValueSet).To(BeFalse())
		Expect(filters[0].Negate).To(BeFalse())
		Expect(filters[1].ValueSet).To(BeTrue())
		Expect(filters[1].Value).To(Equal(""))
		Expect(filters[1].Negate).To(BeTrue())

		err := client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "CSS", Value: "a", Filters: []protocol.WireLocatorFilter{{Kind: "HAS_ATTRIBUTE"}}},
		}, nil)
		Expect(err).To(MatchError(ContainSubstring("HavingAttribute requires an attribute name")))
	})

	It("carries a pseudo-element name and rejects one that does not start with ::", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "CSS", Value: "#card", PseudoElement: "::before", PseudoElementSet: true},
		}, nil)).To(Succeed())
		locator := recorder.lastOperation().Locator
		Expect(locator.PseudoElement).To(Equal("::before"))
		Expect(locator.PseudoElementSet).To(BeTrue())

		for _, name := range []string{"before", ":before", ""} {
			err := client.call("click", protocol.LocatorRequest{
				SessionID: opened.SessionID,
				Locator:   &protocol.WireLocator{Kind: "CSS", Value: "#card", PseudoElement: name, PseudoElementSet: true},
			}, nil)
			Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(`PseudoElement requires a name starting with "::", got %q`, name))))
		}

		err := client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "CSS", Value: "a", Within: &protocol.WireLocator{Kind: "CSS", Value: "nav", PseudoElement: "before", PseudoElementSet: true}},
		}, nil)
		Expect(err).To(MatchError(ContainSubstring(`PseudoElement requires a name starting with "::"`)), "a nested locator is checked too")
	})

	It("carries visibility filters, negated or not", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator: &protocol.WireLocator{
				Kind: "CSS", Value: "button",
				Filters: []protocol.WireLocatorFilter{{Kind: "VISIBLE"}, {Kind: "VISIBLE", Negate: true}},
			},
		}, nil)).To(Succeed())

		filters := recorder.lastOperation().Locator.Filters
		Expect(filters).To(HaveLen(2))
		Expect(filters[0].Kind).To(Equal(protocol.LocatorFilterVisible))
		Expect(filters[0].Negate).To(BeFalse())
		Expect(filters[1].Kind).To(Equal(protocol.LocatorFilterVisible))
		Expect(filters[1].Negate).To(BeTrue())
	})

	It("carries XPath locators as typed selectors", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "XPATH", Value: `//button[text()="Save"]`},
		}, nil)).To(Succeed())

		locator := recorder.lastOperation().Locator
		Expect(locator.Kind).To(Equal(protocol.LocatorXPath))
		Expect(locator.Value).To(Equal(`//button[text()="Save"]`))
	})

	It("carries every extended semantic locator as a typed selector", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		for _, kind := range []string{"LABEL", "PLACEHOLDER", "ALT_TEXT", "TITLE"} {
			Expect(client.call("click", protocol.LocatorRequest{
				SessionID: opened.SessionID,
				Locator:   &protocol.WireLocator{Kind: kind, Value: "Ada", Match: "CONTAINS"},
			}, nil)).To(Succeed(), kind)
			Expect(recorder.lastOperation().Locator.Value).To(Equal("Ada"))
			Expect(recorder.lastOperation().Locator.Match).To(Equal(protocol.MatchContains))
		}
	})

	It("accepts a typed DOM operation and rejects unknown DOM kinds", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		request := json.RawMessage(`{"sessionId":"` + opened.SessionID + `","operation":{"kind":"TEXT","locator":{"kind":"CSS","value":"#status"},"textMode":"TEXT_CONTENT"},"expectation":{"kind":"EQUAL","expectedJson":"\"ready\""}}`)
		Expect(client.call("dom", request, nil)).To(Succeed())
		collection := json.RawMessage(`{"sessionId":"` + opened.SessionID + `","operation":{"kind":"CLASSES_FOR_EACH","locator":{"kind":"CSS","value":".row"},"every":true},"expectation":{"kind":"CONTAINS","expectedJson":"\"ready\""}}`)
		Expect(client.call("dom", collection, nil)).To(Succeed())
		Expect(recorder.lastOperation().DOM.Every).To(BeTrue())

		invalid := json.RawMessage(`{"sessionId":"` + opened.SessionID + `","operation":{"kind":"RAW_HANDLER","locator":{"kind":"CSS","value":"#status"}}}`)
		err := client.call("dom", invalid, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		Expect(err.Message).To(ContainSubstring("unsupported DOM operation"))
		invalidEvery := json.RawMessage(`{"sessionId":"` + opened.SessionID + `","operation":{"kind":"TEXT","locator":{"kind":"CSS","value":"#status"},"textMode":"INNER_TEXT","every":true}}`)
		err = client.call("dom", invalidEvery, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		Expect(err.Message).To(ContainSubstring("every is only valid"))
	})

	It("carries pointer operations and rejects malformed ones", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		dom := func(operation protocol.WireDOMOperation) *protocol.ProtocolError {
			return client.call("dom", protocol.DOMRequest{SessionID: opened.SessionID, Operation: &operation}, nil)
		}

		Expect(dom(protocol.WireDOMOperation{Kind: "POINTER_MOVE", PointerID: 3, PointerType: "pen", Point: &protocol.WirePoint{X: 12, Y: 34}})).To(Succeed())
		operation := recorder.lastOperation().DOM
		Expect([]any{operation.Kind, operation.PointerID, operation.PointerType, operation.PointX, operation.PointY}).To(Equal([]any{protocol.DOMPointerMove, 3, "pen", 12.0, 34.0}))
		Expect(dom(protocol.WireDOMOperation{Kind: "POINTER_MOVE_TO_ELEMENT", PointerID: 3, PointerType: "pen", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#track"}, Offset: &protocol.WirePoint{X: 0, Y: 10}})).To(Succeed())
		operation = recorder.lastOperation().DOM
		Expect([]any{operation.Kind, operation.Locator.Value, operation.HasOffset, operation.OffsetY}).To(Equal([]any{protocol.DOMPointerMoveToElement, "#track", true, 10.0}))
		Expect(dom(protocol.WireDOMOperation{Kind: "POINTER_DOWN", PointerID: 1, PointerType: "mouse"})).To(Succeed())
		Expect(recorder.lastOperation().DOM.Kind).To(Equal(protocol.DOMPointerDown))
		Expect(dom(protocol.WireDOMOperation{Kind: "POINTER_UP", PointerID: 1, PointerType: "mouse"})).To(Succeed())
		Expect(recorder.lastOperation().DOM.Kind).To(Equal(protocol.DOMPointerUp))
		Expect(dom(protocol.WireDOMOperation{Kind: "BOUNDING_BOXES", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, Targets: []protocol.WireLocator{{Kind: "CSS", Value: "#b"}, {Kind: "CSS", Value: "#c"}}, AllMatches: []int{0, 2}})).To(Succeed())
		operation = recorder.lastOperation().DOM
		Expect([]any{operation.Kind, operation.Locator.Value, len(operation.Targets), operation.Targets[1].Value, operation.AllMatches}).To(Equal([]any{protocol.DOMBoundingBoxes, "#a", 2, "#c", []int{0, 2}}))
		Expect(dom(protocol.WireDOMOperation{Kind: "BOUNDING_BOXES", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a", AllowZeroSize: true}, Targets: []protocol.WireLocator{{Kind: "CSS", Value: "#b"}}, AllMatches: []int{0, 1}, AllMatchesAllowNone: []int{1}, AllMatchesSkipZeroSize: []int{0, 1}})).To(Succeed())
		operation = recorder.lastOperation().DOM
		Expect([]any{operation.Locator.AllowZeroSize, operation.Targets[0].AllowZeroSize, operation.AllMatchesAllowNone, operation.AllMatchesSkipZeroSize}).To(Equal([]any{true, false, []int{1}, []int{0, 1}}))

		Expect(dom(protocol.WireDOMOperation{Kind: "SAME_COMPUTED_STYLE", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, Target: &protocol.WireLocator{Kind: "CSS", Value: "#b"}, Names: []protocol.WireNameSpec{{Name: "font-size"}, {Name: "--tone"}}, OtherNames: []string{"font-size", "--c"}})).To(Succeed())
		operation = recorder.lastOperation().DOM
		Expect([]any{operation.Kind, operation.Target.Value, len(operation.Names), operation.Names[1].Name, operation.OtherNames}).To(Equal([]any{protocol.DOMSameComputedStyle, "#b", 2, "--tone", []string{"font-size", "--c"}}))

		for _, invalid := range []struct {
			operation protocol.WireDOMOperation
			message   string
		}{
			{protocol.WireDOMOperation{Kind: "POINTER_DOWN", PointerType: "mouse"}, "positive pointerId"},
			{protocol.WireDOMOperation{Kind: "SAME_COMPUTED_STYLE", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, Target: &protocol.WireLocator{Kind: "CSS", Value: "#b"}}, "requires names"},
			{protocol.WireDOMOperation{Kind: "SAME_COMPUTED_STYLE", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, Target: &protocol.WireLocator{Kind: "CSS", Value: "#b"}, Names: []protocol.WireNameSpec{{Name: "color"}}, OtherNames: []string{"--a", "--b"}}, "otherNames pairs one-to-one"},
			{protocol.WireDOMOperation{Kind: "POINTER_DOWN", PointerID: 1, PointerType: "touch"}, `pointerType must be "mouse" or "pen"`},
			{protocol.WireDOMOperation{Kind: "POINTER_MOVE", PointerID: 1, PointerType: "mouse"}, "POINTER_MOVE requires a point"},
			{protocol.WireDOMOperation{Kind: "POINTER_MOVE_TO_ELEMENT", PointerID: 1, PointerType: "mouse"}, "locator"},
			{protocol.WireDOMOperation{Kind: "HOVER", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#x"}, PointerID: 1}, "only valid for pointer operations"},
			{protocol.WireDOMOperation{Kind: "HOVER", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#x"}, Targets: []protocol.WireLocator{{Kind: "CSS", Value: "#y"}}}, "targets are only valid for BOUNDING_BOXES"},
			{protocol.WireDOMOperation{Kind: "BOUNDING_BOXES", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, AllMatches: []int{1}}, "allMatches names slots"},
			{protocol.WireDOMOperation{Kind: "BOUNDING_BOXES", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, AllMatchesAllowNone: []int{0}}, "name slots listed in allMatches"},
			{protocol.WireDOMOperation{Kind: "BOUNDING_BOXES", Locator: &protocol.WireLocator{Kind: "CSS", Value: "#a"}, Targets: []protocol.WireLocator{{Kind: "CSS", Value: "#b"}}, AllMatches: []int{0}, AllMatchesSkipZeroSize: []int{1}}, "name slots listed in allMatches"},
		} {
			err := dom(invalid.operation)
			Expect(err).NotTo(BeNil())
			Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
			Expect(err.Message).To(ContainSubstring(invalid.message))
		}
	})

	It("carries screencast operations", func() {
		recorder := &recordingEventfulSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		eventful := func(operation protocol.WireEventfulOperation) *protocol.ProtocolError {
			return client.call("eventful", protocol.EventfulRequest{SessionID: opened.SessionID, Operation: &operation}, nil)
		}

		Expect(eventful(protocol.WireEventfulOperation{Kind: "START_SCREENCAST", Screencast: &protocol.WireScreencastOptions{Format: "png", Quality: 80, MaxWidth: 400, MaxHeight: 300, EveryNthFrame: 2}})).To(Succeed())
		Expect(recorder.operation.Kind).To(Equal(protocol.EventfulStartScreencast))
		Expect(recorder.operation.Screencast).To(Equal(protocol.WireScreencastOptions{Format: "png", Quality: 80, MaxWidth: 400, MaxHeight: 300, EveryNthFrame: 2}))
		Expect(eventful(protocol.WireEventfulOperation{Kind: "STOP_SCREENCAST", ID: "rec-1"})).To(Succeed())
		Expect([]any{recorder.operation.Kind, recorder.operation.ID}).To(Equal([]any{protocol.EventfulStopScreencast, "rec-1"}))
		Expect(eventful(protocol.WireEventfulOperation{Kind: "SCREENCAST_FRAMES", ID: "rec-1", Offset: 40})).To(Succeed())
		Expect([]any{recorder.operation.Kind, recorder.operation.Offset}).To(Equal([]any{protocol.EventfulScreencastFrames, 40}))

		Expect(eventful(protocol.WireEventfulOperation{Kind: "STOP_SCREENCAST"}).Message).To(ContainSubstring("screencast id is required"))
		Expect(eventful(protocol.WireEventfulOperation{Kind: "SCREENCAST_FRAMES", ID: "rec-1", Offset: -1}).Message).To(ContainSubstring("offset must not be negative"))
	})

	It("rejects invalid semantic locator refinements at the protocol boundary", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		for _, locator := range []*protocol.WireLocator{
			{Kind: "ROLE", Role: "heading", Level: -1, LevelSet: true},
			{Kind: "ROLE", Role: "checkbox", States: []string{"unknown"}},
		} {
			err := client.call("click", protocol.LocatorRequest{SessionID: opened.SessionID, Locator: locator}, nil)
			Expect(err).To(MatchError(ContainSubstring("invalid locator refinement")))
		}
	})

	It("carries typed matcher trees and consistency polling", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("assert", protocol.AssertRequest{
			SessionID: opened.SessionID,
			Assertion: &protocol.WireAssertion{
				Kind:     "PROPERTY",
				Locator:  &protocol.WireLocator{Kind: "TEST_ID", Value: "status"},
				Property: "textContent",
				Expectation: &protocol.WireExpectation{Kind: "ALL", Children: []*protocol.WireExpectation{
					{Kind: "CONTAINS", ExpectedJSON: `"ready"`},
					{Kind: "NOT", Children: []*protocol.WireExpectation{{Kind: "EMPTY"}}},
				}},
			},
			Poll: protocol.PollOptions{Mode: "CONSISTENTLY", TimeoutMS: 50},
		}, nil)).To(Succeed())

		operation := recorder.lastOperation()
		Expect(operation.Poll.Mode).To(Equal(protocol.PollConsistently))
		Expect(operation.Assertion.Kind).To(Equal(protocol.AssertionProperty))
		Expect(operation.Assertion.Property).To(Equal("textContent"))
		Expect(operation.Assertion.Expectation.Kind).To(Equal(protocol.ExpectAll))
		Expect(operation.Assertion.Expectation.Children).To(HaveLen(2))
		Expect(operation.Assertion.Expectation.Children[1].Kind).To(Equal(protocol.ExpectNot))
	})

	It("carries a typed request observation assertion", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("assert", protocol.AssertRequest{
			SessionID: opened.SessionID,
			Assertion: &protocol.WireAssertion{
				Kind: "REQUEST", Method: "POST",
				Expectation: &protocol.WireExpectation{Kind: "SUFFIX", ExpectedJSON: `"/saved"`},
			},
		}, nil)).To(Succeed())

		operation := recorder.lastOperation()
		Expect(operation.Assertion.Kind).To(Equal(protocol.AssertionRequest))
		Expect(operation.Assertion.Method).To(Equal("POST"))
		Expect(operation.Assertion.Expectation.Kind).To(Equal(protocol.ExpectSuffix))
	})

	It("carries response hold lifecycle operations", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("holdResponse", protocol.HoldResponseRequest{
			SessionID:   opened.SessionID,
			Expectation: &protocol.WireExpectation{Kind: "SUFFIX", ExpectedJSON: `"/save"`},
		}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Kind).To(Equal(protocol.OperationHoldResponse))

		Expect(client.call("awaitResponseHold", protocol.ResponseHoldRequest{SessionID: opened.SessionID, HoldID: "hold-1"}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Kind).To(Equal(protocol.OperationAwaitResponseHold))
		Expect(client.call("releaseResponseHold", protocol.ResponseHoldRequest{SessionID: opened.SessionID, HoldID: "hold-1"}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Kind).To(Equal(protocol.OperationReleaseResponseHold))
	})

	It("carries realistic pointer and keyboard actions", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("click", protocol.LocatorRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "TEST_ID", Value: "save"},
			Realistic: true,
		}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Realistic).To(BeTrue())

		Expect(client.call("type", protocol.TypeRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "TEST_ID", Value: "name"},
			Keys:      "Ada",
			Realistic: true,
		}, nil)).To(Succeed())
		operation := recorder.lastOperation()
		Expect(operation.Kind).To(Equal(protocol.OperationType))
		Expect(operation.Keys).To(Equal("Ada"))
		Expect(operation.Realistic).To(BeTrue())

		Expect(client.call("sendKeys", protocol.SendKeysRequest{SessionID: opened.SessionID, Keys: "\x1b"}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Kind).To(Equal(protocol.OperationSendKeys))

		Expect(client.call("dragTo", protocol.DragToRequest{
			SessionID: opened.SessionID,
			Source:    &protocol.WireLocator{Kind: "TEST_ID", Value: "card"},
			Target:    &protocol.WireLocator{Kind: "TEST_ID", Value: "column"},
		}, nil)).To(Succeed())
		operation = recorder.lastOperation()
		Expect(operation.Kind).To(Equal(protocol.OperationDragTo))
		Expect(operation.Locator.Value).To(Equal("card"))
		Expect(operation.Target.Value).To(Equal("column"))
	})

	It("carries async evaluation, viewport, and upload operations", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		Expect(client.call("evaluate", protocol.EvaluateRequest{
			SessionID: opened.SessionID, Expression: "Promise.resolve(1)", AwaitPromise: true,
		}, nil)).To(Succeed())
		Expect(recorder.lastOperation().AwaitPromise).To(BeTrue())

		Expect(client.call("setWindowSize", protocol.SetWindowSizeRequest{
			SessionID: opened.SessionID, Width: 375, Height: 812,
		}, nil)).To(Succeed())
		operation := recorder.lastOperation()
		Expect(operation.Kind).To(Equal(protocol.OperationSetWindowSize))
		Expect(operation.Width).To(Equal(375))
		Expect(operation.Height).To(Equal(812))

		Expect(client.call("setUpload", protocol.SetUploadRequest{
			SessionID: opened.SessionID,
			Locator:   &protocol.WireLocator{Kind: "TEST_ID", Value: "upload"},
			Paths:     []string{"/tmp/avatar.txt"},
		}, nil)).To(Succeed())
		operation = recorder.lastOperation()
		Expect(operation.Kind).To(Equal(protocol.OperationSetUpload))
		Expect(operation.Paths).To(Equal([]string{"/tmp/avatar.txt"}))
	})

	It("opens sibling tabs and carries target lifecycle operations", func() {
		recorder := &recordingSession{}
		client, cleanup := startTestServer(&fakeBackend{custom: recorder})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())

		var sibling protocol.OpenSessionResponse
		Expect(client.call("newTab", protocol.SessionRequest{SessionID: opened.SessionID}, &sibling)).To(Succeed())
		Expect(sibling.SessionID).NotTo(BeEmpty())
		Expect(recorder.newTabCalls).To(Equal(1))

		Expect(client.call("addInitScript", protocol.AddInitScriptRequest{
			SessionID: sibling.SessionID, Script: "window.ready = true",
		}, nil)).To(Succeed())
		operation := recorder.lastOperation()
		Expect(operation.Kind).To(Equal(protocol.OperationAddInitScript))
		Expect(operation.Expression).To(Equal("window.ready = true"))

		Expect(client.call("activate", protocol.SessionRequest{SessionID: sibling.SessionID}, nil)).To(Succeed())
		Expect(recorder.lastOperation().Kind).To(Equal(protocol.OperationActivate))
	})

	It("preserves a structured backend error", func() {
		backend := &fakeBackend{session: &fakeSession{executeErr: protocol.NewError(protocol.CodeInvalidArgument, "bad value")}}
		client, cleanup := startTestServer(backend)
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		err := client.call("navigate", protocol.NavigateRequest{SessionID: opened.SessionID, URL: "https://example.test"}, nil)
		Expect(err.Code).To(Equal(protocol.CodeInvalidArgument))
		Expect(err.Message).To(Equal("bad value"))
	})

	It("serializes commands within a session", func() {
		blocking := &blockingSession{entered: make(chan string, 2), release: make(chan struct{}, 2)}
		client, cleanup := startTestServer(&fakeBackend{custom: blocking})
		DeferCleanup(cleanup)
		var opened protocol.OpenSessionResponse
		Expect(client.call("openSession", struct{}{}, &opened)).To(Succeed())
		results := make(chan error, 2)
		for _, destination := range []string{"https://example.test/first", "https://example.test/second"} {
			go func(destination string) {
				results <- client.call("navigate", protocol.NavigateRequest{SessionID: opened.SessionID, URL: destination}, nil)
			}(destination)
		}

		Eventually(blocking.entered).Should(Receive())
		Consistently(blocking.entered, 50*time.Millisecond).ShouldNot(Receive())
		blocking.release <- struct{}{}
		Eventually(results).Should(Receive(Succeed()))
		Eventually(blocking.entered).Should(Receive())
		blocking.release <- struct{}{}
		Eventually(results).Should(Receive(Succeed()))
		Expect(blocking.maxActive).To(Equal(1))
	})
})

type testClient struct {
	connection net.Conn
	writer     *protocol.FramedWriter
	nextID     atomic.Uint64
	mu         sync.Mutex
	pending    map[uint64]chan protocol.Response
}

func startTestServer(backend protocol.Backend) (*testClient, func()) {
	clientConnection, serverConnection := net.Pipe()
	server := protocol.NewServer(backend)
	client := &testClient{connection: clientConnection, writer: protocol.NewFramedWriter(clientConnection), pending: map[uint64]chan protocol.Response{}}
	go func() { _ = protocol.ServeStdio(context.Background(), server, serverConnection, serverConnection) }()
	go client.readResponses()
	return client, func() {
		Expect(clientConnection.Close()).To(Succeed())
		Expect(serverConnection.Close()).To(Succeed())
		Expect(server.Close()).To(Succeed())
	}
}

func (c *testClient) readResponses() {
	reader := protocol.NewFramedReader(c.connection)
	for {
		var response protocol.Response
		if reader.Read(&response) != nil {
			return
		}
		c.mu.Lock()
		pending := c.pending[response.ID]
		delete(c.pending, response.ID)
		c.mu.Unlock()
		if pending != nil {
			pending <- response
		}
	}
}

func (c *testClient) begin(method string, params any, timeoutMS int64) (uint64, <-chan protocol.Response) {
	id := c.nextID.Add(1)
	encoded, err := json.Marshal(params)
	Expect(err).NotTo(HaveOccurred())
	response := make(chan protocol.Response, 1)
	c.mu.Lock()
	c.pending[id] = response
	c.mu.Unlock()
	Expect(c.writer.Write(protocol.Request{ID: id, Method: method, Params: encoded, TimeoutMS: timeoutMS})).To(Succeed())
	return id, response
}

func (c *testClient) call(method string, params any, result any) *protocol.ProtocolError {
	return c.callWithTimeout(method, params, 0, result)
}

func (c *testClient) callWithTimeout(method string, params any, timeoutMS int64, result any) *protocol.ProtocolError {
	_, responses := c.begin(method, params, timeoutMS)
	response := <-responses
	if response.Error != nil {
		return response.Error
	}
	if result != nil {
		encoded, err := json.Marshal(response.Result)
		Expect(err).NotTo(HaveOccurred())
		Expect(json.Unmarshal(encoded, result)).To(Succeed())
	}
	return nil
}

func (c *testClient) cancel(requestID uint64) {
	params, err := json.Marshal(protocol.CancelRequest{RequestID: requestID})
	Expect(err).NotTo(HaveOccurred())
	Expect(c.writer.Write(protocol.Request{Method: "cancel", Params: params})).To(Succeed())
}

type fakeBackend struct {
	mu      sync.Mutex
	opened  int
	session *fakeSession
	custom  protocol.Session
}

type launchBackend struct{ fakeBackend }

func (*launchBackend) LaunchMetadata() protocol.WireLaunchMetadata {
	return protocol.WireLaunchMetadata{Attached: true}
}

type daemonVersionBackend struct{ fakeBackend }

func (*daemonVersionBackend) DaemonVersion() string { return "1.2.3" }

func (b *fakeBackend) OpenSession(context.Context) (protocol.Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened++
	if b.custom != nil {
		return b.custom, nil
	}
	if b.session == nil {
		b.session = &fakeSession{}
	}
	if b.session.started == nil {
		b.session.started = make(chan struct{})
	}
	return b.session, nil
}

func (b *fakeBackend) Close() error { return nil }

type blockingSession struct {
	mu                sync.Mutex
	active, maxActive int
	entered           chan string
	release           chan struct{}
}

type discoverableSession struct {
	metadata protocol.SessionMetadata
	tabs     []protocol.Session
	frames   []protocol.Session
	closed   int
}

func (s *discoverableSession) Metadata() protocol.SessionMetadata { return s.metadata }
func (s *discoverableSession) Prepare(context.Context) error      { return nil }
func (s *discoverableSession) Close() error                       { s.closed++; return nil }
func (s *discoverableSession) Execute(context.Context, protocol.Operation) (protocol.Result, error) {
	return protocol.Result{Matched: true, Attempts: 1}, nil
}
func (s *discoverableSession) Tabs(context.Context) ([]protocol.Session, error) {
	return s.tabs, nil
}
func (s *discoverableSession) Frames(context.Context) ([]protocol.Session, error) {
	return s.frames, nil
}
func (s *discoverableSession) WaitForTab(context.Context, protocol.TabQuery, protocol.PollPolicy) (protocol.Session, error) {
	if len(s.tabs) == 0 {
		return nil, errors.New("no tab")
	}
	return s.tabs[0], nil
}
func (s *discoverableSession) WaitForFrame(context.Context, protocol.FrameQuery, protocol.PollPolicy) (protocol.Session, error) {
	if len(s.frames) == 0 {
		return nil, errors.New("no frame")
	}
	return s.frames[0], nil
}

func (*blockingSession) Prepare(context.Context) error { return nil }
func (*blockingSession) Close() error                  { return nil }
func (s *blockingSession) Execute(_ context.Context, operation protocol.Operation) (protocol.Result, error) {
	s.mu.Lock()
	s.active++
	if s.active > s.maxActive {
		s.maxActive = s.active
	}
	s.mu.Unlock()
	s.entered <- operation.URL
	<-s.release
	s.mu.Lock()
	s.active--
	s.mu.Unlock()
	return protocol.Result{Matched: true, Attempts: 1}, nil
}

// recordingSession keeps the last operation the server handed down, so a spec can pin what a wire
// request actually decodes into.
type recordingSession struct {
	mu          sync.Mutex
	operation   protocol.Operation
	newTabCalls int
}

type recordingEventfulSession struct {
	recordingSession
	operation protocol.EventfulOperation
}

type diagnosticSession struct {
	recordingSession
	options protocol.ContextDiagnosticsOptions
}

type eventSession struct {
	recordingSession
	events chan protocol.SessionEvent
	closed atomic.Bool
}

func (s *eventSession) SubscribeEvents(_ []string) (protocol.EventSubscription, error) {
	return &fakeEventSubscription{events: s.events, closed: &s.closed}, nil
}

type fakeEventSubscription struct {
	events chan protocol.SessionEvent
	closed *atomic.Bool
	once   sync.Once
}

func (s *fakeEventSubscription) Events() <-chan protocol.SessionEvent { return s.events }
func (s *fakeEventSubscription) Close() error {
	s.once.Do(func() {
		s.closed.Store(true)
		close(s.events)
	})
	return nil
}

func (s *diagnosticSession) CaptureContextDiagnostics(_ context.Context, options protocol.ContextDiagnosticsOptions) (protocol.ContextDiagnosticsResponse, error) {
	s.options = options
	return protocol.ContextDiagnosticsResponse{Purpose: options.Purpose, Tabs: []protocol.TabDiagnosticsResponse{{TargetID: "root", Title: "Checkout", ScreenshotBase64: "iVBORw==", Errors: []protocol.DiagnosticsArtifactErrorResponse{}}}}, nil
}

func (s *recordingEventfulSession) ExecuteEventful(_ context.Context, operation protocol.EventfulOperation) (any, error) {
	s.operation = operation
	return []any{}, nil
}

func (*recordingSession) Prepare(context.Context) error { return nil }
func (*recordingSession) Close() error                  { return nil }
func (s *recordingSession) NewTab(context.Context) (protocol.Session, error) {
	s.mu.Lock()
	s.newTabCalls++
	s.mu.Unlock()
	return s, nil
}
func (s *recordingSession) Execute(_ context.Context, operation protocol.Operation) (protocol.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.operation = operation
	return protocol.Result{Matched: true, Attempts: 1}, nil
}

func (s *recordingSession) lastOperation() protocol.Operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.operation
}

type fakeSession struct {
	prepared, closed      int
	blockNavigate         bool
	started, cancelled    chan struct{}
	startOnce, cancelOnce sync.Once
	result                protocol.Result
	executeErr            error
	closeErr              error
}

func (s *fakeSession) Prepare(context.Context) error { s.prepared++; return nil }
func (s *fakeSession) Execute(ctx context.Context, operation protocol.Operation) (protocol.Result, error) {
	if s.executeErr != nil {
		return s.result, s.executeErr
	}
	if s.blockNavigate && operation.Kind == protocol.OperationNavigate {
		s.startOnce.Do(func() { close(s.started) })
		<-ctx.Done()
		s.cancelOnce.Do(func() { close(s.cancelled) })
		return protocol.Result{}, ctx.Err()
	}
	if s.result.Attempts != 0 {
		return s.result, nil
	}
	return protocol.Result{Matched: true, Attempts: 1}, nil
}
func (s *fakeSession) Close() error { s.closed++; return s.closeErr }

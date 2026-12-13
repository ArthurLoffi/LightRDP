package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v5"

	"LightRDP/internal/screen"
	"LightRDP/internal/signaling"
	"LightRDP/internal/transport"
)

var fakeAccessUnit = []byte{0, 0, 0, 1, 0x65, 0x88, 0x84, 0x21, 0xa0}

type fakeScreen struct {
	captureErr error
	viewerErr  error

	capturers atomic.Int32
	encoders  atomic.Int32
	keyframes atomic.Int32

	mu        sync.Mutex
	capturer  *fakeCapturer
	encoder   *fakeEncoder
	viewer    *fakeViewer
	viewTitle string
}

func (f *fakeScreen) backend() *screenBackend {
	return &screenBackend{
		newCapturer: func(ctx context.Context) (screen.Capturer, error) {
			f.capturers.Add(1)
			if f.captureErr != nil {
				return nil, f.captureErr
			}
			c := &fakeCapturer{}
			f.mu.Lock()
			f.capturer = c
			f.mu.Unlock()
			return c, nil
		},
		newEncoder: func() (screen.Encoder, error) {
			f.encoders.Add(1)
			e := &fakeEncoder{keyframes: &f.keyframes}
			f.mu.Lock()
			f.encoder = e
			f.mu.Unlock()
			return e, nil
		},
		newViewer: func(title string) (screen.Viewer, error) {
			if f.viewerErr != nil {
				return nil, f.viewerErr
			}
			v := newFakeViewer()
			f.mu.Lock()
			f.viewer = v
			f.viewTitle = title
			f.mu.Unlock()
			return v, nil
		},
	}
}

func (f *fakeScreen) currentCapturer() *fakeCapturer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.capturer
}

func (f *fakeScreen) currentEncoder() *fakeEncoder {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.encoder
}

func (f *fakeScreen) currentViewer() *fakeViewer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.viewer
}

type fakeCapturer struct {
	frames atomic.Int32
	closed atomic.Bool
}

func (c *fakeCapturer) Next(ctx context.Context) (screen.Frame, error) {
	select {
	case <-ctx.Done():
		return screen.Frame{}, ctx.Err()
	case <-time.After(5 * time.Millisecond):
	}
	if c.closed.Load() {
		return screen.Frame{}, errors.New("capturer used after close")
	}
	c.frames.Add(1)
	return screen.Frame{Width: 2, Height: 2, Stride: 8, Pixels: make([]byte, 16)}, nil
}

func (c *fakeCapturer) Close() error {
	c.closed.Store(true)
	return nil
}

type fakeEncoder struct {
	keyframes *atomic.Int32
	closed    atomic.Bool
}

func (e *fakeEncoder) Encode(frame screen.Frame) ([]byte, error) {
	if e.closed.Load() {
		return nil, errors.New("encoder used after close")
	}
	return append([]byte(nil), fakeAccessUnit...), nil
}

func (e *fakeEncoder) ForceKeyframe() {
	e.keyframes.Add(1)
}

func (e *fakeEncoder) Close() error {
	e.closed.Store(true)
	return nil
}

type fakeViewer struct {
	shown     chan []byte
	showErr   error
	done      chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool
	err       error
}

func newFakeViewer() *fakeViewer {
	return &fakeViewer{shown: make(chan []byte, 1024), done: make(chan struct{})}
}

func (v *fakeViewer) Show(accessUnit []byte) error {
	if v.closed.Load() {
		return errors.New("viewer used after close")
	}
	if v.showErr != nil {
		return v.showErr
	}
	select {
	case v.shown <- accessUnit:
	default:
	}
	return nil
}

func (v *fakeViewer) Done() <-chan struct{} { return v.done }
func (v *fakeViewer) Err() error            { return v.err }

func (v *fakeViewer) Close() error {
	v.closed.Store(true)
	v.closeOnce.Do(func() { close(v.done) })
	return nil
}

type screenPair struct {
	host, joiner           *session
	hostScreen, joinScreen *fakeScreen
	hostLines, joinLines   chan stdinLine
	hostDone, joinDone     chan error
	cancelHost             context.CancelFunc
	cancelJoin             context.CancelFunc
	stdout                 func() string
}

func startScreenPair(t *testing.T) *screenPair {
	t.Helper()

	out := captureStdout(t)
	url := newTestHub(t)
	p := &screenPair{
		hostScreen: &fakeScreen{},
		joinScreen: &fakeScreen{},
		hostLines:  make(chan stdinLine, 1),
		joinLines:  make(chan stdinLine, 1),
		hostDone:   make(chan error, 1),
		joinDone:   make(chan error, 1),
		stdout:     func() string { return readStdout(t, out) },
	}

	p.host, p.cancelHost = newCancelableTestSession(t, url, "host")
	p.host.screen = p.hostScreen.backend()
	p.host.lines = p.hostLines
	p.joiner, p.cancelJoin = newCancelableTestSession(t, url, "joiner")
	p.joiner.screen = p.joinScreen.backend()
	p.joiner.lines = p.joinLines

	hostFinished := make(chan struct{})
	joinFinished := make(chan struct{})
	if err := p.joiner.join("host"); err != nil {
		t.Fatalf("Expected join sent, got: %v", err)
	}
	go func() {
		defer close(hostFinished)
		p.hostDone <- p.host.loop()
	}()
	go func() {
		defer close(joinFinished)
		p.joinDone <- p.joiner.loop()
	}()
	t.Cleanup(func() {
		p.cancelHost()
		p.cancelJoin()
		<-hostFinished
		<-joinFinished
	})

	waitOutput(t, p.stdout, `Accept "joiner" and share your screen with this code? [y/N] `)
	waitOutput(t, p.stdout, joinerQuestion)
	return p
}

func newCancelableTestSession(t *testing.T, url, id string) (*session, context.CancelFunc) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	s := newSession(ctx, dialHub(t, url), webrtc.Configuration{}, id)
	t.Cleanup(s.close)

	if err := s.register(); err != nil {
		t.Fatalf("Expected register sent, got: %v", err)
	}
	waitSelfEcho(t, s.conn, id)
	return s, cancel
}

func confirmLine() stdinLine {
	return stdinLine{text: "y\n", readAt: time.Now().Add(time.Minute)}
}

func waitOutput(t *testing.T, stdout func() string, want string) {
	t.Helper()

	deadline := time.Now().Add(testTimeout)
	for !strings.Contains(stdout(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("Expected output %q, got: %q", want, stdout())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(testTimeout)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("Expected %s before timeout", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitLoop(t *testing.T, done <-chan error) error {
	t.Helper()

	select {
	case err := <-done:
		return err
	case <-time.After(testTimeout):
		t.Fatal("Expected loop to return before timeout")
		return nil
	}
}

func TestScreenSharedOnlyAfterBothConfirmations(t *testing.T) {
	p := startScreenPair(t)

	p.hostLines <- confirmLine()
	time.Sleep(200 * time.Millisecond)
	if n := p.hostScreen.capturers.Load(); n != 0 {
		t.Fatalf("Expected no capture before the joiner confirms, got: %d", n)
	}
	if p.joinScreen.currentViewer() != nil {
		t.Fatal("Expected no viewer before the joiner confirms")
	}

	p.joinLines <- confirmLine()
	waitOutput(t, p.stdout, `Sharing your screen with "joiner".`)
	waitOutput(t, p.stdout, `Showing the screen of "host".`)

	waitFor(t, "viewer", func() bool { return p.joinScreen.currentViewer() != nil })
	viewer := p.joinScreen.currentViewer()
	select {
	case accessUnit := <-viewer.shown:
		if !bytes.Equal(accessUnit, fakeAccessUnit) {
			t.Fatalf("Expected access unit %x, got: %x", fakeAccessUnit, accessUnit)
		}
	case <-time.After(testTimeout):
		t.Fatal("Expected an access unit on the joiner before timeout")
	}
	if title := p.joinScreen.viewTitle; title != "LightRDP - host" {
		t.Fatalf("Expected viewer title 'LightRDP - host', got: %q", title)
	}

	waitFor(t, "keyframe forced by the joiner's PLI", func() bool { return p.hostScreen.keyframes.Load() > 0 })
}

func TestScreenSharingStopsWhenSessionCloses(t *testing.T) {
	p := startScreenPair(t)
	p.hostLines <- confirmLine()
	p.joinLines <- confirmLine()
	waitFor(t, "viewer", func() bool { return p.joinScreen.currentViewer() != nil })
	waitFor(t, "frames", func() bool {
		c := p.hostScreen.currentCapturer()
		return c != nil && c.frames.Load() > 0
	})

	p.cancelHost()
	if err := waitLoop(t, p.hostDone); err != nil {
		t.Fatalf("Expected host loop to end without error, got: %v", err)
	}
	p.host.close()

	capturer := p.hostScreen.currentCapturer()
	encoder := p.hostScreen.currentEncoder()
	if !capturer.closed.Load() || !encoder.closed.Load() {
		t.Fatalf("Expected capturer and encoder closed, got: capturer %v, encoder %v", capturer.closed.Load(), encoder.closed.Load())
	}
	frames := capturer.frames.Load()
	time.Sleep(50 * time.Millisecond)
	if capturer.frames.Load() != frames {
		t.Fatal("Expected no capture after the session closed")
	}
	waitOutput(t, p.stdout, "Screen sharing stopped.")

	p.cancelJoin()
	if err := waitLoop(t, p.joinDone); err != nil {
		t.Fatalf("Error in func waitLoop: got: %v", err)
	}
	p.joiner.close()
	if !p.joinScreen.currentViewer().closed.Load() {
		t.Fatal("Expected viewer closed when the joiner session ends")
	}
}

func newScreenHostWithRequest(t *testing.T, f *fakeScreen) (*session, *transport.Conn) {
	t.Helper()

	url := newTestHub(t)
	host := newTestSession(t, url, "host")
	host.screen = f.backend()
	requester := registerProbe(t, url, "requester")

	if err := host.handle(connectMessage("requester")); err != nil {
		t.Fatalf("Expected negotiation started, got: %v", err)
	}
	expectOffer(t, requester)
	return host, requester
}

func TestScreenTrackAddedBeforeOffer(t *testing.T) {
	url := newTestHub(t)
	host := newTestSession(t, url, "host")
	host.screen = (&fakeScreen{}).backend()
	requester := registerProbe(t, url, "requester")

	if err := host.handle(connectMessage("requester")); err != nil {
		t.Fatalf("Expected negotiation started, got: %v", err)
	}
	msg := nextMessageOtherThan(t, requester, signaling.TypeCandidate)
	var offer webrtc.SessionDescription
	if err := msg.Decode(&offer); err != nil {
		t.Fatalf("Expected offer, got: %v", err)
	}
	if n := strings.Count(offer.SDP, "m=video "); n != 1 {
		t.Fatalf("Expected 1 video section, got: %d", n)
	}
	video := offer.SDP[strings.Index(offer.SDP, "m=video "):]
	if !strings.Contains(video, "a=sendonly") || !strings.Contains(video, "H264/90000") {
		t.Fatalf("Expected sendonly H264/90000 video section, got: %s", video)
	}
}

func TestScreenNotOfferedWithoutBackend(t *testing.T) {
	url := newTestHub(t)
	host := newTestSession(t, url, "host")
	requester := registerProbe(t, url, "requester")

	if err := host.handle(connectMessage("requester")); err != nil {
		t.Fatalf("Expected negotiation started, got: %v", err)
	}
	msg := nextMessageOtherThan(t, requester, signaling.TypeCandidate)
	var offer webrtc.SessionDescription
	if err := msg.Decode(&offer); err != nil {
		t.Fatalf("Expected offer, got: %v", err)
	}
	if strings.Contains(offer.SDP, "m=video ") {
		t.Fatalf("Expected no video section, got: %s", offer.SDP)
	}
}

func TestScreenRefusedRequestNeverCaptures(t *testing.T) {
	cases := map[string]func(*session) error{
		"refused": func(s *session) error { return s.refuse() },
		"timeout": func(s *session) error { return s.onConfirmTimeout() },
		"dropped": func(s *session) error { s.dropAttempt(); return nil },
	}
	for name, end := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeScreen{}
			host, _ := newScreenHostWithRequest(t, f)
			share := host.share
			if share == nil {
				t.Fatal("Expected screen track for the request")
			}

			if err := end(host); err != nil {
				t.Fatalf("Expected attempt ended, got: %v", err)
			}
			if host.share != nil {
				t.Fatal("Expected screen share released")
			}
			select {
			case <-share.rtcpDone:
			case <-time.After(testTimeout):
				t.Fatal("Expected RTCP reader ended")
			}
			if n := f.capturers.Load(); n != 0 {
				t.Fatalf("Expected no capture, got: %d", n)
			}
		})
	}
}

func TestScreenLateOpenFromDroppedAttemptIgnored(t *testing.T) {
	f := &fakeScreen{}
	host, _ := newScreenHostWithRequest(t, f)
	old := host.chat
	old.open = true

	host.dropAttempt()
	if err := host.handle(connectMessage("other")); err != nil {
		t.Fatalf("Expected new negotiation, got: %v", err)
	}
	if err := host.onChatOpen(old); err != nil {
		t.Fatalf("Expected late open ignored, got: %v", err)
	}
	if host.share == nil || host.share.started {
		t.Fatal("Expected the new attempt's share not started")
	}
	time.Sleep(50 * time.Millisecond)
	if n := f.capturers.Load(); n != 0 {
		t.Fatalf("Expected no capture, got: %d", n)
	}
}

func TestScreenCaptureFailureEndsSession(t *testing.T) {
	_ = captureStdout(t)
	f := &fakeScreen{captureErr: errors.New("screen capture unavailable: no screen was selected")}
	host, _ := newScreenHostWithRequest(t, f)
	host.chat.open = true

	if err := host.onChatOpen(host.chat); err != nil {
		t.Fatalf("Expected sharing started, got: %v", err)
	}
	err := host.loop()
	if err == nil || err.Error() != "screen capture unavailable: no screen was selected" {
		t.Fatalf("Expected 'screen capture unavailable: no screen was selected', got: %v", err)
	}
}

func TestScreenErrorFromOldShareIgnored(t *testing.T) {
	f := &fakeScreen{}
	host, _ := newScreenHostWithRequest(t, f)
	old := host.share
	host.dropAttempt()

	if host.isCurrentScreen(old) {
		t.Fatal("Expected the dropped share not current")
	}
}

func TestScreenViewerFailureEndsJoiner(t *testing.T) {
	_ = captureStdout(t)
	f := &fakeScreen{viewerErr: errors.New("screen viewer unavailable: no graphical session")}
	joiner := newJoiningSession(t)
	joiner.screen = f.backend()
	joiner.view = newScreenView(joiner.screen, joiner.peer.WriteRTCP, joiner.reportScreenError)
	joiner.view.claimed.Store(true)
	joiner.chat.open = true

	err := joiner.onChatOpen(joiner.chat)
	if err == nil || err.Error() != "screen viewer unavailable: no graphical session" {
		t.Fatalf("Expected 'screen viewer unavailable: no graphical session', got: %v", err)
	}
}

func TestScreenViewerClosedByUserEndsJoiner(t *testing.T) {
	_ = captureStdout(t)
	f := &fakeScreen{}
	joiner := newJoiningSession(t)
	joiner.screen = f.backend()
	joiner.view = newScreenView(joiner.screen, joiner.peer.WriteRTCP, joiner.reportScreenError)
	joiner.view.claimed.Store(true)
	joiner.chat.open = true

	if err := joiner.onChatOpen(joiner.chat); err != nil {
		t.Fatalf("Expected viewer opened, got: %v", err)
	}
	_ = f.currentViewer().Close()
	if err := joiner.loop(); err != nil {
		t.Fatalf("Expected joiner to end without error, got: %v", err)
	}
}

func TestScreenNoViewerWithoutTrack(t *testing.T) {
	_ = captureStdout(t)
	f := &fakeScreen{}
	joiner := newJoiningSession(t)
	joiner.screen = f.backend()
	joiner.view = newScreenView(joiner.screen, joiner.peer.WriteRTCP, joiner.reportScreenError)
	joiner.chat.open = true

	if err := joiner.onChatOpen(joiner.chat); err != nil {
		t.Fatalf("Expected chat only, got: %v", err)
	}
	if f.currentViewer() != nil || joiner.viewer != nil {
		t.Fatal("Expected no viewer without a video track")
	}
}

type fakeTrack struct {
	packets chan *rtp.Packet
	reads   chan struct{}
	codec   string
}

func (f *fakeTrack) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	if f.reads != nil {
		f.reads <- struct{}{}
	}
	packet, ok := <-f.packets
	if !ok {
		return nil, nil, io.EOF
	}
	return packet, nil, nil
}

func (f *fakeTrack) Codec() webrtc.RTPCodecParameters {
	return webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: f.codec}}
}

func (f *fakeTrack) SSRC() webrtc.SSRC { return 1234 }

func singleNALPacket(sequence uint16, timestamp uint32, nal []byte) *rtp.Packet {
	return &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: sequence, Timestamp: timestamp, Marker: true},
		Payload: nal,
	}
}

func runViewReader(t *testing.T, view *screenView, track *fakeTrack) chan struct{} {
	t.Helper()

	done := make(chan struct{})
	go func() {
		defer close(done)
		view.read(track)
	}()
	return done
}

func TestScreenViewDropsPacketsBeforeConfirmation(t *testing.T) {
	f := &fakeScreen{}
	var plis atomic.Int32
	view := newScreenView(f.backend(), func(p []rtcp.Packet) error { plis.Add(1); return nil }, func(screenError) {})
	track := &fakeTrack{packets: make(chan *rtp.Packet), reads: make(chan struct{}, 16), codec: webrtc.MimeTypeH264}
	done := runViewReader(t, view, track)

	<-track.reads
	track.packets <- &rtp.Packet{Header: rtp.Header{SequenceNumber: 1, Timestamp: 10}, Payload: []byte{0x7c, 0x85, 0x01, 0x02}}
	<-track.reads
	track.packets <- singleNALPacket(2, 10, []byte{0x65, 0x01})
	<-track.reads

	viewer, err := view.start("LightRDP - host")
	if err != nil {
		t.Fatalf("Expected viewer, got: %v", err)
	}
	track.packets <- &rtp.Packet{Header: rtp.Header{SequenceNumber: 3, Timestamp: 20, Marker: true}, Payload: []byte{0x7c, 0x45, 0x03, 0x04}}
	track.packets <- singleNALPacket(4, 30, []byte{0x65, 0x09})
	close(track.packets)
	<-done

	fake := viewer.(*fakeViewer)
	close(fake.shown)
	var shown [][]byte
	for accessUnit := range fake.shown {
		shown = append(shown, accessUnit)
	}
	if len(shown) != 1 || !bytes.Equal(shown[0], []byte{0, 0, 0, 1, 0x65, 0x09}) {
		t.Fatalf("Expected only the access unit after confirmation, got: %x", shown)
	}
	if plis.Load() == 0 {
		t.Fatal("Expected a keyframe request when the viewer starts")
	}
}

func TestScreenViewIgnoresOtherCodec(t *testing.T) {
	f := &fakeScreen{}
	view := newScreenView(f.backend(), func([]rtcp.Packet) error { return nil }, func(screenError) {})
	viewer, err := view.start("LightRDP - host")
	if err != nil {
		t.Fatalf("Expected viewer, got: %v", err)
	}
	track := &fakeTrack{packets: make(chan *rtp.Packet, 4), codec: webrtc.MimeTypeVP8}
	done := runViewReader(t, view, track)

	track.packets <- singleNALPacket(1, 10, []byte{0x65, 0x01})
	close(track.packets)
	<-done

	if n := len(viewer.(*fakeViewer).shown); n != 0 {
		t.Fatalf("Expected no access unit from another codec, got: %d", n)
	}
}

func TestScreenViewDecoderFailureReported(t *testing.T) {
	f := &fakeScreen{}
	reports := make(chan screenError, 1)
	view := newScreenView(f.backend(), func([]rtcp.Packet) error { return nil }, func(e screenError) { reports <- e })
	viewer, err := view.start("LightRDP - host")
	if err != nil {
		t.Fatalf("Expected viewer, got: %v", err)
	}
	viewer.(*fakeViewer).showErr = errors.New("screen viewer unavailable: unsupported picture size")
	track := &fakeTrack{packets: make(chan *rtp.Packet, 4), codec: webrtc.MimeTypeH264}
	done := runViewReader(t, view, track)

	track.packets <- singleNALPacket(1, 10, []byte{0x65, 0x01})
	<-done

	select {
	case e := <-reports:
		if e.owner != view || e.err.Error() != "screen viewer unavailable: unsupported picture size" {
			t.Fatalf("Expected viewer error from this view, got: %+v", e)
		}
	default:
		t.Fatal("Expected viewer error reported")
	}
}

func TestScreenViewPictureLostRequestsKeyframe(t *testing.T) {
	f := &fakeScreen{}
	var plis atomic.Int32
	view := newScreenView(f.backend(), func([]rtcp.Packet) error { plis.Add(1); return nil }, func(screenError) {})
	viewer, err := view.start("LightRDP - host")
	if err != nil {
		t.Fatalf("Expected viewer, got: %v", err)
	}
	viewer.(*fakeViewer).showErr = screen.ErrPictureLost
	track := &fakeTrack{packets: make(chan *rtp.Packet, 4), codec: webrtc.MimeTypeH264}
	done := runViewReader(t, view, track)

	track.packets <- singleNALPacket(1, 10, []byte{0x65, 0x01})
	track.packets <- singleNALPacket(2, 20, []byte{0x41, 0x01})
	close(track.packets)
	<-done

	if n := plis.Load(); n != 1 {
		t.Fatalf("Expected 1 keyframe request within the interval, got: %d", n)
	}
}

func TestAccessUnitAssembler(t *testing.T) {
	t.Run("single NAL", func(t *testing.T) {
		a := &accessUnitAssembler{}
		accessUnit, lost := a.push(singleNALPacket(1, 10, []byte{0x65, 0x01}))
		if lost || !bytes.Equal(accessUnit, []byte{0, 0, 0, 1, 0x65, 0x01}) {
			t.Fatalf("Expected access unit, got: %x, lost %v", accessUnit, lost)
		}
	})

	t.Run("fragmented NAL", func(t *testing.T) {
		a := &accessUnitAssembler{}
		if accessUnit, lost := a.push(&rtp.Packet{Header: rtp.Header{SequenceNumber: 1, Timestamp: 10}, Payload: []byte{0x7c, 0x85, 0x01}}); accessUnit != nil || lost {
			t.Fatalf("Expected no access unit yet, got: %x, lost %v", accessUnit, lost)
		}
		accessUnit, lost := a.push(&rtp.Packet{Header: rtp.Header{SequenceNumber: 2, Timestamp: 10, Marker: true}, Payload: []byte{0x7c, 0x45, 0x02}})
		if lost || !bytes.Equal(accessUnit, []byte{0, 0, 0, 1, 0x65, 0x01, 0x02}) {
			t.Fatalf("Expected joined access unit, got: %x, lost %v", accessUnit, lost)
		}
	})

	t.Run("sequence gap", func(t *testing.T) {
		a := &accessUnitAssembler{}
		a.push(&rtp.Packet{Header: rtp.Header{SequenceNumber: 1, Timestamp: 10}, Payload: []byte{0x7c, 0x85, 0x01}})
		accessUnit, lost := a.push(&rtp.Packet{Header: rtp.Header{SequenceNumber: 3, Timestamp: 10, Marker: true}, Payload: []byte{0x7c, 0x45, 0x02}})
		if !lost || accessUnit != nil {
			t.Fatalf("Expected loss and no access unit, got: %x, lost %v", accessUnit, lost)
		}
	})

	t.Run("sequence wraps", func(t *testing.T) {
		a := &accessUnitAssembler{}
		a.push(singleNALPacket(65535, 10, []byte{0x65, 0x01}))
		if _, lost := a.push(singleNALPacket(0, 20, []byte{0x41, 0x01})); lost {
			t.Fatal("Expected no loss when the sequence number wraps")
		}
	})

	t.Run("too large", func(t *testing.T) {
		a := &accessUnitAssembler{}
		chunk := make([]byte, 64<<10)
		chunk[0], chunk[1] = 0x7c, 0x85
		lost := false
		for i := 0; i <= maxAccessUnitSize/len(chunk)+1 && !lost; i++ {
			_, lost = a.push(&rtp.Packet{Header: rtp.Header{SequenceNumber: uint16(i), Timestamp: 10}, Payload: chunk})
			chunk[1] = 0x05
		}
		if !lost {
			t.Fatal("Expected the oversized access unit dropped")
		}
		if a.received != 0 || len(a.data) != 0 {
			t.Fatalf("Expected state reset, got: received %d, data %d", a.received, len(a.data))
		}
	})
}

func TestScreenJoinerTimeoutAfterHostConfirmedNeverCaptures(t *testing.T) {
	f := &fakeScreen{}
	host, requester := newScreenHostWithRequest(t, f)
	host.prompt("question")
	if err := host.onAnswer(answerAfterGrace(host, "y\n")); err != nil {
		t.Fatalf("Expected accept, got: %v", err)
	}
	old := host.chat

	if err := host.onConfirmTimeout(); err != nil {
		t.Fatalf("Expected timeout refuse, got: %v", err)
	}
	expectReject(t, requester, "host", "timed out waiting for host")
	old.open = true
	if err := host.onChatOpen(old); err != nil {
		t.Fatalf("Expected late open ignored, got: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := f.capturers.Load(); n != 0 {
		t.Fatalf("Expected no capture, got: %d", n)
	}
}

func TestScreenHostEndsWhenJoinerCloses(t *testing.T) {
	p := startScreenPair(t)
	p.hostLines <- confirmLine()
	p.joinLines <- confirmLine()
	waitFor(t, "viewer", func() bool { return p.joinScreen.currentViewer() != nil })

	_ = p.joinScreen.currentViewer().Close()
	if err := waitLoop(t, p.joinDone); err != nil {
		t.Fatalf("Expected joiner to end without error, got: %v", err)
	}
	p.joiner.close()

	if err := waitLoop(t, p.hostDone); err != nil {
		t.Fatalf("Expected host to end without error, got: %v", err)
	}
	waitOutput(t, p.stdout, "Session ended by the other computer.")
	p.host.close()
	if c := p.hostScreen.currentCapturer(); c == nil || !c.closed.Load() {
		t.Fatal("Expected host capture stopped")
	}
}

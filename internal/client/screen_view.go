package client

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v5"

	"LightRDP/internal/screen"
)

const (
	maxAccessUnitSize = 4 << 20
	fuaNALUType       = 28
)

// screenView shows the host's screen on the joiner. Only one H.264 video
// track is read per peer connection.
type screenView struct {
	backend   *screenBackend
	writeRTCP func([]rtcp.Packet) error
	report    func(screenError)

	claimed atomic.Bool

	mu      sync.Mutex
	viewer  screen.Viewer
	stopped bool
	readers sync.WaitGroup
}

func newScreenView(backend *screenBackend, writeRTCP func([]rtcp.Packet) error, report func(screenError)) *screenView {
	return &screenView{backend: backend, writeRTCP: writeRTCP, report: report}
}

func (v *screenView) onTrack(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
	if track.Kind() != webrtc.RTPCodecTypeVideo || !v.claimed.CompareAndSwap(false, true) {
		return
	}

	v.mu.Lock()
	if v.stopped {
		v.mu.Unlock()
		return
	}
	v.readers.Add(1)
	v.mu.Unlock()

	defer v.readers.Done()
	v.read(track)
}

func (v *screenView) hasTrack() bool {
	return v.claimed.Load()
}

// start opens the viewer once the session is confirmed by both sides.
func (v *screenView) start(title string) (screen.Viewer, error) {
	viewer, err := v.backend.newViewer(title)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.viewer = viewer
	v.mu.Unlock()
	return viewer, nil
}

func (v *screenView) currentViewer() screen.Viewer {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.viewer
}

type rtpTrack interface {
	ReadRTP() (*rtp.Packet, interceptor.Attributes, error)
	Codec() webrtc.RTPCodecParameters
	SSRC() webrtc.SSRC
}

func (v *screenView) read(track rtpTrack) {
	var assembler *accessUnitAssembler
	var lastKeyframeRequest time.Time

	requestKeyframe := func() {
		if time.Since(lastKeyframeRequest) < minKeyframeInterval {
			return
		}
		lastKeyframeRequest = time.Now()
		_ = v.writeRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}})
	}

	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		viewer := v.currentViewer()
		if viewer == nil || !strings.EqualFold(track.Codec().MimeType, webrtc.MimeTypeH264) {
			continue
		}
		if assembler == nil {
			assembler = &accessUnitAssembler{}
			requestKeyframe()
		}

		accessUnit, lost := assembler.push(packet)
		if lost {
			requestKeyframe()
		}
		if accessUnit == nil {
			continue
		}
		if err := viewer.Show(accessUnit); err != nil {
			if errors.Is(err, screen.ErrPictureLost) {
				requestKeyframe()
				continue
			}
			v.report(screenError{owner: v, err: err})
			return
		}
	}
}

// stop waits for the track reader, which ends when the peer is closed,
// then closes the viewer.
func (v *screenView) stop() bool {
	v.mu.Lock()
	v.stopped = true
	v.mu.Unlock()

	v.readers.Wait()

	viewer := v.currentViewer()
	if viewer == nil {
		return false
	}
	_ = viewer.Close()
	return true
}

type accessUnitAssembler struct {
	depacketizer codecs.H264Packet
	data         []byte
	received     int
	timestamp    uint32
	sequence     uint16
	hasSequence  bool
	discarding   bool
	inFragment   bool
}

func (a *accessUnitAssembler) push(packet *rtp.Packet) ([]byte, bool) {
	lost := false
	if a.hasSequence && packet.SequenceNumber != a.sequence+1 {
		lost = true
		a.reset()
		a.discarding = true
	}
	a.sequence = packet.SequenceNumber
	a.hasSequence = true
	if a.discarding {
		a.discarding = !packet.Marker
		return nil, lost
	}

	if a.received > 0 && packet.Timestamp != a.timestamp {
		lost = true
		a.reset()
	}
	a.timestamp = packet.Timestamp

	if !a.continuesFragment(packet.Payload) {
		a.reset()
		a.discarding = !packet.Marker
		return nil, true
	}

	a.received += len(packet.Payload)
	if a.received > maxAccessUnitSize {
		a.reset()
		return nil, true
	}

	nalUnits, err := a.depacketizer.Unmarshal(packet.Payload)
	if err != nil {
		a.reset()
		return nil, true
	}
	a.data = append(a.data, nalUnits...)

	if !packet.Marker {
		return nil, lost
	}
	accessUnit := a.data
	a.data = nil
	a.received = 0
	if len(accessUnit) == 0 {
		return nil, lost
	}
	return accessUnit, lost
}

func (a *accessUnitAssembler) continuesFragment(payload []byte) bool {
	if len(payload) < 2 || payload[0]&0x1f != fuaNALUType {
		return !a.inFragment
	}
	start, end := payload[1]&0x80 != 0, payload[1]&0x40 != 0
	if start == a.inFragment {
		return false
	}
	a.inFragment = !end
	return true
}

func (a *accessUnitAssembler) reset() {
	a.depacketizer = codecs.H264Packet{}
	a.data = nil
	a.received = 0
	a.inFragment = false
}

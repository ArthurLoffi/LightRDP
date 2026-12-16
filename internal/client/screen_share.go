package client

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v5"
	"github.com/pion/webrtc/v5/pkg/media"

	"LightRDP/internal/peer"
	"LightRDP/internal/screen"
)

const (
	screenTrackID       = "screen"
	screenStreamID      = "lightrdp"
	minKeyframeInterval = time.Second
	rtcpBufferSize      = 1500
)

var screenCodec = webrtc.RTPCodecCapability{
	MimeType:    webrtc.MimeTypeH264,
	ClockRate:   90000,
	SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
}

type screenBackend struct {
	newCapturer func(ctx context.Context) (screen.Capturer, error)
	newEncoder  func() (screen.Encoder, error)
	newViewer   func(title string) (screen.Viewer, error)
}

func systemScreenBackend() *screenBackend {
	if !screen.Supported {
		return nil
	}
	return &screenBackend{
		newCapturer: screen.NewCapturer,
		newEncoder:  screen.NewEncoder,
		newViewer:   screen.NewViewer,
	}
}

type screenError struct {
	owner any
	err   error
}

// screenShare sends the host's screen on one peer connection. The capture
// goroutine is the only owner of the capturer and the encoder.
type screenShare struct {
	backend *screenBackend
	track   *webrtc.TrackLocalStaticSample
	sender  *webrtc.RTPSender

	keyframeRequested atomic.Bool
	rtcpDone          chan struct{}

	cancel  context.CancelFunc
	done    chan struct{}
	started bool
}

func newScreenShare(p *peer.Peer, backend *screenBackend) (*screenShare, error) {
	track, err := webrtc.NewTrackLocalStaticSample(screenCodec, screenTrackID, screenStreamID)
	if err != nil {
		return nil, err
	}
	sender, err := p.AddVideoTrack(track)
	if err != nil {
		return nil, err
	}

	share := &screenShare{
		backend:  backend,
		track:    track,
		sender:   sender,
		rtcpDone: make(chan struct{}),
	}
	go share.readRTCP()
	return share, nil
}

func (s *screenShare) readRTCP() {
	defer close(s.rtcpDone)

	buf := make([]byte, rtcpBufferSize)
	for {
		n, _, err := s.sender.Read(buf)
		if err != nil {
			return
		}
		packets, err := rtcp.Unmarshal(buf[:n])
		if err != nil {
			continue
		}
		for _, packet := range packets {
			switch packet.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				s.keyframeRequested.Store(true)
			}
		}
	}
}

func (s *screenShare) start(ctx context.Context, report func(screenError)) {
	if s.started {
		return
	}
	s.started = true

	ctx, s.cancel = context.WithCancel(ctx)
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		if err := s.run(ctx); err != nil && ctx.Err() == nil {
			report(screenError{owner: s, err: err})
		}
	}()
}

func (s *screenShare) run(ctx context.Context) error {
	capturer, err := s.backend.newCapturer(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = capturer.Close() }()

	encoder, err := s.backend.newEncoder()
	if err != nil {
		return err
	}
	defer func() { _ = encoder.Close() }()

	var lastSample, lastKeyframe time.Time
	for {
		frame, err := capturer.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}

		if s.keyframeRequested.Load() && time.Since(lastKeyframe) >= minKeyframeInterval {
			s.keyframeRequested.Store(false)
			lastKeyframe = time.Now()
			encoder.ForceKeyframe()
		}

		data, err := encoder.Encode(frame)
		if err != nil {
			return err
		}
		if len(data) == 0 || ctx.Err() != nil {
			continue
		}

		now := time.Now()
		duration := screen.FrameInterval
		if !lastSample.IsZero() {
			duration = now.Sub(lastSample)
		}
		lastSample = now
		if err := s.track.WriteSample(media.Sample{Data: data, Duration: duration}); err != nil {
			return err
		}
	}
}

// stop ends the capture goroutine and waits for it, so no sample is
// written once it returns.
func (s *screenShare) stop() bool {
	if !s.started {
		return false
	}
	s.cancel()
	<-s.done
	return true
}

// wait waits for the RTCP reader, which ends when the peer is closed.
func (s *screenShare) wait() {
	<-s.rtcpDone
}

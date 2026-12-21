package screen

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeSource struct {
	mu     sync.Mutex
	states []sourceState
	err    error
	polls  int
	closed int
}

func (s *fakeSource) poll(latest *Frame) (sourceState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.polls++
	if s.err != nil {
		return sourceNoFrame, s.err
	}
	state := sourceNoFrame
	if len(s.states) > 0 {
		state = s.states[0]
		s.states = s.states[1:]
	}
	if state == sourceNewFrame {
		pixels := make([]byte, 64*4*32)
		for i := range pixels {
			pixels[i] = 200
		}
		*latest = Frame{Width: 64, Height: 32, Stride: 64 * 4, Format: PixelFormatBGRX, Pixels: pixels}
	}
	return state, nil
}

func (s *fakeSource) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
}

func nextFrame(t *testing.T, capturer *pollingCapturer) (Frame, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return capturer.Next(ctx)
}

func TestPollingCapturerSendsBlackFramesWhileInterrupted(t *testing.T) {
	source := &fakeSource{states: []sourceState{sourceNewFrame, sourceInterrupted, sourceInterrupted, sourceNoFrame}}
	capturer := newPollingCapturer(source)
	defer func() { _ = capturer.Close() }()

	first, err := nextFrame(t, capturer)
	if err != nil || first.Pixels[0] != 200 {
		t.Fatalf("Expected captured frame, got: %v, %v", first.Width, err)
	}
	for range 2 {
		black, err := nextFrame(t, capturer)
		if err != nil {
			t.Fatalf("Expected black frame, got: %v", err)
		}
		if black.Width != 64 || black.Height != 32 || len(black.Pixels) != 64*4*32 {
			t.Fatalf("Expected black frame at the monitor's size, got: %dx%d", black.Width, black.Height)
		}
		for _, b := range black.Pixels {
			if b != 0 {
				t.Fatal("Expected only black pixels while capture is interrupted")
			}
		}
	}
	again, err := nextFrame(t, capturer)
	if err != nil || again.Pixels[0] != 200 {
		t.Fatalf("Expected the last captured frame after the interruption, got: %v", err)
	}
}

func TestPollingCapturerWaitsThroughInterruptionBeforeFirstFrame(t *testing.T) {
	source := &fakeSource{states: []sourceState{sourceInterrupted, sourceInterrupted, sourceNewFrame}}
	capturer := newPollingCapturer(source)
	defer func() { _ = capturer.Close() }()

	frame, err := nextFrame(t, capturer)
	if err != nil || frame.Pixels[0] != 200 {
		t.Fatalf("Expected captured frame after the interruption, got: %v", err)
	}
}

func TestPollingCapturerReportsGoneMonitor(t *testing.T) {
	source := &fakeSource{states: []sourceState{sourceNewFrame, sourceGone}}
	capturer := newPollingCapturer(source)
	defer func() { _ = capturer.Close() }()

	if _, err := nextFrame(t, capturer); err != nil {
		t.Fatalf("Expected first frame, got: %v", err)
	}
	_, err := nextFrame(t, capturer)
	if err == nil || err.Error() != "screen capture unavailable: the screen capture stopped" {
		t.Fatalf("Expected 'screen capture unavailable: the screen capture stopped', got: %v", err)
	}
}

func TestPollingCapturerReturnsSourceErrors(t *testing.T) {
	source := &fakeSource{err: captureUnavailable("cannot capture the screen")}
	capturer := newPollingCapturer(source)
	defer func() { _ = capturer.Close() }()

	_, err := nextFrame(t, capturer)
	if err == nil || err.Error() != "screen capture unavailable: cannot capture the screen" {
		t.Fatalf("Expected source error, got: %v", err)
	}
}

func TestPollingCapturerReturnsOnCancelWhileInterrupted(t *testing.T) {
	source := &fakeSource{}
	for range 1000 {
		source.states = append(source.states, sourceInterrupted)
	}
	capturer := newPollingCapturer(source)
	defer func() { _ = capturer.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := capturer.Next(ctx)
		done <- err
	}()
	time.Sleep(5 * FrameInterval)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Expected context.Canceled, got: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Expected Next to return within 1 s after cancel")
	}
}

func TestPollingCapturerRejectsOversizedFrames(t *testing.T) {
	source := &oversizedSource{}
	capturer := newPollingCapturer(source)
	defer func() { _ = capturer.Close() }()

	_, err := nextFrame(t, capturer)
	if err == nil || err.Error() != "screen capture unavailable: unsupported picture size" {
		t.Fatalf("Expected 'screen capture unavailable: unsupported picture size', got: %v", err)
	}
}

type oversizedSource struct{}

func (oversizedSource) poll(latest *Frame) (sourceState, error) {
	*latest = Frame{Width: MaxWidth + 2, Height: 64, Stride: (MaxWidth + 2) * 4}
	return sourceNewFrame, nil
}

func (oversizedSource) close() {}

func TestPollingCapturerCloseReleasesSourceOnce(t *testing.T) {
	source := &fakeSource{}
	capturer := newPollingCapturer(source)
	_ = capturer.Close()
	_ = capturer.Close()
	if source.closed != 1 {
		t.Fatalf("Expected source closed once, got: %d", source.closed)
	}
}

type fakePick struct {
	mu        sync.Mutex
	statuses  []pickStatus
	cancelled bool
}

func (p *fakePick) status() pickStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.statuses) == 0 {
		return pickPending
	}
	status := p.statuses[0]
	if len(p.statuses) > 1 {
		p.statuses = p.statuses[1:]
	}
	return status
}

func (p *fakePick) cancel() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cancelled = true
}

func TestWaitForPickResults(t *testing.T) {
	cases := map[string]struct {
		statuses []pickStatus
		want     string
	}{
		"selected":  {[]pickStatus{pickPending, pickSelected}, ""},
		"cancelled": {[]pickStatus{pickPending, pickCancelled}, "screen capture unavailable: screen sharing was cancelled"},
		"failed":    {[]pickStatus{pickFailed}, "screen capture unavailable: cannot capture the screen"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			idles := 0
			err := waitForPick(context.Background(), &fakePick{statuses: c.statuses}, func() { idles++ })
			if c.want == "" {
				if err != nil {
					t.Fatalf("Expected selection, got: %v", err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Fatalf("Expected %q, got: %v", c.want, err)
			}
		})
	}
}

func TestWaitForPickCancelsPickerWhenContextEnds(t *testing.T) {
	pick := &fakePick{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- waitForPick(ctx, pick, func() {}) }()

	time.Sleep(3 * FrameInterval)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Expected context.Canceled, got: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Expected waitForPick to return within 1 s after cancel")
	}
	pick.mu.Lock()
	defer pick.mu.Unlock()
	if !pick.cancelled {
		t.Fatal("Expected the picker to be cancelled")
	}
}

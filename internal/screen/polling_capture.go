package screen

import (
	"context"
	"time"
)

const firstPictureTimeout = 10 * time.Second

type sourceState int

const (
	sourceNoFrame sourceState = iota
	sourceNewFrame
	sourceInterrupted
	sourceGone
)

type frameSource interface {
	poll(latest *Frame) (sourceState, error)
	close()
}

type pollingCapturer struct {
	source  frameSource
	ticker  *time.Ticker
	started time.Time
	latest  Frame
	black   Frame
	closed  bool
}

func newPollingCapturer(source frameSource) *pollingCapturer {
	return &pollingCapturer{
		source:  source,
		ticker:  time.NewTicker(FrameInterval),
		started: time.Now(),
	}
}

func (c *pollingCapturer) Next(ctx context.Context) (Frame, error) {
	for {
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case <-c.ticker.C:
		}

		state, err := c.source.poll(&c.latest)
		if err != nil {
			return Frame{}, err
		}
		switch state {
		case sourceGone:
			return Frame{}, captureUnavailable("the screen capture stopped")
		case sourceInterrupted:
			if c.latest.Width == 0 {
				c.started = time.Now()
				continue
			}
			return c.blackFrame(), nil
		case sourceNewFrame:
			if err := checkFrameSize(c.latest.Width, c.latest.Height); err != nil {
				return Frame{}, captureUnavailable(err.Error())
			}
			return c.latest, nil
		default:
			if c.latest.Width == 0 {
				if time.Since(c.started) > firstPictureTimeout {
					return Frame{}, captureUnavailable("no picture from the screen capture")
				}
				continue
			}
			return c.latest, nil
		}
	}
}

func (c *pollingCapturer) blackFrame() Frame {
	width, height := c.latest.Width, c.latest.Height
	if c.black.Width != width || c.black.Height != height {
		c.black = Frame{
			Width:  width,
			Height: height,
			Stride: width * 4,
			Format: PixelFormatBGRX,
			Pixels: make([]byte, width*4*height),
		}
	}
	return c.black
}

func (c *pollingCapturer) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	c.ticker.Stop()
	c.source.close()
	return nil
}

type pickStatus int

const (
	pickPending pickStatus = iota
	pickSelected
	pickCancelled
	pickFailed
)

type pendingPick interface {
	status() pickStatus
	cancel()
}

func waitForPick(ctx context.Context, pick pendingPick, idle func()) error {
	ticker := time.NewTicker(FrameInterval)
	defer ticker.Stop()
	for {
		switch pick.status() {
		case pickSelected:
			return nil
		case pickCancelled:
			return captureUnavailable("screen sharing was cancelled")
		case pickFailed:
			return captureUnavailable("cannot capture the screen")
		}
		select {
		case <-ctx.Done():
			pick.cancel()
			return ctx.Err()
		case <-ticker.C:
			idle()
		}
	}
}

// Package screen captures the host's screen, encodes it as H.264 and shows
// it on the joiner. Screen content stays in memory: it is never written to
// disk or logged.
package screen

import (
	"context"
	"errors"
	"time"
)

const (
	FrameRate     = 30
	FrameInterval = time.Second / FrameRate
	Bitrate       = 2_000_000

	MaxWidth  = 7680
	MaxHeight = 4320

	captureUnavailablePrefix = "screen capture unavailable: "
	encoderFailedPrefix      = "screen encoder failed: "
	viewerUnavailablePrefix  = "screen viewer unavailable: "
)

type PixelFormat int

const (
	PixelFormatBGRX PixelFormat = iota
	PixelFormatRGBX
)

// Frame holds 4 bytes per pixel. Pixels is only valid until the next call
// to Capturer.Next.
type Frame struct {
	Width  int
	Height int
	Stride int
	Format PixelFormat
	Pixels []byte
}

type Capturer interface {
	Next(ctx context.Context) (Frame, error)
	Close() error
}

// Encoder returns Annex B H.264 access units. An empty result means the
// encoder skipped the frame.
type Encoder interface {
	Encode(frame Frame) ([]byte, error)
	ForceKeyframe()
	Close() error
}

// Viewer decodes and shows H.264 access units. Done is closed when the
// window is closed; Err then says why, and is nil when the user closed it.
type Viewer interface {
	Show(accessUnit []byte) error
	Done() <-chan struct{}
	Err() error
	Close() error
}

var ErrPictureLost = errors.New("screen: picture lost")

func captureUnavailable(detail string) error {
	return errors.New(captureUnavailablePrefix + detail)
}

func encoderFailed(detail string) error {
	return errors.New(encoderFailedPrefix + detail)
}

func viewerUnavailable(detail string) error {
	return errors.New(viewerUnavailablePrefix + detail)
}

func checkFrameSize(width, height int) error {
	if width < 2 || height < 2 || width > MaxWidth || height > MaxHeight {
		return errors.New("unsupported picture size")
	}
	return nil
}

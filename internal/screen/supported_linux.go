//go:build linux && cgo

package screen

import (
	"context"
	"os"
)

const Supported = true

func CheckCapture() error {
	if !hasGraphicalSession() {
		return captureUnavailable("no graphical session")
	}
	return checkScreenCastPortal()
}

func CheckViewer() error {
	if !hasGraphicalSession() {
		return viewerUnavailable("no graphical session")
	}
	return nil
}

func NewCapturer(ctx context.Context) (Capturer, error) {
	stream, err := openScreenCast(ctx)
	if err != nil {
		return nil, err
	}
	capturer, err := newPipeWireCapturer(stream)
	if err != nil {
		stream.close()
		return nil, err
	}
	return capturer, nil
}

func hasGraphicalSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

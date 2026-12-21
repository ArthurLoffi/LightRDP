//go:build !(windows && amd64) && !(linux && cgo)

package screen

import "context"

const Supported = false

func CheckCapture() error {
	return captureUnavailable("not supported on this system")
}

func CheckViewer() error {
	return viewerUnavailable("not supported on this system")
}

func NewCapturer(ctx context.Context) (Capturer, error) {
	return nil, CheckCapture()
}

func NewEncoder() (Encoder, error) {
	return nil, encoderFailed("not supported on this system")
}

func NewViewer(title string) (Viewer, error) {
	return nil, CheckViewer()
}

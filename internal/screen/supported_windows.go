//go:build windows && amd64

package screen

const Supported = true

func CheckCapture() error {
	becomeDPIAware()
	if !hasInteractiveDesktop() {
		return captureUnavailable("no interactive desktop")
	}
	if err := checkCaptureSupported(); err != nil {
		return err
	}
	return checkEncoderAvailable()
}

func CheckViewer() error {
	if !hasInteractiveDesktop() {
		return viewerUnavailable("no interactive desktop")
	}
	return checkDecoderAvailable()
}

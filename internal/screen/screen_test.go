package screen

import (
	"strings"
	"testing"
)

func TestErrorPrefixes(t *testing.T) {
	cases := map[string]error{
		"screen capture unavailable: detail": captureUnavailable("detail"),
		"screen encoder failed: detail":      encoderFailed("detail"),
		"screen viewer unavailable: detail":  viewerUnavailable("detail"),
	}
	for want, err := range cases {
		if err.Error() != want {
			t.Fatalf("Expected %q, got: %q", want, err.Error())
		}
	}
}

func TestCheckFrameSize(t *testing.T) {
	valid := [][2]int{{2, 2}, {1920, 1080}, {MaxWidth, MaxHeight}}
	for _, size := range valid {
		if err := checkFrameSize(size[0], size[1]); err != nil {
			t.Fatalf("Expected %dx%d accepted, got: %v", size[0], size[1], err)
		}
	}
	invalid := [][2]int{{0, 0}, {1, 1080}, {1920, 1}, {MaxWidth + 1, 1080}, {1920, MaxHeight + 1}, {-2, 2}}
	for _, size := range invalid {
		err := checkFrameSize(size[0], size[1])
		if err == nil || !strings.Contains(err.Error(), "unsupported picture size") {
			t.Fatalf("Expected %dx%d refused, got: %v", size[0], size[1], err)
		}
	}
}

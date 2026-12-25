//go:build linux && cgo

package screen

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testFrame(width, height int, format PixelFormat, red, green, blue byte) Frame {
	stride := width*4 + 16
	pixels := make([]byte, stride*height)
	r, b := 2, 0
	if format == PixelFormatRGBX {
		r, b = 0, 2
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			p := pixels[y*stride+x*4:]
			p[r], p[1], p[b], p[3] = red, green, blue, 255
		}
	}
	return Frame{Width: width, Height: height, Stride: stride, Format: format, Pixels: pixels}
}

func nalTypes(accessUnit []byte) []byte {
	var types []byte
	for _, nal := range bytes.Split(accessUnit, []byte{0, 0, 1})[1:] {
		if len(nal) > 0 {
			types = append(types, nal[0]&0x1f)
		}
	}
	return types
}

func newTestEncoder(t *testing.T) Encoder {
	t.Helper()

	encoder, err := NewEncoder()
	if err != nil {
		t.Fatalf("Expected encoder, got: %v", err)
	}
	t.Cleanup(func() { _ = encoder.Close() })
	return encoder
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	for _, format := range []PixelFormat{PixelFormatBGRX, PixelFormatRGBX} {
		encoder := newTestEncoder(t)
		decoder, err := newDecoder()
		if err != nil {
			t.Fatalf("Expected decoder, got: %v", err)
		}
		t.Cleanup(decoder.close)

		accessUnit, err := encoder.Encode(testFrame(320, 241, format, 200, 40, 30))
		if err != nil {
			t.Fatalf("Expected encoded frame, got: %v", err)
		}
		if !bytes.Contains(nalTypes(accessUnit), []byte{5}) {
			t.Fatalf("Expected first frame to be a keyframe, got NAL types: %v", nalTypes(accessUnit))
		}

		picture, err := decoder.decode(accessUnit)
		if err != nil || picture == nil {
			t.Fatalf("Expected decoded picture, got: %v, %v", picture, err)
		}
		if size := picture.Bounds().Size(); size.X != 320 || size.Y != 240 {
			t.Fatalf("Expected 320x240 picture, got: %v", size)
		}
		pixel := picture.RGBAAt(160, 120)
		if absDiff(pixel.R, 200) > 12 || absDiff(pixel.G, 40) > 12 || absDiff(pixel.B, 30) > 12 {
			t.Fatalf("Expected color near (200, 40, 30), got: %v", pixel)
		}
	}
}

func TestForceKeyframe(t *testing.T) {
	encoder := newTestEncoder(t)
	frame := testFrame(64, 64, PixelFormatBGRX, 10, 20, 30)
	if _, err := encoder.Encode(frame); err != nil {
		t.Fatalf("Expected encoded frame, got: %v", err)
	}
	next, err := encoder.Encode(testFrame(64, 64, PixelFormatBGRX, 12, 20, 30))
	if err != nil {
		t.Fatalf("Expected encoded frame, got: %v", err)
	}
	if bytes.Contains(nalTypes(next), []byte{5}) {
		t.Fatalf("Expected no keyframe without request, got NAL types: %v", nalTypes(next))
	}

	encoder.ForceKeyframe()
	forced, err := encoder.Encode(testFrame(64, 64, PixelFormatBGRX, 14, 20, 30))
	if err != nil {
		t.Fatalf("Expected encoded frame, got: %v", err)
	}
	if !bytes.Contains(nalTypes(forced), []byte{5}) {
		t.Fatalf("Expected keyframe after ForceKeyframe, got NAL types: %v", nalTypes(forced))
	}
}

func TestEncoderFollowsSizeChange(t *testing.T) {
	encoder := newTestEncoder(t)
	decoder, err := newDecoder()
	if err != nil {
		t.Fatalf("Expected decoder, got: %v", err)
	}
	t.Cleanup(decoder.close)

	for _, size := range [][2]int{{64, 64}, {128, 96}} {
		accessUnit, err := encoder.Encode(testFrame(size[0], size[1], PixelFormatBGRX, 90, 90, 90))
		if err != nil {
			t.Fatalf("Expected encoded frame, got: %v", err)
		}
		picture, err := decoder.decode(accessUnit)
		if err != nil || picture == nil {
			t.Fatalf("Expected decoded picture, got: %v, %v", picture, err)
		}
		if got := picture.Bounds().Size(); got.X != size[0] || got.Y != size[1] {
			t.Fatalf("Expected %dx%d, got: %v", size[0], size[1], got)
		}
	}
}

func TestEncoderRejectsInvalidFrames(t *testing.T) {
	encoder := newTestEncoder(t)
	cases := []Frame{
		{Width: MaxWidth + 2, Height: 64, Stride: (MaxWidth + 2) * 4, Pixels: make([]byte, 4)},
		{Width: 64, Height: 64, Stride: 64, Pixels: make([]byte, 64*64)},
		{Width: 64, Height: 64, Stride: 256, Pixels: make([]byte, 256)},
	}
	for _, frame := range cases {
		_, err := encoder.Encode(frame)
		if err == nil || !strings.HasPrefix(err.Error(), "screen encoder failed: ") {
			t.Fatalf("Expected 'screen encoder failed: ...', got: %v", err)
		}
	}
}

func TestDecoderReportsPictureLost(t *testing.T) {
	encoder := newTestEncoder(t)
	if _, err := encoder.Encode(testFrame(64, 64, PixelFormatBGRX, 1, 2, 3)); err != nil {
		t.Fatalf("Expected encoded frame, got: %v", err)
	}
	delta, err := encoder.Encode(testFrame(64, 64, PixelFormatBGRX, 5, 2, 3))
	if err != nil {
		t.Fatalf("Expected encoded frame, got: %v", err)
	}

	if bytes.Contains(nalTypes(delta), []byte{5}) {
		t.Fatalf("Expected a frame that depends on the previous one, got NAL types: %v", nalTypes(delta))
	}

	decoder, err := newDecoder()
	if err != nil {
		t.Fatalf("Expected decoder, got: %v", err)
	}
	t.Cleanup(decoder.close)
	if _, err := decoder.decode(delta); !errors.Is(err, ErrPictureLost) {
		t.Fatalf("Expected ErrPictureLost without a keyframe, got: %v", err)
	}
}

func absDiff(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestDecoderRejectsLargePictures(t *testing.T) {
	decoder, err := newDecoder()
	if err != nil {
		t.Fatalf("Expected decoder, got: %v", err)
	}
	t.Cleanup(decoder.close)

	sps := testSPS{profile: 66, widthMacroblocks: 512, heightMapUnits: 272, frameOnly: true}
	_, err = decoder.decode(annexB(sps.bytes(), []byte{0x68, 0xce, 0x3c, 0x80}))
	if err == nil || err.Error() != "screen viewer unavailable: unsupported picture size" {
		t.Fatalf("Expected 'screen viewer unavailable: unsupported picture size', got: %v", err)
	}
}

func TestDecoderReadsCommittedTestVector(t *testing.T) {
	accessUnit, err := os.ReadFile(filepath.Join("testdata", "openh264_keyframe_320x240.h264"))
	if err != nil {
		t.Fatalf("Expected test vector, got: %v", err)
	}
	decoder, err := newDecoder()
	if err != nil {
		t.Fatalf("Expected decoder, got: %v", err)
	}
	t.Cleanup(decoder.close)

	picture, err := decoder.decode(accessUnit)
	if err != nil || picture == nil {
		t.Fatalf("Expected decoded picture, got: %v, %v", picture, err)
	}
	if size := picture.Bounds().Size(); size.X != 320 || size.Y != 240 {
		t.Fatalf("Expected 320x240 picture, got: %v", size)
	}
	pixel := picture.RGBAAt(160, 120)
	if absDiff(pixel.R, 200) > 12 || absDiff(pixel.G, 40) > 12 || absDiff(pixel.B, 30) > 12 {
		t.Fatalf("Expected color near (200, 40, 30), got: %v", pixel)
	}
}

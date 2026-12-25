//go:build windows && amd64

package screen

import (
	"bytes"
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func requireMediaFoundationH264(t *testing.T) {
	t.Helper()
	if checkEncoderAvailable() != nil || checkDecoderAvailable() != nil {
		t.Skip("Media Foundation H.264 is not installed on this system")
	}
}

func windowsNALTypes(accessUnit []byte) []byte {
	var types []byte
	for _, unit := range splitAnnexB(accessUnit) {
		types = append(types, nalType(unit))
	}
	return types
}

func newWindowsTestEncoder(t *testing.T) Encoder {
	t.Helper()
	encoder, err := NewEncoder()
	if err != nil {
		t.Fatalf("Expected encoder, got: %v", err)
	}
	t.Cleanup(func() { _ = encoder.Close() })
	return encoder
}

func newWindowsTestDecoder(t *testing.T) *mediaFoundationDecoder {
	t.Helper()
	decoder, err := newDecoder()
	if err != nil {
		t.Fatalf("Expected decoder, got: %v", err)
	}
	t.Cleanup(decoder.close)
	return decoder
}

func encodeUntilOutput(t *testing.T, encoder Encoder, frame Frame) []byte {
	t.Helper()
	for range 10 {
		accessUnit, err := encoder.Encode(frame)
		if err != nil {
			t.Fatalf("Expected encoded frame, got: %v", err)
		}
		if len(accessUnit) > 0 {
			return accessUnit
		}
	}
	t.Fatal("Expected encoder output within 10 frames")
	return nil
}

func decodeFrames(t *testing.T, encoder Encoder, decoder *mediaFoundationDecoder, frame Frame) *image.RGBA {
	t.Helper()
	for range 10 {
		accessUnit, err := encoder.Encode(frame)
		if err != nil {
			t.Fatalf("Expected encoded frame, got: %v", err)
		}
		picture, err := decoder.decode(accessUnit)
		if err != nil {
			t.Fatalf("Expected decoded picture, got: %v", err)
		}
		if picture != nil {
			return picture
		}
	}
	t.Fatal("Expected a decoded picture within 10 frames")
	return nil
}

func TestMediaFoundationEncoderProducesConstrainedBaseline(t *testing.T) {
	requireMediaFoundationH264(t)
	encoder := newWindowsTestEncoder(t)

	accessUnit := encodeUntilOutput(t, encoder, solidFrame(320, 240, PixelFormatBGRX, 200, 40, 30))
	if !bytes.HasPrefix(accessUnit, []byte{0, 0, 0, 1}) && !bytes.HasPrefix(accessUnit, []byte{0, 0, 1}) {
		t.Fatalf("Expected Annex B output, got: % x", accessUnit[:min(8, len(accessUnit))])
	}
	types := windowsNALTypes(accessUnit)
	if !bytes.Contains(types, []byte{nalTypeSPS}) || !bytes.Contains(types, []byte{nalTypeIDR}) {
		t.Fatalf("Expected SPS and keyframe in the first output, got NAL types: %v", types)
	}
	for _, unit := range splitAnnexB(accessUnit) {
		if nalType(unit) == nalTypeSPS && unit[1] != h264ProfileBaseline {
			t.Fatalf("Expected baseline profile, got profile_idc: %d", unit[1])
		}
	}
}

func TestMediaFoundationRoundTrip(t *testing.T) {
	requireMediaFoundationH264(t)
	for _, format := range []PixelFormat{PixelFormatBGRX, PixelFormatRGBX} {
		encoder := newWindowsTestEncoder(t)
		decoder := newWindowsTestDecoder(t)

		frame := solidFrame(320, 241, format, 200, 40, 30)
		picture := decodeFrames(t, encoder, decoder, frame)
		if size := picture.Bounds().Size(); size.X != 320 || size.Y != 240 {
			t.Fatalf("Expected 320x240 picture, got: %v", size)
		}
		pixel := picture.RGBAAt(160, 120)
		if absDifference(pixel.R, 200) > 16 || absDifference(pixel.G, 40) > 16 || absDifference(pixel.B, 30) > 16 {
			t.Fatalf("Expected color near (200, 40, 30), got: %v", pixel)
		}
	}
}

func TestMediaFoundationKeyframeOnRequest(t *testing.T) {
	requireMediaFoundationH264(t)
	encoder := newWindowsTestEncoder(t)

	encodeUntilOutput(t, encoder, solidFrame(64, 64, PixelFormatBGRX, 10, 20, 30))
	delta := encodeUntilOutput(t, encoder, solidFrame(64, 64, PixelFormatBGRX, 12, 20, 30))
	if bytes.Contains(windowsNALTypes(delta), []byte{nalTypeIDR}) {
		t.Fatalf("Expected no keyframe without request, got NAL types: %v", windowsNALTypes(delta))
	}

	encoder.ForceKeyframe()
	forced := encodeUntilOutput(t, encoder, solidFrame(64, 64, PixelFormatBGRX, 14, 20, 30))
	types := windowsNALTypes(forced)
	if !bytes.Contains(types, []byte{nalTypeIDR}) || !bytes.Contains(types, []byte{nalTypeSPS}) {
		t.Fatalf("Expected keyframe with parameter sets after ForceKeyframe, got NAL types: %v", types)
	}
}

func TestMediaFoundationEncoderFollowsSizeChange(t *testing.T) {
	requireMediaFoundationH264(t)
	encoder := newWindowsTestEncoder(t)
	decoder := newWindowsTestDecoder(t)

	for _, size := range [][2]int{{64, 64}, {128, 96}} {
		picture := decodeFrames(t, encoder, decoder, solidFrame(size[0], size[1], PixelFormatBGRX, 90, 90, 90))
		if got := picture.Bounds().Size(); got.X != size[0] || got.Y != size[1] {
			t.Fatalf("Expected %dx%d, got: %v", size[0], size[1], got)
		}
	}
}

func TestMediaFoundationEncoderRejectsInvalidFrames(t *testing.T) {
	requireMediaFoundationH264(t)
	encoder := newWindowsTestEncoder(t)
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

type silentEncoderTransform struct {
	mu             sync.Mutex
	inputs         int
	outputRequests int
	released       bool
}

func (t *silentEncoderTransform) setCodecValue(*windows.GUID, uint16, uint64) bool {
	return true
}

func (t *silentEncoderTransform) processInput(*comObject) uint32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.inputs++
	return 0
}

func (t *silentEncoderTransform) processOutput(int) ([]byte, uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.outputRequests++
	return nil, mfTransformNeedMoreInput
}

func (t *silentEncoderTransform) release() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.released = true
}

func (t *silentEncoderTransform) counts() (inputs, outputRequests int, released bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.inputs, t.outputRequests, t.released
}

func TestMediaFoundationEncodeDoesNotWaitForOutput(t *testing.T) {
	requireMediaFoundationH264(t)
	transform := &silentEncoderTransform{}
	saved := openEncoderTransform
	t.Cleanup(func() { openEncoderTransform = saved })
	openEncoderTransform = func(int, int) (encoderTransform, error) { return transform, nil }

	encoder, err := NewEncoder()
	if err != nil {
		t.Fatalf("Expected encoder, got: %v", err)
	}
	frame := solidFrame(64, 64, PixelFormatBGRX, 50, 60, 70)
	encodeWithoutOutput := func() {
		accessUnit, err := encoder.Encode(frame)
		if err != nil {
			t.Fatalf("Expected no error while the encoder has no output, got: %v", err)
		}
		if accessUnit != nil {
			t.Fatalf("Expected no access unit while the encoder has no output, got: %v", accessUnit)
		}
	}
	encodeWithoutOutput()

	const frames = 30
	started := time.Now()
	for range frames {
		encodeWithoutOutput()
	}
	if average := time.Since(started) / frames; average > FrameInterval {
		t.Fatalf("Expected Encode to return within one frame interval, got an average of %v", average)
	}
	inputs, outputRequests, _ := transform.counts()
	if inputs != frames+1 || outputRequests != frames+1 {
		t.Fatalf("Expected %d inputs and %d output requests, got: %d and %d", frames+1, frames+1, inputs, outputRequests)
	}
	if err := encoder.Close(); err != nil {
		t.Fatalf("Expected no error on Close, got: %v", err)
	}
	if _, _, released := transform.counts(); !released {
		t.Fatal("Expected Close to release the encoder transform")
	}
}

func TestMediaFoundationEncoderWorksFromSeveralGoroutines(t *testing.T) {
	requireMediaFoundationH264(t)
	encoder := newWindowsTestEncoder(t)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			if _, err := encoder.Encode(solidFrame(64, 64, PixelFormatBGRX, byte(i*40), 20, 30)); err != nil {
				t.Errorf("Expected encoded frame, got: %v", err)
			}
		}()
	}
	wg.Wait()
}

func TestMediaFoundationDecoderReadsOpenH264Output(t *testing.T) {
	requireMediaFoundationH264(t)
	accessUnit, err := os.ReadFile(filepath.Join("testdata", "openh264_keyframe_320x240.h264"))
	if err != nil {
		t.Fatalf("Expected test vector, got: %v", err)
	}
	decoder := newWindowsTestDecoder(t)

	picture, err := decoder.decode(accessUnit)
	for attempt := 0; picture == nil && err == nil && attempt < 5; attempt++ {
		picture, err = decoder.decode(accessUnit)
	}
	if err != nil || picture == nil {
		t.Fatalf("Expected decoded picture, got: %v, %v", picture, err)
	}
	if size := picture.Bounds().Size(); size.X != 320 || size.Y != 240 {
		t.Fatalf("Expected 320x240 picture, got: %v", size)
	}
	pixel := picture.RGBAAt(160, 120)
	if absDifference(pixel.R, 200) > 16 || absDifference(pixel.G, 40) > 16 || absDifference(pixel.B, 30) > 16 {
		t.Fatalf("Expected color near (200, 40, 30), got: %v", pixel)
	}
}

func TestMediaFoundationDecoderRejectsLargePictures(t *testing.T) {
	requireMediaFoundationH264(t)
	decoder := newWindowsTestDecoder(t)
	sps := testSPS{profile: 66, widthMacroblocks: 512, heightMapUnits: 272, frameOnly: true}
	_, err := decoder.decode(annexB(sps.bytes(), []byte{0x68, 0xce, 0x3c, 0x80}))
	if err == nil || err.Error() != "screen viewer unavailable: unsupported picture size" {
		t.Fatalf("Expected 'screen viewer unavailable: unsupported picture size', got: %v", err)
	}
}

func TestMediaFoundationDecoderSurvivesGarbage(t *testing.T) {
	requireMediaFoundationH264(t)
	decoder := newWindowsTestDecoder(t)
	inputs := [][]byte{
		{0, 0, 0, 1, 0x65, 0xff, 0xff, 0xff},
		{0, 0, 0, 1, 0x41, 0x9a, 0x00},
		bytes.Repeat([]byte{0xde, 0xad, 0xbe, 0xef}, 256),
	}
	for _, input := range inputs {
		picture, err := decoder.decode(input)
		if picture != nil {
			t.Fatalf("Expected no picture from garbage, got: %v", picture.Bounds())
		}
		if err != nil && !errors.Is(err, ErrPictureLost) {
			t.Fatalf("Expected ErrPictureLost or no picture, got: %v", err)
		}
	}
}

func TestMissingEncoderAndDecoderAreReported(t *testing.T) {
	savedEncoder, savedDecoder := h264EncoderCLSID, h264DecoderCLSID
	t.Cleanup(func() { h264EncoderCLSID, h264DecoderCLSID = savedEncoder, savedDecoder })
	h264EncoderCLSID = mustGUID("{00000000-1111-2222-3333-444444444444}")
	h264DecoderCLSID = mustGUID("{00000000-1111-2222-3333-555555555555}")

	if err := checkEncoderAvailable(); err == nil || err.Error() != "screen encoder failed: no H.264 encoder" {
		t.Fatalf("Expected 'screen encoder failed: no H.264 encoder', got: %v", err)
	}
	if err := checkDecoderAvailable(); err == nil || err.Error() != "screen viewer unavailable: no H.264 decoder" {
		t.Fatalf("Expected 'screen viewer unavailable: no H.264 decoder', got: %v", err)
	}
	if _, err := newDecoder(); err == nil || err.Error() != "screen viewer unavailable: no H.264 decoder" {
		t.Fatalf("Expected 'screen viewer unavailable: no H.264 decoder', got: %v", err)
	}
	encoder, err := NewEncoder()
	if err != nil {
		t.Fatalf("Expected encoder shell, got: %v", err)
	}
	defer func() { _ = encoder.Close() }()
	if _, err := encoder.Encode(solidFrame(64, 64, PixelFormatBGRX, 1, 2, 3)); err == nil || err.Error() != "screen encoder failed: no H.264 encoder" {
		t.Fatalf("Expected 'screen encoder failed: no H.264 encoder', got: %v", err)
	}
}

func TestNewCapturerReturnsWhenContextIsCancelled(t *testing.T) {
	if !hasInteractiveDesktop() {
		t.Skip("needs an interactive desktop")
	}
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		started := time.Now()
		capturer, err := NewCapturer(ctx)
		if err == nil {
			_ = capturer.Close()
			t.Fatal("Expected NewCapturer to fail when the context is cancelled")
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("Expected NewCapturer to return within 1 s, got: %v", elapsed)
		}
	}
}

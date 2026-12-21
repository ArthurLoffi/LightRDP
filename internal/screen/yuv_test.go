package screen

import (
	"strings"
	"testing"
)

func solidFrame(width, height int, format PixelFormat, red, green, blue byte) Frame {
	stride := width*4 + 8
	pixels := make([]byte, stride*height)
	r, b := 2, 0
	if format == PixelFormatRGBX {
		r, b = 0, 2
	}
	for y := range height {
		for x := range width {
			p := pixels[y*stride+x*4:]
			p[r], p[1], p[b], p[3] = red, green, blue, 255
		}
	}
	return Frame{Width: width, Height: height, Stride: stride, Format: format, Pixels: pixels}
}

func TestNV12RoundTripKeepsColor(t *testing.T) {
	for _, format := range []PixelFormat{PixelFormatBGRX, PixelFormatRGBX} {
		frame := solidFrame(64, 48, format, 200, 40, 30)
		nv12 := make([]byte, nv12Size(64, 48))
		bgrxToNV12(frame, 64, 48, nv12)

		layout := nv12Layout{width: 64, height: 48, allocHeight: 48, stride: 64}
		if err := layout.check(len(nv12)); err != nil {
			t.Fatalf("Expected valid layout, got: %v", err)
		}
		picture := nv12ToRGBA(nv12, layout)
		pixel := picture.RGBAAt(32, 24)
		if absDifference(pixel.R, 200) > 6 || absDifference(pixel.G, 40) > 6 || absDifference(pixel.B, 30) > 6 || pixel.A != 255 {
			t.Fatalf("Expected color near (200, 40, 30), got: %v", pixel)
		}
	}
}

func TestNV12ToRGBAUsesStrideAndAllocatedHeight(t *testing.T) {
	layout := nv12Layout{width: 4, height: 2, allocHeight: 16, stride: 32}
	src := make([]byte, layout.stride*layout.allocHeight*3/2)
	for i := range layout.stride * layout.allocHeight {
		src[i] = 235
	}
	uv := src[layout.stride*layout.allocHeight:]
	for i := range uv {
		uv[i] = 128
	}
	picture := nv12ToRGBA(src, layout)
	if size := picture.Bounds().Size(); size.X != 4 || size.Y != 2 {
		t.Fatalf("Expected 4x2 picture, got: %v", size)
	}
	if pixel := picture.RGBAAt(3, 1); pixel.R != 255 || pixel.G != 255 || pixel.B != 255 {
		t.Fatalf("Expected white, got: %v", pixel)
	}
}

func TestNV12LayoutRejectsUnsafeLayouts(t *testing.T) {
	cases := map[string]struct {
		layout nv12Layout
		length int
		want   string
	}{
		"too large":         {nv12Layout{width: MaxWidth + 2, height: 64, allocHeight: 64, stride: MaxWidth + 2}, 1 << 30, "unsupported picture size"},
		"too small":         {nv12Layout{width: 1, height: 64, allocHeight: 64, stride: 64}, 1 << 20, "unsupported picture size"},
		"short stride":      {nv12Layout{width: 64, height: 64, allocHeight: 64, stride: 32}, 1 << 20, "cannot decode the picture"},
		"negative stride":   {nv12Layout{width: 64, height: 64, allocHeight: 64, stride: -64}, 1 << 20, "cannot decode the picture"},
		"short allocation":  {nv12Layout{width: 64, height: 64, allocHeight: 32, stride: 64}, 1 << 20, "cannot decode the picture"},
		"short buffer":      {nv12Layout{width: 64, height: 64, allocHeight: 64, stride: 64}, 64*64*3/2 - 1, "cannot decode the picture"},
		"huge alloc height": {nv12Layout{width: 64, height: 64, allocHeight: 1 << 20, stride: 64}, 1 << 30, "cannot decode the picture"},
		"odd height":        {nv12Layout{width: 64, height: 63, allocHeight: 63, stride: 64}, 64 * 63 * 3 / 2, "cannot decode the picture"},
		"odd width":         {nv12Layout{width: 63, height: 64, allocHeight: 64, stride: 63}, 63 * 64 * 3 / 2, "cannot decode the picture"},
		"odd alloc height":  {nv12Layout{width: 64, height: 62, allocHeight: 63, stride: 64}, 64 * 63 * 3 / 2, "cannot decode the picture"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := c.layout.check(c.length)
			if err == nil || !strings.HasPrefix(err.Error(), "screen viewer unavailable: ") || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Expected 'screen viewer unavailable: %s', got: %v", c.want, err)
			}
		})
	}
}

func absDifference(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestNV12ToRGBAAcceptsEveryCheckedLayout(t *testing.T) {
	for width := 2; width <= 9; width++ {
		for height := 2; height <= 9; height++ {
			for allocHeight := height; allocHeight <= height+3; allocHeight++ {
				for stride := width; stride <= width+3; stride++ {
					layout := nv12Layout{width: width, height: height, allocHeight: allocHeight, stride: stride}
					if layout.checkGeometry() != nil {
						continue
					}
					src := make([]byte, layout.length())
					if err := layout.check(len(src)); err != nil {
						t.Fatalf("Expected %+v accepted with its own length, got: %v", layout, err)
					}
					func() {
						defer func() {
							if r := recover(); r != nil {
								t.Fatalf("Expected %+v converted without panic, got: %v", layout, r)
							}
						}()
						nv12ToRGBA(src, layout)
					}()
				}
			}
		}
	}
}

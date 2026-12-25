package screen

import "image"

func nv12Size(width, height int) int {
	return width*height + width*height/2
}

func bgrxToNV12(frame Frame, width, height int, dst []byte) {
	rIndex, bIndex := 2, 0
	if frame.Format == PixelFormatRGBX {
		rIndex, bIndex = 0, 2
	}
	yPlane := dst[:width*height]
	uvPlane := dst[width*height : nv12Size(width, height)]

	for row := range height {
		line := frame.Pixels[row*frame.Stride:]
		out := yPlane[row*width:]
		for col := range width {
			p := line[col*4:]
			r, g, b := int(p[rIndex]), int(p[1]), int(p[bIndex])
			out[col] = byte(((66*r + 129*g + 25*b + 128) >> 8) + 16)
		}
	}
	for row := range height / 2 {
		line0 := frame.Pixels[row*2*frame.Stride:]
		line1 := frame.Pixels[(row*2+1)*frame.Stride:]
		out := uvPlane[row*width:]
		for col := range width / 2 {
			p00, p01 := line0[col*8:], line0[col*8+4:]
			p10, p11 := line1[col*8:], line1[col*8+4:]
			r := (int(p00[rIndex]) + int(p01[rIndex]) + int(p10[rIndex]) + int(p11[rIndex])) / 4
			g := (int(p00[1]) + int(p01[1]) + int(p10[1]) + int(p11[1])) / 4
			b := (int(p00[bIndex]) + int(p01[bIndex]) + int(p10[bIndex]) + int(p11[bIndex])) / 4
			out[col*2] = byte(((-38*r - 74*g + 112*b + 128) >> 8) + 128)
			out[col*2+1] = byte(((112*r - 94*g - 18*b + 128) >> 8) + 128)
		}
	}
}

type nv12Layout struct {
	width       int
	height      int
	allocHeight int
	stride      int
}

func (l nv12Layout) checkGeometry() error {
	if err := checkFrameSize(l.width, l.height); err != nil {
		return viewerUnavailable(err.Error())
	}
	if l.width%2 != 0 || l.height%2 != 0 || l.allocHeight%2 != 0 {
		return viewerUnavailable("cannot decode the picture")
	}
	if l.stride < l.width || l.allocHeight < l.height || l.allocHeight > MaxHeight+64 || l.stride > MaxWidth*4 {
		return viewerUnavailable("cannot decode the picture")
	}
	return nil
}

func (l nv12Layout) length() int {
	return l.stride * l.allocHeight * 3 / 2
}

func (l nv12Layout) check(length int) error {
	if err := l.checkGeometry(); err != nil {
		return err
	}
	if length < l.length() {
		return viewerUnavailable("cannot decode the picture")
	}
	return nil
}

func clampByte(value int) uint8 {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return uint8(value)
}

func nv12ToRGBA(src []byte, layout nv12Layout) *image.RGBA {
	picture := image.NewRGBA(image.Rect(0, 0, layout.width, layout.height))
	uvPlane := src[layout.stride*layout.allocHeight:]
	for row := range layout.height {
		yLine := src[row*layout.stride:]
		uvLine := uvPlane[(row/2)*layout.stride:]
		out := picture.Pix[row*picture.Stride:]
		for col := range layout.width {
			c := 298 * (int(yLine[col]) - 16)
			u := int(uvLine[(col/2)*2]) - 128
			v := int(uvLine[(col/2)*2+1]) - 128
			out[col*4] = clampByte((c + 409*v + 128) >> 8)
			out[col*4+1] = clampByte((c - 100*u - 208*v + 128) >> 8)
			out[col*4+2] = clampByte((c + 516*u + 128) >> 8)
			out[col*4+3] = 255
		}
	}
	return picture
}

//go:build (linux && cgo) || (windows && amd64)

package screen

import (
	"image"
	"image/color"
	"sync"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

type decoder interface {
	decode(accessUnit []byte) (*image.RGBA, error)
	close()
}

type gioViewer struct {
	window  *app.Window
	decoder decoder

	mu      sync.Mutex
	picture *image.RGBA
	err     error

	done      chan struct{}
	closeOnce sync.Once
}

func NewViewer(title string) (Viewer, error) {
	if err := CheckViewer(); err != nil {
		return nil, err
	}
	h264Decoder, err := newDecoder()
	if err != nil {
		return nil, err
	}
	window := new(app.Window)
	window.Option(app.Title(title), app.Size(1280, 720))

	v := &gioViewer{window: window, decoder: h264Decoder, done: make(chan struct{})}
	go v.run()
	return v, nil
}

func (v *gioViewer) run() {
	defer close(v.done)

	var ops op.Ops
	for {
		switch e := v.window.Event().(type) {
		case app.DestroyEvent:
			if e.Err != nil {
				v.mu.Lock()
				v.err = viewerUnavailable("cannot open a window")
				v.mu.Unlock()
			}
			return
		case app.FrameEvent:
			ops.Reset()
			v.draw(&ops, e.Size)
			e.Frame(&ops)
		}
	}
}

func (v *gioViewer) draw(ops *op.Ops, size image.Point) {
	paint.FillShape(ops, color.NRGBA{A: 255}, clip.Rect{Max: size}.Op())

	v.mu.Lock()
	picture := v.picture
	v.mu.Unlock()
	if picture == nil || size.X <= 0 || size.Y <= 0 {
		return
	}

	bounds := picture.Bounds().Size()
	scale := min(float32(size.X)/float32(bounds.X), float32(size.Y)/float32(bounds.Y))
	offset := f32.Pt(
		(float32(size.X)-float32(bounds.X)*scale)/2,
		(float32(size.Y)-float32(bounds.Y)*scale)/2,
	)
	transform := f32.AffineId().Scale(f32.Pt(0, 0), f32.Pt(scale, scale)).Offset(offset)
	defer op.Affine(transform).Push(ops).Pop()

	image := paint.NewImageOp(picture)
	image.Filter = paint.FilterLinear
	image.Add(ops)
	paint.PaintOp{}.Add(ops)
}

func (v *gioViewer) Show(accessUnit []byte) error {
	picture, err := v.decoder.decode(accessUnit)
	if err != nil || picture == nil {
		return err
	}
	v.mu.Lock()
	v.picture = picture
	v.mu.Unlock()
	v.window.Invalidate()
	return nil
}

func (v *gioViewer) Done() <-chan struct{} {
	return v.done
}

func (v *gioViewer) Err() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.err
}

func (v *gioViewer) Close() error {
	v.closeOnce.Do(func() {
		v.window.Perform(system.ActionClose)
		<-v.done
		v.decoder.close()
	})
	return nil
}

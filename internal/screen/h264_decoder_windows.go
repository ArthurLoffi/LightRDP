//go:build windows && amd64

package screen

import (
	"encoding/binary"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	maxOutputTypes   = 32
	videoAreaSize    = 16
	unknownLayoutLen = 1
)

var h264DecoderCLSID = mustGUID("{62CE7E72-4C71-4D20-B15D-452831A87D9D}")

type mediaFoundationDecoder struct {
	worker    *comWorker
	transform *mediaTransform
	layout    nv12Layout
	hasLayout bool
	frames    int64
	closed    bool
}

func checkDecoderAvailable() error {
	worker, err := startCOMWorker()
	if err != nil {
		return viewerUnavailable("cannot start the H.264 decoder")
	}
	defer worker.stop()
	var hr uint32
	worker.run(func() {
		var transform *mediaTransform
		transform, hr = newMediaTransform(&h264DecoderCLSID)
		transform.release()
	})
	if failed(hr) {
		return viewerUnavailable("no H.264 decoder")
	}
	return nil
}

func newDecoder() (*mediaFoundationDecoder, error) {
	worker, err := startCOMWorker()
	if err != nil {
		return nil, viewerUnavailable("cannot start the H.264 decoder")
	}
	d := &mediaFoundationDecoder{worker: worker}
	var startErr error
	worker.run(func() { startErr = d.start() })
	if startErr != nil {
		worker.stop()
		return nil, startErr
	}
	return d, nil
}

func (d *mediaFoundationDecoder) start() error {
	if err := startMediaFoundation(); err != nil {
		return viewerUnavailable("cannot start the H.264 decoder")
	}
	transform, hr := newMediaTransform(&h264DecoderCLSID)
	if failed(hr) {
		stopMediaFoundation()
		return viewerUnavailable("no H.264 decoder")
	}
	var attributes *comObject
	if !failed(transform.object.call(transformAttributes, uintptr(unsafe.Pointer(&attributes)))) && attributes != nil {
		attributes.call(attributesSetUINT32, uintptr(unsafe.Pointer(&mfLowLatency)), 1)
		attributes.release()
	}

	inputType, err := newMediaType(&mfVideoFormatH264, 0, 0)
	if err != nil {
		transform.release()
		stopMediaFoundation()
		return viewerUnavailable("cannot start the H.264 decoder")
	}
	inputOK := transform.setType(transformSetInput, inputType)
	inputType.release()
	if !inputOK || !selectNV12Output(transform) || !transform.startStreaming() {
		transform.release()
		stopMediaFoundation()
		return viewerUnavailable("cannot start the H.264 decoder")
	}
	d.transform = transform
	return nil
}

func selectNV12Output(transform *mediaTransform) bool {
	for index := range maxOutputTypes {
		var mediaType *comObject
		if failed(transform.object.call(transformOutputType, 0, uintptr(index), uintptr(unsafe.Pointer(&mediaType)))) {
			return false
		}
		var subtype windows.GUID
		hr := mediaType.call(attributesGetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&subtype)))
		selected := !failed(hr) && subtype == mfVideoFormatNV12 && transform.setType(transformSetOutput, mediaType)
		mediaType.release()
		if selected {
			return true
		}
	}
	return false
}

func (d *mediaFoundationDecoder) decode(accessUnit []byte) (*image.RGBA, error) {
	if len(accessUnit) == 0 {
		return nil, nil
	}
	if err := checkAccessUnitPictureSize(accessUnit); err != nil {
		return nil, err
	}
	if d.closed {
		return nil, viewerUnavailable("cannot decode the picture")
	}
	var picture *image.RGBA
	var err error
	d.worker.run(func() { picture, err = d.decodeOnWorker(accessUnit) })
	return picture, err
}

func (d *mediaFoundationDecoder) decodeOnWorker(accessUnit []byte) (*image.RGBA, error) {
	sample, err := newSample(accessUnit, d.frames)
	if err != nil {
		return nil, viewerUnavailable("cannot decode the picture")
	}
	defer sample.release()
	d.frames++

	var picture *image.RGBA
	hr := d.transform.processInput(sample)
	if hr == mfNotAccepting {
		if picture, err = d.drain(); err != nil {
			return nil, err
		}
		hr = d.transform.processInput(sample)
	}
	if failed(hr) {
		return nil, ErrPictureLost
	}
	latest, err := d.drain()
	if err != nil {
		return nil, err
	}
	if latest != nil {
		picture = latest
	}
	return picture, nil
}

func (d *mediaFoundationDecoder) drain() (*image.RGBA, error) {
	var picture *image.RGBA
	for range maxTransformOutputs {
		size := unknownLayoutLen
		if d.hasLayout {
			size = d.layout.length()
		}
		data, hr := d.transform.processOutput(size)
		switch {
		case hr == mfTransformNeedMoreInput:
			return picture, nil
		case hr == mfTransformStreamChange:
			d.hasLayout = false
			if !selectNV12Output(d.transform) {
				return nil, viewerUnavailable("cannot decode the picture")
			}
			if err := d.readLayout(); err != nil {
				return nil, err
			}
			continue
		case failed(hr):
			return nil, viewerUnavailable("cannot decode the picture")
		}
		if !d.hasLayout {
			if err := d.readLayout(); err != nil {
				return nil, err
			}
		}
		if err := d.layout.check(len(data)); err != nil {
			return nil, err
		}
		picture = nv12ToRGBA(data, d.layout)
	}
	return picture, nil
}

func (d *mediaFoundationDecoder) readLayout() error {
	var mediaType *comObject
	if failed(d.transform.object.call(transformCurrentOut, 0, uintptr(unsafe.Pointer(&mediaType)))) {
		return viewerUnavailable("cannot decode the picture")
	}
	defer mediaType.release()

	var frameSize uint64
	if failed(mediaType.call(attributesGetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(unsafe.Pointer(&frameSize)))) {
		return viewerUnavailable("cannot decode the picture")
	}
	allocWidth, allocHeight := int(uint32(frameSize>>32)), int(uint32(frameSize))
	layout := nv12Layout{width: allocWidth, height: allocHeight, allocHeight: allocHeight, stride: allocWidth}

	var area [videoAreaSize]byte
	var areaSize uint32
	if !failed(mediaType.call(attributesGetBlob, uintptr(unsafe.Pointer(&mfMTDisplayAperture)), uintptr(unsafe.Pointer(&area[0])), videoAreaSize, uintptr(unsafe.Pointer(&areaSize)))) && areaSize == videoAreaSize {
		offsetX := int16(binary.LittleEndian.Uint16(area[2:]))
		offsetY := int16(binary.LittleEndian.Uint16(area[6:]))
		width := int(int32(binary.LittleEndian.Uint32(area[8:])))
		height := int(int32(binary.LittleEndian.Uint32(area[12:])))
		if offsetX != 0 || offsetY != 0 || width > allocWidth || height > allocHeight {
			return viewerUnavailable("cannot decode the picture")
		}
		layout.width, layout.height = width, height
	}

	var stride uint32
	if !failed(mediaType.call(attributesGetUINT32, uintptr(unsafe.Pointer(&mfMTDefaultStride)), uintptr(unsafe.Pointer(&stride)))) {
		layout.stride = int(int32(stride))
	}

	if err := layout.checkGeometry(); err != nil {
		return err
	}
	d.layout, d.hasLayout = layout, true
	return nil
}

func (d *mediaFoundationDecoder) close() {
	if d.closed {
		return
	}
	d.closed = true
	d.worker.run(func() {
		d.transform.release()
		d.transform = nil
		stopMediaFoundation()
	})
	d.worker.stop()
}

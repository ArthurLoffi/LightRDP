//go:build windows && amd64

package screen

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	h264ProfileBaseline  = 66
	rateControlConstant  = 0
	encoderOutputReserve = 4096
)

var h264EncoderCLSID = mustGUID("{6CA50344-051A-4DED-9779-A43305165E35}")

var errNoEncoder = errors.New("no H.264 encoder")

type encoderTransform interface {
	setCodecValue(api *windows.GUID, kind uint16, value uint64) bool
	processInput(sample *comObject) uint32
	processOutput(size int) ([]byte, uint32)
	release()
}

var openEncoderTransform = func(width, height int) (encoderTransform, error) {
	transform, err := newEncoderTransform(width, height)
	if err != nil {
		return nil, err
	}
	return transform, nil
}

type mediaFoundationEncoder struct {
	worker         *comWorker
	transform      encoderTransform
	width          int
	height         int
	frames         int64
	keyframeNeeded bool
	nv12           []byte
	sets           parameterSets
	closed         bool
}

func NewEncoder() (Encoder, error) {
	worker, err := startCOMWorker()
	if err != nil {
		return nil, encoderFailed("cannot start the H.264 encoder")
	}
	var startErr error
	worker.run(func() { startErr = startMediaFoundation() })
	if startErr != nil {
		worker.stop()
		return nil, encoderFailed("cannot start the H.264 encoder")
	}
	return &mediaFoundationEncoder{worker: worker}, nil
}

func checkEncoderAvailable() error {
	worker, err := startCOMWorker()
	if err != nil {
		return encoderFailed("cannot start the H.264 encoder")
	}
	defer worker.stop()
	var hr uint32
	worker.run(func() {
		var transform *mediaTransform
		transform, hr = newMediaTransform(&h264EncoderCLSID)
		transform.release()
	})
	if failed(hr) {
		return encoderFailed(errNoEncoder.Error())
	}
	return nil
}

func (e *mediaFoundationEncoder) Encode(frame Frame) ([]byte, error) {
	if e.closed {
		return nil, encoderFailed("cannot encode the picture")
	}
	width, height := frame.Width&^1, frame.Height&^1
	if err := checkFrameSize(width, height); err != nil {
		return nil, encoderFailed(err.Error())
	}
	if frame.Stride < frame.Width*4 || len(frame.Pixels) < frame.Stride*frame.Height {
		return nil, encoderFailed("invalid frame")
	}
	size := nv12Size(width, height)
	if len(e.nv12) != size {
		e.nv12 = make([]byte, size)
	}
	bgrxToNV12(frame, width, height, e.nv12)

	keyframe := e.keyframeNeeded
	e.keyframeNeeded = false
	var output []byte
	var err error
	e.worker.run(func() { output, err = e.encode(width, height, keyframe) })
	if err != nil {
		return nil, err
	}
	if len(output) == 0 {
		return nil, nil
	}
	return e.sets.complete(output), nil
}

func (e *mediaFoundationEncoder) encode(width, height int, keyframe bool) ([]byte, error) {
	if e.transform == nil || e.width != width || e.height != height {
		e.releaseTransform()
		transform, err := openEncoderTransform(width, height)
		if err != nil {
			return nil, err
		}
		e.transform, e.width, e.height = transform, width, height
		e.sets = parameterSets{}
		keyframe = false
	}
	if keyframe && !e.transform.setCodecValue(&codecForceKeyframe, variantUInt32, 1) {
		e.releaseTransform()
		transform, err := openEncoderTransform(width, height)
		if err != nil {
			return nil, err
		}
		e.transform = transform
	}

	sample, err := newSample(e.nv12, e.frames)
	if err != nil {
		return nil, encoderFailed("cannot encode the picture")
	}
	defer sample.release()
	e.frames++

	var output []byte
	hr := e.transform.processInput(sample)
	if hr == mfNotAccepting {
		if output, err = e.drain(); err != nil {
			return nil, err
		}
		hr = e.transform.processInput(sample)
	}
	if failed(hr) {
		return nil, encoderFailed("cannot encode the picture")
	}
	more, err := e.drain()
	if err != nil {
		return nil, err
	}
	return append(output, more...), nil
}

func (e *mediaFoundationEncoder) drain() ([]byte, error) {
	var output []byte
	for range maxTransformOutputs {
		data, hr := e.transform.processOutput(nv12Size(e.width, e.height) + encoderOutputReserve)
		if hr == mfTransformNeedMoreInput {
			return output, nil
		}
		if failed(hr) {
			return nil, encoderFailed("cannot encode the picture")
		}
		output = append(output, data...)
	}
	return output, nil
}

func newEncoderTransform(width, height int) (*mediaTransform, error) {
	transform, hr := newMediaTransform(&h264EncoderCLSID)
	if failed(hr) {
		return nil, encoderFailed(errNoEncoder.Error())
	}
	transform.setCodecValue(&codecRateControlMode, variantUInt32, rateControlConstant)
	transform.setCodecValue(&codecMeanBitrate, variantUInt32, Bitrate)
	transform.setCodecValue(&mfLowLatency, variantBool, variantTrue)
	transform.setCodecValue(&codecBPictureCount, variantUInt32, 0)

	outputType, err := newMediaType(&mfVideoFormatH264, width, height)
	if err != nil {
		transform.release()
		return nil, encoderFailed("cannot start the H.264 encoder")
	}
	outputType.call(attributesSetUINT32, uintptr(unsafe.Pointer(&mfMTAverageBitrate)), Bitrate)
	outputType.call(attributesSetUINT32, uintptr(unsafe.Pointer(&mfMTProfile)), h264ProfileBaseline)
	outputOK := transform.setType(transformSetOutput, outputType)
	outputType.release()

	inputType, err := newMediaType(&mfVideoFormatNV12, width, height)
	if err != nil {
		transform.release()
		return nil, encoderFailed("cannot start the H.264 encoder")
	}
	inputOK := transform.setType(transformSetInput, inputType)
	inputType.release()

	if !outputOK || !inputOK || !transform.startStreaming() {
		transform.release()
		return nil, encoderFailed("cannot start the H.264 encoder")
	}
	return transform, nil
}

func (e *mediaFoundationEncoder) releaseTransform() {
	if e.transform != nil {
		e.transform.release()
		e.transform = nil
	}
}

func (e *mediaFoundationEncoder) ForceKeyframe() {
	e.keyframeNeeded = true
}

func (e *mediaFoundationEncoder) Close() error {
	if e.closed {
		return nil
	}
	e.closed = true
	e.worker.run(func() {
		e.releaseTransform()
		stopMediaFoundation()
	})
	e.worker.stop()
	return nil
}

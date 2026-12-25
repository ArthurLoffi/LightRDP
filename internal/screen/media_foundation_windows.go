//go:build windows && amd64

package screen

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	mfVersion       = 0x00020070
	mfStartupLite   = 1
	mfSamplesPerSec = 10_000_000

	mfNotAccepting              = 0xC00D36B5
	mfTransformNeedMoreInput    = 0xC00D6D72
	mfTransformStreamChange     = 0xC00D6D61
	failedHRESULT               = 0x80004005
	mftMessageBeginStreaming    = 0x10000000
	mftMessageStartOfStream     = 0x10000003
	mftOutputProvidesSamples    = 0x100
	mfVideoInterlaceProgressive = 2
	maxTransformOutputs         = 8

	variantUInt32 = 19
	variantBool   = 11
	variantTrue   = 0xFFFF

	attributesGetUINT32 = 7
	attributesGetUINT64 = 8
	attributesGetGUID   = 10
	attributesGetBlob   = 15
	attributesSetUINT32 = 21
	attributesSetUINT64 = 22
	attributesSetGUID   = 24
	sampleSetTime       = 36
	sampleSetDuration   = 38
	sampleContiguous    = 41
	sampleAddBuffer     = 42
	bufferLock          = 3
	bufferUnlock        = 4
	bufferSetLength     = 6
	transformOutputInfo = 7
	transformAttributes = 8
	transformOutputType = 14
	transformSetInput   = 15
	transformSetOutput  = 16
	transformCurrentOut = 18
	transformMessage    = 23
	transformProcessIn  = 24
	transformProcessOut = 25
	codecAPISetValue    = 9
)

var (
	mfplat = windows.NewLazySystemDLL("mfplat.dll")

	procMFStartup            = mfplat.NewProc("MFStartup")
	procMFShutdown           = mfplat.NewProc("MFShutdown")
	procMFCreateMediaType    = mfplat.NewProc("MFCreateMediaType")
	procMFCreateSample       = mfplat.NewProc("MFCreateSample")
	procMFCreateMemoryBuffer = mfplat.NewProc("MFCreateMemoryBuffer")

	iidIMFTransform = mustGUID("{BF94C121-5B05-4E6F-8000-BA598961414D}")
	iidICodecAPI    = mustGUID("{901DB4C7-31CE-41A2-85DC-8FA0BF41B8DA}")

	mfMediaTypeVideo     = mustGUID("{73646976-0000-0010-8000-00AA00389B71}")
	mfVideoFormatH264    = mustGUID("{34363248-0000-0010-8000-00AA00389B71}")
	mfVideoFormatNV12    = mustGUID("{3231564E-0000-0010-8000-00AA00389B71}")
	mfMTMajorType        = mustGUID("{48EBA18E-F8C9-4687-BF11-0A74C9F96A8F}")
	mfMTSubtype          = mustGUID("{F7E34C9A-42E8-4714-B74B-CB29D72C35E5}")
	mfMTFrameSize        = mustGUID("{1652C33D-D6B2-4012-B834-72030849A37D}")
	mfMTFrameRate        = mustGUID("{C459A2E8-3D2C-4E44-B132-FEE5156C7BB0}")
	mfMTAverageBitrate   = mustGUID("{20332624-FB0D-4D9E-BD0D-CBF6786C102E}")
	mfMTInterlaceMode    = mustGUID("{E2724BB8-E676-4806-B4B2-A8D6EFB44CCD}")
	mfMTPixelAspectRatio = mustGUID("{C6376A1E-8D0A-4027-BE45-6D9A0AD39BB6}")
	mfMTProfile          = mustGUID("{AD76A80B-2D5C-4E0B-B375-64E520137036}")
	mfMTDefaultStride    = mustGUID("{644B4E48-1E02-4516-B0EB-C01CA9D49AC6}")
	mfMTDisplayAperture  = mustGUID("{D7388766-18FE-48C6-A177-EE894867C8C4}")
	mfLowLatency         = mustGUID("{9C27891A-ED7A-40E1-88E8-B22727A024EE}")
	codecForceKeyframe   = mustGUID("{398C1B98-8353-475A-9EF2-8F265D260345}")
	codecRateControlMode = mustGUID("{1C0608E9-370C-4710-8A58-CB6181C42423}")
	codecMeanBitrate     = mustGUID("{F7222374-2144-4815-B550-A37F8E12EE52}")
	codecBPictureCount   = mustGUID("{8D390AAC-DC5C-4200-B57F-814D04BABAB2}")
)

var errNoTransform = errors.New("no Media Foundation transform")

func startMediaFoundation() error {
	if err := procMFStartup.Find(); err != nil {
		return err
	}
	if failed(callProc(procMFStartup, mfVersion, mfStartupLite)) {
		return errors.New("cannot start Media Foundation")
	}
	return nil
}

func stopMediaFoundation() {
	callProc(procMFShutdown)
}

type variant struct {
	kind     uint16
	reserved [3]uint16
	value    uint64
	padding  uint64
}

type outputStreamInfo struct {
	flags     uint32
	size      uint32
	alignment uint32
}

type outputDataBuffer struct {
	streamID uint32
	sample   *comObject
	status   uint32
	events   *comObject
}

func packPair(high, low int) uintptr {
	return uintptr(uint64(uint32(high))<<32 | uint64(uint32(low)))
}

func newMediaType(subtype *windows.GUID, width, height int) (*comObject, error) {
	var mediaType *comObject
	if failed(callProc(procMFCreateMediaType, uintptr(unsafe.Pointer(&mediaType)))) {
		return nil, errNoTransform
	}
	mediaType.call(attributesSetGUID, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfMediaTypeVideo)))
	mediaType.call(attributesSetGUID, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(subtype)))
	mediaType.call(attributesSetUINT32, uintptr(unsafe.Pointer(&mfMTInterlaceMode)), mfVideoInterlaceProgressive)
	mediaType.call(attributesSetUINT64, uintptr(unsafe.Pointer(&mfMTFrameRate)), packPair(FrameRate, 1))
	if width > 0 && height > 0 {
		mediaType.call(attributesSetUINT64, uintptr(unsafe.Pointer(&mfMTFrameSize)), packPair(width, height))
		mediaType.call(attributesSetUINT64, uintptr(unsafe.Pointer(&mfMTPixelAspectRatio)), packPair(1, 1))
	}
	return mediaType, nil
}

func newSample(data []byte, frameNumber int64) (*comObject, error) {
	var buffer *comObject
	if failed(callProc(procMFCreateMemoryBuffer, uintptr(max(len(data), 1)), uintptr(unsafe.Pointer(&buffer)))) {
		return nil, errNoTransform
	}
	defer buffer.release()
	if len(data) > 0 {
		var target unsafe.Pointer
		if failed(buffer.call(bufferLock, uintptr(unsafe.Pointer(&target)), 0, 0)) {
			return nil, errNoTransform
		}
		copy(unsafe.Slice((*byte)(target), len(data)), data)
		buffer.call(bufferUnlock)
		buffer.call(bufferSetLength, uintptr(len(data)))
	}

	var sample *comObject
	if failed(callProc(procMFCreateSample, uintptr(unsafe.Pointer(&sample)))) {
		return nil, errNoTransform
	}
	if failed(sample.call(sampleAddBuffer, uintptr(unsafe.Pointer(buffer)))) {
		sample.release()
		return nil, errNoTransform
	}
	duration := int64(mfSamplesPerSec / FrameRate)
	sample.call(sampleSetTime, uintptr(frameNumber*duration))
	sample.call(sampleSetDuration, uintptr(duration))
	return sample, nil
}

func sampleBytes(sample *comObject) ([]byte, error) {
	var buffer *comObject
	if failed(sample.call(sampleContiguous, uintptr(unsafe.Pointer(&buffer)))) {
		return nil, errNoTransform
	}
	defer buffer.release()
	var data unsafe.Pointer
	var maxLength, length uint32
	if failed(buffer.call(bufferLock, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&maxLength)), uintptr(unsafe.Pointer(&length)))) {
		return nil, errNoTransform
	}
	defer buffer.call(bufferUnlock)
	if length > maxLength {
		return nil, errNoTransform
	}
	return append([]byte(nil), unsafe.Slice((*byte)(data), int(length))...), nil
}

type mediaTransform struct {
	object *comObject
	codec  *comObject
}

func newMediaTransform(clsid *windows.GUID) (*mediaTransform, uint32) {
	object, hr := createInstance(clsid, &iidIMFTransform)
	if failed(hr) {
		return nil, hr
	}
	codec, hr := object.queryInterface(&iidICodecAPI)
	if failed(hr) {
		codec = nil
	}
	return &mediaTransform{object: object, codec: codec}, 0
}

func (t *mediaTransform) setCodecValue(api *windows.GUID, kind uint16, value uint64) bool {
	if t.codec == nil {
		return false
	}
	v := variant{kind: kind, value: value}
	return !failed(t.codec.call(codecAPISetValue, uintptr(unsafe.Pointer(api)), uintptr(unsafe.Pointer(&v))))
}

func (t *mediaTransform) setType(slot int, mediaType *comObject) bool {
	return !failed(t.object.call(slot, 0, uintptr(unsafe.Pointer(mediaType)), 0))
}

func (t *mediaTransform) startStreaming() bool {
	return !failed(t.object.call(transformMessage, mftMessageBeginStreaming, 0)) &&
		!failed(t.object.call(transformMessage, mftMessageStartOfStream, 0))
}

func (t *mediaTransform) outputInfo() (outputStreamInfo, bool) {
	var info outputStreamInfo
	ok := !failed(t.object.call(transformOutputInfo, 0, uintptr(unsafe.Pointer(&info))))
	return info, ok
}

func (t *mediaTransform) processInput(sample *comObject) uint32 {
	return t.object.call(transformProcessIn, 0, uintptr(unsafe.Pointer(sample)), 0)
}

func (t *mediaTransform) processOutput(size int) ([]byte, uint32) {
	info, ok := t.outputInfo()
	if !ok {
		return nil, failedHRESULT
	}
	var buffer outputDataBuffer
	if info.flags&mftOutputProvidesSamples == 0 {
		sample, err := newOutputSample(max(size, int(info.size), 1))
		if err != nil {
			return nil, failedHRESULT
		}
		buffer.sample = sample
	}
	var status uint32
	hr := t.object.call(transformProcessOut, 0, 1, uintptr(unsafe.Pointer(&buffer)), uintptr(unsafe.Pointer(&status)))
	if buffer.events != nil {
		buffer.events.release()
	}
	defer buffer.sample.release()
	if failed(hr) {
		return nil, hr
	}
	if buffer.sample == nil {
		return nil, failedHRESULT
	}
	data, err := sampleBytes(buffer.sample)
	if err != nil {
		return nil, failedHRESULT
	}
	return data, hr
}

func newOutputSample(size int) (*comObject, error) {
	var buffer *comObject
	if failed(callProc(procMFCreateMemoryBuffer, uintptr(size), uintptr(unsafe.Pointer(&buffer)))) {
		return nil, errNoTransform
	}
	defer buffer.release()
	var sample *comObject
	if failed(callProc(procMFCreateSample, uintptr(unsafe.Pointer(&sample)))) {
		return nil, errNoTransform
	}
	if failed(sample.call(sampleAddBuffer, uintptr(unsafe.Pointer(buffer)))) {
		sample.release()
		return nil, errNoTransform
	}
	return sample, nil
}

func (t *mediaTransform) release() {
	if t == nil {
		return
	}
	t.codec.release()
	t.object.release()
}

//go:build windows && amd64

package screen

import (
	"context"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pickerClass      = "Windows.Graphics.Capture.GraphicsCapturePicker"
	framePoolClass   = "Windows.Graphics.Capture.Direct3D11CaptureFramePool"
	sessionClass     = "Windows.Graphics.Capture.GraphicsCaptureSession"
	pixelFormatBGRA8 = 87
	framePoolBuffers = 2
	maxFramesPerPoll = 8

	asyncStarted   = 0
	asyncCompleted = 1
	asyncCanceled  = 2

	driverTypeHardware = 1
	driverTypeWARP     = 5
	deviceBGRASupport  = 0x20
	d3d11SDKVersion    = 7
	usageStaging       = 3
	cpuAccessRead      = 0x20000
	mapRead            = 1

	windowStylePopup = 0x80000000
	peekRemove       = 1

	slotPickSingleItem       = 6
	slotInitializeWithWindow = 3
	slotAsyncStatus          = 7
	slotAsyncCancel          = 9
	slotAsyncResults         = 8
	slotItemSize             = 7
	slotItemAddClosed        = 8
	slotItemRemoveClosed     = 9
	slotCreateFreeThreaded   = 6
	slotPoolRecreate         = 6
	slotPoolTryGetNext       = 7
	slotPoolCreateSession    = 10
	slotSessionStart         = 6
	slotSessionSetCursor     = 7
	slotSessionIsSupported   = 6
	slotFrameSurface         = 6
	slotFrameContentSize     = 8
	slotDxgiGetInterface     = 3
	slotDeviceCreateTexture  = 5
	slotTextureGetDesc       = 10
	slotContextMap           = 14
	slotContextUnmap         = 15
	slotContextCopyResource  = 47
)

var (
	d3d11    = windows.NewLazySystemDLL("d3d11.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procD3D11CreateDevice                    = d3d11.NewProc("D3D11CreateDevice")
	procCreateDirect3D11DeviceFromDXGIDevice = d3d11.NewProc("CreateDirect3D11DeviceFromDXGIDevice")
	procGetConsoleWindow                     = kernel32.NewProc("GetConsoleWindow")
	procCreateWindowExW                      = user32.NewProc("CreateWindowExW")
	procDestroyWindow                        = user32.NewProc("DestroyWindow")
	procPeekMessageW                         = user32.NewProc("PeekMessageW")
	procTranslateMessage                     = user32.NewProc("TranslateMessage")
	procDispatchMessageW                     = user32.NewProc("DispatchMessageW")

	iidGraphicsCapturePicker    = mustGUID("{5A1711B3-AD79-4B4A-9336-1318FDDE3539}")
	iidInitializeWithWindow     = mustGUID("{3E68D4BD-7135-4D10-8018-9FB6D9F33FA1}")
	iidAsyncInfo                = mustGUID("{00000036-0000-0000-C000-000000000046}")
	iidFramePoolStatics2        = mustGUID("{589B103F-6BBC-5DF5-A991-02E28B3B66D5}")
	iidCaptureSessionStatics    = mustGUID("{2224A540-5974-49AA-B232-0882536F4CB5}")
	iidCaptureSession2          = mustGUID("{2C39AE40-7D2E-5044-804E-8B6799D4CF9E}")
	iidDXGIDevice               = mustGUID("{54EC77FA-1377-44E6-8C32-88FD5F44C84C}")
	iidDirect3DDevice           = mustGUID("{A37624AB-8D5F-4650-9D3E-9EAE3D9BC670}")
	iidTexture2D                = mustGUID("{6F15AAF2-D208-4E89-9AB4-489535D34F9C}")
	iidDxgiInterfaceAccess      = mustGUID("{A9B3D012-3DF2-4EE3-B8D1-8695F457D3C1}")
	iidCaptureItemClosedHandler = mustGUID("{E9C610C0-A68C-5BD9-8021-8589346EEEE2}")
)

type sizeInt32 struct {
	width  int32
	height int32
}

func (s sizeInt32) packed() uintptr {
	return uintptr(uint32(s.width)) | uintptr(uint32(s.height))<<32
}

type texture2DDesc struct {
	width          uint32
	height         uint32
	mipLevels      uint32
	arraySize      uint32
	format         uint32
	sampleCount    uint32
	sampleQuality  uint32
	usage          uint32
	bindFlags      uint32
	cpuAccessFlags uint32
	miscFlags      uint32
}

type mappedSubresource struct {
	data       unsafe.Pointer
	rowPitch   uint32
	depthPitch uint32
}

type windowMessage struct {
	window   uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	point    [2]int32
	lPrivate uint32
}

func checkCaptureSupported() error {
	worker, err := startCOMWorker()
	if err != nil {
		return captureUnavailable("cannot capture the screen")
	}
	defer worker.stop()
	supported := false
	worker.run(func() {
		statics, err := activationFactory(sessionClass, &iidCaptureSessionStatics)
		if err != nil {
			return
		}
		defer statics.release()
		var value byte
		supported = !failed(statics.call(slotSessionIsSupported, uintptr(unsafe.Pointer(&value)))) && value != 0
	})
	if !supported {
		return captureUnavailable("cannot capture the screen")
	}
	return nil
}

func NewCapturer(ctx context.Context) (Capturer, error) {
	worker, err := startCOMWorker()
	if err != nil {
		return nil, captureUnavailable("cannot capture the screen")
	}
	source := &captureSource{worker: worker}
	var openErr error
	worker.run(func() { openErr = source.open(ctx) })
	if openErr != nil {
		worker.run(source.release)
		worker.stop()
		return nil, openErr
	}
	return newPollingCapturer(source), nil
}

type captureSource struct {
	worker *comWorker

	window      uintptr
	ownsWindow  bool
	item        *comObject
	device      *comObject
	context     *comObject
	winrtDevice *comObject
	pool        *comObject
	session     *comObject
	staging     *comObject
	closed      *closedHandler
	closedToken int64

	poolSize    sizeInt32
	stagingDesc texture2DDesc
	pixels      []byte
}

func (s *captureSource) open(ctx context.Context) error {
	if err := s.pick(ctx); err != nil {
		return err
	}
	if err := s.createDevice(); err != nil {
		return err
	}
	if failed(s.item.call(slotItemSize, uintptr(unsafe.Pointer(&s.poolSize)))) {
		return captureUnavailable("cannot capture the screen")
	}
	if err := checkFrameSize(int(s.poolSize.width), int(s.poolSize.height)); err != nil {
		return captureUnavailable(err.Error())
	}

	statics, err := activationFactory(framePoolClass, &iidFramePoolStatics2)
	if err != nil {
		return captureUnavailable("cannot capture the screen")
	}
	defer statics.release()
	if failed(statics.call(slotCreateFreeThreaded, uintptr(unsafe.Pointer(s.winrtDevice)), pixelFormatBGRA8, framePoolBuffers, s.poolSize.packed(), uintptr(unsafe.Pointer(&s.pool)))) {
		return captureUnavailable("cannot capture the screen")
	}
	if failed(s.pool.call(slotPoolCreateSession, uintptr(unsafe.Pointer(s.item)), uintptr(unsafe.Pointer(&s.session)))) {
		return captureUnavailable("cannot capture the screen")
	}
	if session2, hr := s.session.queryInterface(&iidCaptureSession2); !failed(hr) {
		session2.call(slotSessionSetCursor, 1)
		session2.release()
	}

	s.closed = newClosedHandler()
	if failed(s.item.call(slotItemAddClosed, uintptr(unsafe.Pointer(s.closed)), uintptr(unsafe.Pointer(&s.closedToken)))) {
		s.closed.releaseOwn()
		s.closed = nil
		return captureUnavailable("cannot capture the screen")
	}
	if failed(s.session.call(slotSessionStart)) {
		return captureUnavailable("cannot capture the screen")
	}
	return nil
}

func (s *captureSource) pick(ctx context.Context) error {
	if procGetConsoleWindow.Find() == nil {
		s.window, _, _ = procGetConsoleWindow.Call()
	}
	if s.window == 0 {
		className, _ := windows.UTF16PtrFromString("STATIC")
		s.window, _, _ = procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, windowStylePopup, 0, 0, 0, 0, 0, 0, 0, 0)
		if s.window == 0 {
			return captureUnavailable("cannot capture the screen")
		}
		s.ownsWindow = true
	}

	instance, err := activateInstance(pickerClass)
	if err != nil {
		return captureUnavailable("cannot capture the screen")
	}
	defer instance.release()
	picker, hr := instance.queryInterface(&iidGraphicsCapturePicker)
	if failed(hr) {
		return captureUnavailable("cannot capture the screen")
	}
	defer picker.release()
	initializer, hr := instance.queryInterface(&iidInitializeWithWindow)
	if failed(hr) {
		return captureUnavailable("cannot capture the screen")
	}
	hr = initializer.call(slotInitializeWithWindow, s.window)
	initializer.release()
	if failed(hr) {
		return captureUnavailable("cannot capture the screen")
	}

	var operation *comObject
	if failed(picker.call(slotPickSingleItem, uintptr(unsafe.Pointer(&operation)))) {
		return captureUnavailable("cannot capture the screen")
	}
	defer operation.release()
	info, hr := operation.queryInterface(&iidAsyncInfo)
	if failed(hr) {
		return captureUnavailable("cannot capture the screen")
	}
	defer info.release()

	return waitForPick(ctx, &pickerOperation{operation: operation, info: info, item: &s.item}, pumpWindowMessages)
}

type pickerOperation struct {
	operation *comObject
	info      *comObject
	item      **comObject
}

func (p *pickerOperation) status() pickStatus {
	var status uint32
	if failed(p.info.call(slotAsyncStatus, uintptr(unsafe.Pointer(&status)))) {
		return pickFailed
	}
	switch status {
	case asyncStarted:
		return pickPending
	case asyncCanceled:
		return pickCancelled
	case asyncCompleted:
		var item *comObject
		if failed(p.operation.call(slotAsyncResults, uintptr(unsafe.Pointer(&item)))) {
			return pickFailed
		}
		if item == nil {
			return pickCancelled
		}
		*p.item = item
		return pickSelected
	default:
		return pickFailed
	}
}

func (p *pickerOperation) cancel() {
	p.info.call(slotAsyncCancel)
}

func pumpWindowMessages() {
	var message windowMessage
	for {
		available, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, peekRemove)
		if available == 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
}

func (s *captureSource) createDevice() error {
	if procD3D11CreateDevice.Find() != nil || procCreateDirect3D11DeviceFromDXGIDevice.Find() != nil {
		return captureUnavailable("cannot capture the screen")
	}
	for _, driver := range []uintptr{driverTypeHardware, driverTypeWARP} {
		hr := callProc(procD3D11CreateDevice, 0, driver, 0, deviceBGRASupport, 0, 0, d3d11SDKVersion,
			uintptr(unsafe.Pointer(&s.device)), 0, uintptr(unsafe.Pointer(&s.context)))
		if !failed(hr) {
			break
		}
		s.device, s.context = nil, nil
	}
	if s.device == nil {
		return captureUnavailable("cannot capture the screen")
	}
	dxgiDevice, hr := s.device.queryInterface(&iidDXGIDevice)
	if failed(hr) {
		return captureUnavailable("cannot capture the screen")
	}
	defer dxgiDevice.release()
	var inspectable *comObject
	if failed(callProc(procCreateDirect3D11DeviceFromDXGIDevice, uintptr(unsafe.Pointer(dxgiDevice)), uintptr(unsafe.Pointer(&inspectable)))) {
		return captureUnavailable("cannot capture the screen")
	}
	defer inspectable.release()
	s.winrtDevice, hr = inspectable.queryInterface(&iidDirect3DDevice)
	if failed(hr) {
		s.winrtDevice = nil
		return captureUnavailable("cannot capture the screen")
	}
	return nil
}

func (s *captureSource) poll(latest *Frame) (sourceState, error) {
	var state sourceState
	var err error
	s.worker.run(func() { state, err = s.pollOnWorker(latest) })
	return state, err
}

func (s *captureSource) pollOnWorker(latest *Frame) (sourceState, error) {
	if s.closed.isClosed() {
		return sourceGone, nil
	}
	interrupted := !inputDesktopIsDefault()

	var newest *comObject
	for range maxFramesPerPoll {
		var frame *comObject
		if failed(s.pool.call(slotPoolTryGetNext, uintptr(unsafe.Pointer(&frame)))) || frame == nil {
			break
		}
		newest.release()
		newest = frame
	}
	if newest != nil {
		defer newest.release()
	}
	if interrupted {
		return sourceInterrupted, nil
	}
	if newest == nil {
		return sourceNoFrame, nil
	}
	return s.copyFrame(newest, latest)
}

func (s *captureSource) copyFrame(frame *comObject, latest *Frame) (sourceState, error) {
	var content sizeInt32
	if failed(frame.call(slotFrameContentSize, uintptr(unsafe.Pointer(&content)))) {
		return sourceNoFrame, captureUnavailable("cannot capture the screen")
	}
	if content != s.poolSize && content.width > 0 && content.height > 0 {
		if failed(s.pool.call(slotPoolRecreate, uintptr(unsafe.Pointer(s.winrtDevice)), pixelFormatBGRA8, framePoolBuffers, content.packed())) {
			return sourceNoFrame, captureUnavailable("cannot capture the screen")
		}
		s.poolSize = content
	}

	texture, err := frameTexture(frame)
	if err != nil {
		return sourceNoFrame, err
	}
	defer texture.release()
	var desc texture2DDesc
	texture.call(slotTextureGetDesc, uintptr(unsafe.Pointer(&desc)))

	width := min(int(content.width), int(desc.width))
	height := min(int(content.height), int(desc.height))
	if err := checkFrameSize(width, height); err != nil {
		return sourceNoFrame, captureUnavailable(err.Error())
	}
	if err := s.ensureStaging(desc); err != nil {
		return sourceNoFrame, err
	}
	s.context.call(slotContextCopyResource, uintptr(unsafe.Pointer(s.staging)), uintptr(unsafe.Pointer(texture)))

	var mapped mappedSubresource
	if failed(s.context.call(slotContextMap, uintptr(unsafe.Pointer(s.staging)), 0, mapRead, 0, uintptr(unsafe.Pointer(&mapped)))) {
		return sourceNoFrame, captureUnavailable("cannot capture the screen")
	}
	defer s.context.call(slotContextUnmap, uintptr(unsafe.Pointer(s.staging)), 0)

	rowBytes := width * 4
	if int(mapped.rowPitch) < rowBytes || mapped.data == nil {
		return sourceNoFrame, captureUnavailable("cannot capture the screen")
	}
	if len(s.pixels) != rowBytes*height {
		s.pixels = make([]byte, rowBytes*height)
	}
	source := unsafe.Slice((*byte)(mapped.data), int(mapped.rowPitch)*(height-1)+rowBytes)
	for row := range height {
		copy(s.pixels[row*rowBytes:(row+1)*rowBytes], source[row*int(mapped.rowPitch):])
	}
	*latest = Frame{Width: width, Height: height, Stride: rowBytes, Format: PixelFormatBGRX, Pixels: s.pixels}
	return sourceNewFrame, nil
}

func frameTexture(frame *comObject) (*comObject, error) {
	var surface *comObject
	if failed(frame.call(slotFrameSurface, uintptr(unsafe.Pointer(&surface)))) || surface == nil {
		return nil, captureUnavailable("cannot capture the screen")
	}
	defer surface.release()
	access, hr := surface.queryInterface(&iidDxgiInterfaceAccess)
	if failed(hr) {
		return nil, captureUnavailable("cannot capture the screen")
	}
	defer access.release()
	var texture *comObject
	if failed(access.call(slotDxgiGetInterface, uintptr(unsafe.Pointer(&iidTexture2D)), uintptr(unsafe.Pointer(&texture)))) || texture == nil {
		return nil, captureUnavailable("cannot capture the screen")
	}
	return texture, nil
}

func (s *captureSource) ensureStaging(desc texture2DDesc) error {
	if s.staging != nil && s.stagingDesc.width == desc.width && s.stagingDesc.height == desc.height && s.stagingDesc.format == desc.format {
		return nil
	}
	s.staging.release()
	s.staging = nil
	staging := desc
	staging.mipLevels = 1
	staging.arraySize = 1
	staging.sampleCount = 1
	staging.sampleQuality = 0
	staging.usage = usageStaging
	staging.bindFlags = 0
	staging.cpuAccessFlags = cpuAccessRead
	staging.miscFlags = 0
	if failed(s.device.call(slotDeviceCreateTexture, uintptr(unsafe.Pointer(&staging)), 0, uintptr(unsafe.Pointer(&s.staging)))) {
		s.staging = nil
		return captureUnavailable("cannot capture the screen")
	}
	s.stagingDesc = desc
	return nil
}

func (s *captureSource) close() {
	s.worker.run(s.release)
	s.worker.stop()
}

func (s *captureSource) release() {
	if s.session != nil {
		closeWinRTObject(s.session)
		s.session.release()
		s.session = nil
	}
	if s.closed != nil {
		s.item.call(slotItemRemoveClosed, uintptr(s.closedToken))
		s.closed.releaseOwn()
		s.closed = nil
	}
	if s.pool != nil {
		closeWinRTObject(s.pool)
		s.pool.release()
		s.pool = nil
	}
	s.staging.release()
	s.staging = nil
	s.context.release()
	s.context = nil
	if s.winrtDevice != nil {
		closeWinRTObject(s.winrtDevice)
		s.winrtDevice.release()
		s.winrtDevice = nil
	}
	s.device.release()
	s.device = nil
	s.item.release()
	s.item = nil
	if s.ownsWindow {
		_, _, _ = procDestroyWindow.Call(s.window)
		s.ownsWindow = false
	}
	s.window = 0
}

type closedHandlerMethods struct {
	queryInterface uintptr
	addRef         uintptr
	release        uintptr
	invoke         uintptr
}

type closedHandler struct {
	methods *closedHandlerMethods
	refs    atomic.Int32
	closed  atomic.Bool
}

var (
	liveClosedHandlers sync.Map

	closedHandlerVtable = sync.OnceValue(func() *closedHandlerMethods {
		return &closedHandlerMethods{
			queryInterface: syscall.NewCallback(func(h *closedHandler, iid *windows.GUID, out *unsafe.Pointer) uintptr {
				if *iid == iidIUnknown || *iid == iidIAgileObject || *iid == iidCaptureItemClosedHandler {
					h.refs.Add(1)
					*out = unsafe.Pointer(h)
					return 0
				}
				*out = nil
				return noInterface
			}),
			addRef: syscall.NewCallback(func(h *closedHandler) uintptr {
				return uintptr(h.refs.Add(1))
			}),
			release: syscall.NewCallback(func(h *closedHandler) uintptr {
				return uintptr(h.drop())
			}),
			invoke: syscall.NewCallback(func(h *closedHandler, sender, args uintptr) uintptr {
				h.closed.Store(true)
				return 0
			}),
		}
	})
)

func newClosedHandler() *closedHandler {
	h := &closedHandler{methods: closedHandlerVtable()}
	h.refs.Store(1)
	liveClosedHandlers.Store(h, struct{}{})
	return h
}

func (h *closedHandler) drop() int32 {
	refs := h.refs.Add(-1)
	if refs == 0 {
		liveClosedHandlers.Delete(h)
	}
	return refs
}

func (h *closedHandler) releaseOwn() {
	h.drop()
}

func (h *closedHandler) isClosed() bool {
	return h != nil && h.closed.Load()
}

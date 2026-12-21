//go:build windows && amd64

package screen

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	noInterface        = 0x80004002
	classNotRegistered = 0x80040154
	clsctxInprocServer = 0x1
)

var (
	ole32   = windows.NewLazySystemDLL("ole32.dll")
	combase = windows.NewLazySystemDLL("combase.dll")

	procCoCreateInstance       = ole32.NewProc("CoCreateInstance")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procRoActivateInstance     = combase.NewProc("RoActivateInstance")

	iidIUnknown     = mustGUID("{00000000-0000-0000-C000-000000000046}")
	iidIAgileObject = mustGUID("{94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90}")
	iidIClosable    = mustGUID("{30D5A829-7FA4-4026-83BB-D75BAE4EA99E}")
)

func mustGUID(text string) windows.GUID {
	guid, err := windows.GUIDFromString(text)
	if err != nil {
		panic(err)
	}
	return guid
}

type comObject struct {
	vtable unsafe.Pointer
}

func (o *comObject) method(slot int) uintptr {
	return *(*uintptr)(unsafe.Add(o.vtable, uintptr(slot)*unsafe.Sizeof(uintptr(0))))
}

func (o *comObject) call(slot int, args ...uintptr) uint32 {
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(unsafe.Pointer(o)))
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(o.method(slot), all...)
	return uint32(r)
}

func (o *comObject) queryInterface(iid *windows.GUID) (*comObject, uint32) {
	var out *comObject
	hr := o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

func (o *comObject) release() {
	if o != nil {
		o.call(2)
	}
}

func failed(hr uint32) bool {
	return int32(hr) < 0
}

func callProc(proc *windows.LazyProc, args ...uintptr) uint32 {
	r, _, _ := proc.Call(args...)
	return uint32(r)
}

func closeWinRTObject(o *comObject) {
	if o == nil {
		return
	}
	closable, hr := o.queryInterface(&iidIClosable)
	if !failed(hr) {
		closable.call(6)
		closable.release()
	}
}

func createInstance(clsid, iid *windows.GUID) (*comObject, uint32) {
	if err := procCoCreateInstance.Find(); err != nil {
		return nil, classNotRegistered
	}
	var out *comObject
	hr := callProc(procCoCreateInstance, uintptr(unsafe.Pointer(clsid)), 0, clsctxInprocServer, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

type hstring uintptr

func newHString(text string) (hstring, error) {
	if err := procWindowsCreateString.Find(); err != nil {
		return 0, err
	}
	chars, err := windows.UTF16FromString(text)
	if err != nil {
		return 0, err
	}
	var h hstring
	if failed(callProc(procWindowsCreateString, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&h)))) {
		return 0, errors.New("cannot create a WinRT string")
	}
	return h, nil
}

func (h hstring) delete() {
	if h != 0 {
		callProc(procWindowsDeleteString, uintptr(h))
	}
}

func activationFactory(className string, iid *windows.GUID) (*comObject, error) {
	if err := procRoGetActivationFactory.Find(); err != nil {
		return nil, err
	}
	name, err := newHString(className)
	if err != nil {
		return nil, err
	}
	defer name.delete()
	var factory *comObject
	if failed(callProc(procRoGetActivationFactory, uintptr(name), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory)))) {
		return nil, errors.New("cannot get the WinRT activation factory")
	}
	return factory, nil
}

func activateInstance(className string) (*comObject, error) {
	if err := procRoActivateInstance.Find(); err != nil {
		return nil, err
	}
	name, err := newHString(className)
	if err != nil {
		return nil, err
	}
	defer name.delete()
	var instance *comObject
	if failed(callProc(procRoActivateInstance, uintptr(name), uintptr(unsafe.Pointer(&instance)))) {
		return nil, errors.New("cannot activate the WinRT class")
	}
	return instance, nil
}

type comWorker struct {
	requests chan func()
	done     chan struct{}
	threadID uint32
}

func startCOMWorker() (*comWorker, error) {
	w := &comWorker{requests: make(chan func()), done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer close(w.done)
		if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil {
			started <- err
			return
		}
		defer windows.CoUninitialize()
		w.threadID = windows.GetCurrentThreadId()
		started <- nil
		for request := range w.requests {
			request()
		}
	}()
	if err := <-started; err != nil {
		<-w.done
		return nil, err
	}
	return w, nil
}

func (w *comWorker) run(fn func()) {
	finished := make(chan struct{})
	w.requests <- func() {
		defer close(finished)
		fn()
	}
	<-finished
}

func (w *comWorker) stop() {
	close(w.requests)
	<-w.done
}

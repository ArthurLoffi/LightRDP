//go:build windows && amd64

package screen

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	userObjectFlags      = 1
	userObjectName       = 2
	windowStationVisible = 1
	desktopReadObjects   = 0x1
	inputDesktopName     = "Default"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")

	procGetProcessWindowStation       = user32.NewProc("GetProcessWindowStation")
	procGetUserObjectInformationW     = user32.NewProc("GetUserObjectInformationW")
	procOpenInputDesktop              = user32.NewProc("OpenInputDesktop")
	procCloseDesktop                  = user32.NewProc("CloseDesktop")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
)

type userObjectFlagsInfo struct {
	inherit  int32
	reserved int32
	flags    uint32
}

func hasInteractiveDesktop() bool {
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil || session == 0 {
		return false
	}
	if procGetProcessWindowStation.Find() != nil || procGetUserObjectInformationW.Find() != nil {
		return false
	}
	station, _, _ := procGetProcessWindowStation.Call()
	if station == 0 {
		return false
	}
	var info userObjectFlagsInfo
	var needed uint32
	ok, _, _ := procGetUserObjectInformationW.Call(station, userObjectFlags, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), uintptr(unsafe.Pointer(&needed)))
	return ok != 0 && info.flags&windowStationVisible != 0
}

func inputDesktopIsDefault() bool {
	if procOpenInputDesktop.Find() != nil || procCloseDesktop.Find() != nil {
		return false
	}
	desktop, _, _ := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if desktop == 0 {
		return false
	}
	defer func() { _, _, _ = procCloseDesktop.Call(desktop) }()

	var name [64]uint16
	var needed uint32
	ok, _, _ := procGetUserObjectInformationW.Call(desktop, userObjectName, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&needed)))
	return ok != 0 && windows.UTF16ToString(name[:]) == inputDesktopName
}

func becomeDPIAware() {
	if procSetProcessDpiAwarenessContext.Find() != nil {
		return
	}
	perMonitorAwareV2 := ^uintptr(3)
	_, _, _ = procSetProcessDpiAwarenessContext.Call(perMonitorAwareV2)
}

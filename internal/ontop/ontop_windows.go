//go:build windows

package ontop

import (
	"runtime"
	"syscall"
	"unsafe"
)

const supported = true

var messageBox = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

const (
	mbOK          = 0x0
	mbIconWarning = 0x30
	mbTopmost     = 0x40000
)

func box(title, text string) {
	runtime.LockOSThread() // a window belongs to the thread that made it
	defer runtime.UnlockOSThread()
	t, err1 := syscall.UTF16PtrFromString(title)
	x, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return
	}
	messageBox.Call(0, uintptr(unsafe.Pointer(x)), uintptr(unsafe.Pointer(t)), mbOK|mbIconWarning|mbTopmost)
}

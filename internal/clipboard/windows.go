//go:build windows

package clipboard

import (
	"fmt"
	"syscall"
	"unsafe"
)

type windowsBackend struct{}

func (b *windowsBackend) Name() string { return "windows" }

func (b *windowsBackend) Copy(text string) error {
	user32 := syscall.NewLazyDLL("user32.dll")
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	openClipboard := user32.NewProc("OpenClipboard")
	closeClipboard := user32.NewProc("CloseClipboard")
	emptyClipboard := user32.NewProc("EmptyClipboard")
	setClipboardData := user32.NewProc("SetClipboardData")
	globalAlloc := kernel32.NewProc("GlobalAlloc")
	globalLock := kernel32.NewProc("GlobalLock")
	globalUnlock := kernel32.NewProc("GlobalUnlock")

	r, _, err := openClipboard.Call(0)
	if r == 0 {
		return fmt.Errorf("OpenClipboard: %v", err)
	}
	defer closeClipboard.Call()
	emptyClipboard.Call()

	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	size := uintptr(len(utf16) * 2)
	const GMEM_MOVEABLE = 0x0002
	h, _, err := globalAlloc.Call(GMEM_MOVEABLE, size)
	if h == 0 {
		return fmt.Errorf("GlobalAlloc: %v", err)
	}
	ptr, _, err := globalLock.Call(h)
	if ptr == 0 {
		return fmt.Errorf("GlobalLock: %v", err)
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(utf16))
	copy(dst, utf16)
	globalUnlock.Call(h)

	const CF_UNICODETEXT = 13
	r, _, err = setClipboardData.Call(CF_UNICODETEXT, h)
	if r == 0 {
		return fmt.Errorf("SetClipboardData: %v", err)
	}
	return nil
}

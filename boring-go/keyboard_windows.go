package main

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

var sendInput = syscall.NewLazyDLL("user32.dll").NewProc("SendInput")

// The mouse member gives the INPUT union its native size and alignment on
// both 32-bit and 64-bit Windows; keyboardInput occupies the same union.
type mouseInput struct {
	dx, dy                 int32
	mouseData, flags, time uint32
	extraInfo              uintptr
}

type keyboardInput struct {
	virtualKey, scanCode uint16
	flags, time          uint32
	extraInfo            uintptr
}

type nativeInput struct {
	kind uint32
	data mouseInput
}

type windowsKeyboard struct{}

func newKeyboard() (keyboard, error) {
	if err := sendInput.Find(); err != nil {
		return nil, fmt.Errorf("load Windows keyboard API: %w", err)
	}
	return windowsKeyboard{}, nil
}

func (windowsKeyboard) keyDown(key uint16) error { return sendKey(key, 0) }
func (windowsKeyboard) keyUp(key uint16) error   { return sendKey(key, 0x0002) }

func sendKey(key uint16, flags uint32) error {
	event := nativeInput{kind: 1} // INPUT_KEYBOARD
	*(*keyboardInput)(unsafe.Pointer(&event.data)) = keyboardInput{virtualKey: key, flags: flags}
	sent, _, err := sendInput.Call(1, uintptr(unsafe.Pointer(&event)), unsafe.Sizeof(event))
	if sent != 1 {
		if errors.Is(err, syscall.Errno(0)) {
			return errors.New("Windows blocked keyboard input; a higher-privilege window or secure desktop may be active")
		}
		return fmt.Errorf("send keyboard input: %w", err)
	}
	return nil
}

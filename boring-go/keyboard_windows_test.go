package main

import (
	"testing"
	"unsafe"
)

func TestWindowsInputLayout(t *testing.T) {
	var event nativeInput
	wantSize, wantOffset := uintptr(40), uintptr(8)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		wantSize, wantOffset = 28, 4
	}
	if unsafe.Sizeof(event) != wantSize || unsafe.Offsetof(event.data) != wantOffset {
		t.Fatalf("INPUT size=%d offset=%d; want %d, %d",
			unsafe.Sizeof(event), unsafe.Offsetof(event.data), wantSize, wantOffset)
	}
	if unsafe.Sizeof(keyboardInput{}) > unsafe.Sizeof(mouseInput{}) {
		t.Fatal("keyboard input exceeds union storage")
	}
}

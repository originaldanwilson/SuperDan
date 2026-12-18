//go:build !windows

package main

import "errors"

func newKeyboard() (keyboard, error) {
	return nil, errors.New("keyboard automation is supported only on Windows; use the Windows .exe")
}

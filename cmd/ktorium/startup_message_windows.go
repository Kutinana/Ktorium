package main

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

func showStartupMessage(message string) {
	text := append(utf16.Encode([]rune(message)), 0)
	title, _ := syscall.UTF16PtrFromString("Ktorium")
	messageBox := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	messageBox.Call(0, uintptr(unsafe.Pointer(&text[0])), uintptr(unsafe.Pointer(title)), 0)
}

func reportStartupError(err error) {
	showStartupMessage(err.Error())
}

//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

const hasWindowHost = true

func fatal(title string, err error) {
	messageBox("Jarvis", title+":\n\n"+err.Error())
	panic(err)
}

// attachConsole lets "Jarvis.exe --selftest" print into the terminal it was started from.
func attachConsole() {
	k := windows.NewLazySystemDLL("kernel32.dll")
	if r, _, _ := k.NewProc("AttachConsole").Call(uintptr(^uint32(0))); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout, os.Stderr = f, f
		}
	}
}

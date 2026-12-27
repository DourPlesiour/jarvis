//go:build !windows

package main

import (
	"errors"
	"os"
	"path/filepath"

	"jarvis/internal/updater"
)

// Elsewhere this only exists so the code builds and can be tested: the Mac
// version is a normal app that you drag to Applications.
const hasWindow = false

func attachConsole()           {}
func runWindow(*installer) int { return 2 }
func defaultDir(all bool) string {
	d, _ := os.UserHomeDir()
	return filepath.Join(d, "Jarvis")
}

func platform() updater.Platform {
	d, _ := os.UserConfigDir()
	return &updater.DevPlatform{DataDir: filepath.Join(d, "Jarvis")}
}

func (in *installer) install(choice, updater.UI, func(int64, int64)) (outcome, error) {
	return outcome{}, errors.New("this setup program is for Windows")
}

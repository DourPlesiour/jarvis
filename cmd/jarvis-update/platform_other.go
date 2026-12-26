//go:build !windows

package main

import (
	"os"
	"path/filepath"

	"jarvis/internal/updater"
)

// platform on Linux/macOS (development): the install is given with --target.
func platform() updater.Platform {
	d, _ := os.UserConfigDir()
	return &updater.DevPlatform{DataDir: filepath.Join(d, "Jarvis")}
}

//go:build windows

package main

import "jarvis/internal/updater"

func platform() updater.Platform { return updater.WindowsPlatform{} }

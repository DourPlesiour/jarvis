//go:build !windows && !darwin

package main

import (
	"fmt"
	"os"

	"jarvis/internal/api"
	"jarvis/internal/app"
)

const hasWindowHost = false

func singleInstance(start) bool { return true }

func runHost(a *app.App, srv *api.Server, minimized bool) {}

func fatal(title string, err error) {
	fmt.Fprintln(os.Stderr, title+": "+err.Error())
	os.Exit(1)
}

func attachConsole() {}

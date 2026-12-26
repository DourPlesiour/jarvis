//go:build !windows

package app

import (
	"os"

	"jarvis/internal/transfer"
)

// devTransfer lets the transfer server run on loopback for automated
// browser tests on development machines. Not compiled into Windows builds.
func devTransfer(t *transfer.Service) {
	if os.Getenv("JARVIS_DEV_LOOPBACK") == "1" {
		t.ListenIP, t.AllowLoopback = "127.0.0.1", true
	}
}

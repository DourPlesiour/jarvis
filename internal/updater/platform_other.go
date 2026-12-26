//go:build !windows

package updater

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// DevPlatform is used on Linux/macOS for development and tests. "Running" is
// signalled by a marker file in the data folder.
type DevPlatform struct {
	DataDir  string
	Installs []Install
	Launched []string
	Closes   int
}

func hideWindow(cmd *exec.Cmd) {}

func (p *DevPlatform) FindInstalls() []Install { return p.Installs }

func (p *DevPlatform) runningMarker() string { return filepath.Join(p.DataDir, "running.marker") }

func (p *DevPlatform) IsRunning() bool { _, err := os.Stat(p.runningMarker()); return err == nil }

// RequestClose "closes" the app by removing its marker (like a polite exit).
func (p *DevPlatform) RequestClose() error {
	p.Closes++
	if b, _ := os.ReadFile(p.runningMarker()); strings.TrimSpace(string(b)) == "stubborn" {
		return nil
	}
	return os.Remove(p.runningMarker())
}

func (p *DevPlatform) CanWrite(dir string) bool {
	f, err := os.CreateTemp(dir, ".w-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

func (p *DevPlatform) SetDisplayVersion(in Install, version string) error { return nil }

func (p *DevPlatform) Launch(exe string) error {
	p.Launched = append(p.Launched, exe)
	return nil
}

// RunElevated isn't available outside Windows.
func RunElevated(args string) (int, error) {
	return -1, errors.New("elevation is only available on Windows")
}

// IsAdmin is false outside Windows.
func IsAdmin() bool { return os.Geteuid() == 0 }

// MessageBox prints to the console outside Windows.
func MessageBox(title, text, kind string) bool { return kind != "retrycancel" }

//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"jarvis/internal/updater"
)

const hasWindow = true

func platform() updater.Platform { return updater.WindowsPlatform{} }

func defaultDir(all bool) string {
	if all {
		return filepath.Join(os.Getenv("ProgramFiles"), "Jarvis")
	}
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Jarvis")
}

// attachConsole lets --yes and --manifest print when started from a terminal.
// Double-clicked, there is none and nothing appears.
func attachConsole() {
	if len(os.Args) < 2 {
		return
	}
	if fi, err := os.Stdout.Stat(); err == nil && fi.Mode()&os.ModeCharDevice == 0 {
		return // already sent to a file or pipe
	}
	k := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := k.Call(uintptr(^uint32(0))); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stdout, os.Stderr = f, f
		}
	}
}

// checkDir says in words why a folder can't be used, or returns "".
func checkDir(dir string, all bool) string {
	dir = strings.TrimSpace(dir)
	if len(dir) < 4 || !filepath.IsAbs(dir) || strings.HasPrefix(dir, `\\`) || strings.ContainsAny(dir[2:], `:*?"<>|/`) {
		return "Choose a folder on this PC, for example C:\\Apps\\Jarvis."
	}
	clean := filepath.Clean(dir)
	if list, err := os.ReadDir(clean); err == nil && len(list) > 0 {
		if _, err := os.Stat(filepath.Join(clean, "Jarvis.exe")); err != nil {
			return "This folder already has other files in it. Choose an empty one, or a new name."
		}
	} else if fi, err := os.Stat(clean); err == nil && !fi.IsDir() {
		return "This is a file, not a folder."
	}
	if win := os.Getenv("SystemRoot"); win != "" && strings.HasPrefix(strings.ToLower(clean)+`\`, strings.ToLower(win)+`\`) {
		return "This folder belongs to Windows. Choose another one."
	}
	if all {
		return ""
	}
	// the nearest folder that exists must allow new files
	p := clean
	for {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			break
		}
		up := filepath.Dir(p)
		if up == p {
			return "This drive isn't available."
		}
		p = up
	}
	if !(updater.WindowsPlatform{}).CanWrite(p) {
		return "Windows protects this folder. Choose another one, or switch on \"For everyone on this PC\"."
	}
	return ""
}

func dirSize(dir string) (n int64) {
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// install makes a first installation.
func (in *installer) install(c choice, ui updater.UI, progress func(done, total int64)) (outcome, error) {
	if len(in.core) == 0 {
		return outcome{}, errors.New("this file can only update an installed Jarvis. Download the full setup file")
	}
	if why := checkDir(c.Dir, c.All); why != "" {
		return outcome{}, errors.New(why)
	}
	dir := filepath.Clean(strings.TrimSpace(c.Dir))
	if in.pf.IsRunning() {
		ui.Step("Closing Jarvis…")
		in.pf.RequestClose()
		for i := 0; i < 80 && in.pf.IsRunning(); i++ {
			time.Sleep(250 * time.Millisecond)
		}
		if in.pf.IsRunning() {
			return outcome{}, errors.New("Jarvis is still open. Close it (right-click its icon near the clock, then Exit) and try again")
		}
	}
	ui.Step("Getting the files ready…")
	tmp, err := os.MkdirTemp("", "jarvis-setup-")
	if err != nil {
		return outcome{}, fmt.Errorf("Windows gave no room for temporary files: %w", err)
	}
	defer os.RemoveAll(tmp)
	core := filepath.Join(tmp, "Jarvis-core.exe")
	if err := os.WriteFile(core, in.core, 0o755); err != nil {
		return outcome{}, fmt.Errorf("the files couldn't be unpacked: %w", err)
	}
	pick := func(on bool, name string) string {
		if on {
			return name
		}
		return "!" + name
	}
	who := "/CURRENTUSER"
	if c.All {
		who = "/ALLUSERS"
		ui.Step("Waiting for your permission, then copying Jarvis…")
	} else {
		ui.Step("Copying Jarvis to your PC…")
	}
	logFile := filepath.Join(in.o.data, "Logs", "setup-core.log")
	cmd := exec.Command(core)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`"%s" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- %s /DIR="%s" /MERGETASKS="%s,%s" /LOG="%s"`,
		core, who, dir, pick(c.Desktop, "desktopicon"), pick(c.Startup, "startup"), logFile)}
	if err := cmd.Start(); err != nil {
		return outcome{}, fmt.Errorf("Windows didn't let the installation start: %w", err)
	}
	var total int64
	for _, f := range in.m.Files {
		total += f.Size
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for run := true; run; {
		select {
		case err = <-done:
			run = false
		case <-time.After(150 * time.Millisecond):
			progress(min(dirSize(dir), total), total)
		}
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && (ee.ExitCode() == 2 || ee.ExitCode() == 5) {
			return outcome{}, errors.New("the installation was cancelled. Nothing was changed")
		}
		return outcome{}, fmt.Errorf("the installation didn't finish (%v). Details are in %s", err, logFile)
	}
	ui.Step("Checking the files…")
	for _, e := range in.m.Files {
		if err := sameHash(filepath.Join(dir, filepath.FromSlash(e.Name)), e.SHA256); err != nil {
			return outcome{}, fmt.Errorf("%s didn't arrive in one piece (%w). An antivirus program may have stopped it; try again", e.Name, err)
		}
	}
	return outcome{Dir: dir}, nil
}

func sameHash(p, want string) error {
	f, err := os.Open(p)
	if err != nil {
		return errors.New("missing")
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("wrong checksum")
	}
	return nil
}

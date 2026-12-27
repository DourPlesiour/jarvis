package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"jarvis/internal/api"
	"jarvis/internal/app"
	"jarvis/internal/config"
	"jarvis/internal/instance"
	"jarvis/internal/winx"
)

// On a Mac Jarvis runs quietly in the background and shows its interface as an
// app window of Chrome, Edge or Brave, or in your normal browser. Opening
// Jarvis.app only starts the background part (or finds it) and asks for the
// window, so clicking the icon again always works.

const hasWindowHost = true

var lockFile *os.File

func attachConsole() {}

func fatal(title string, err error) {
	fmt.Fprintln(os.Stderr, title+": "+err.Error())
	winx.Alert(title, err.Error())
	os.Exit(1)
}

// singleInstance returns true in the background process that should go on.
func singleInstance(st start) bool {
	paths := config.ResolvePaths(st.dataDir)
	sock := instance.Path(paths.DataDir)
	if !st.background {
		if instance.Send(sock, "show") == nil {
			return false
		}
		exe, err := os.Executable()
		if err != nil {
			fatal("Jarvis couldn't start", err)
		}
		args := []string{"--background"}
		if st.dataDir != "" {
			args = append(args, "--data", paths.DataDir)
		}
		if st.minimized {
			args = append(args, "--minimized")
		}
		cmd := exec.Command(exe, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			fatal("Jarvis couldn't start", err)
		}
		cmd.Process.Release()
		return false
	}
	if err := paths.EnsureDirs(); err != nil {
		fatal("Jarvis couldn't start", err)
	}
	os.Chmod(paths.DataDir, 0o700)
	f, err := os.OpenFile(filepath.Join(paths.DataDir, "jarvis.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		fatal("Jarvis couldn't start", err)
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		// another copy is starting right now: let that one show the window
		for i := 0; i < 40 && !st.minimized; i++ {
			if instance.Send(sock, "show") == nil {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		return false
	}
	lockFile = f // held until Jarvis ends
	return true
}

func runHost(a *app.App, srv *api.Server, minimized bool) {
	quit := make(chan struct{}, 1)
	askQuit := func() {
		select {
		case quit <- struct{}{}:
		default:
		}
	}
	page, err := writeOpener(a.Paths.DataDir, srv.URL())
	if err != nil {
		fatal("Jarvis couldn't open its window", err)
	}
	defer os.Remove(page)
	show := func() {
		if err := openWindow(page); err != nil {
			a.Log.Printf("open window: %v", err)
			winx.Alert("Jarvis is running, but no browser could be opened", err.Error())
		}
	}
	a.HostNotify = func(title, text string) { go winx.Notify(title, text) }
	a.Breaks.ShowInPage()
	srv.Quit = askQuit
	stop, err := instance.Listen(instance.Path(a.Paths.DataDir), func(cmd string) {
		if cmd == "quit" {
			askQuit()
			return
		}
		go show()
	})
	if err != nil {
		a.Log.Printf("instance: %v", err)
	} else {
		defer stop()
	}
	if !minimized {
		show()
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
	case <-quit:
		time.Sleep(300 * time.Millisecond) // let the page get its answer
	}
}

// writeOpener makes a small page only you can read. It sends the browser on to
// Jarvis, so the access key never shows up in the list of running programs.
func writeOpener(dir, url string) (string, error) {
	p := filepath.Join(dir, "open.html")
	js, _ := json.Marshal(url)
	os.Remove(p)
	return p, os.WriteFile(p, []byte("<!doctype html><meta charset=\"utf-8\"><title>Jarvis</title><script>location.replace("+string(js)+")</script>"), 0o600)
}

func openWindow(page string) error {
	home, _ := os.UserHomeDir()
	for _, name := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Vivaldi", "Chromium"} {
		for _, root := range []string{"/Applications", filepath.Join(home, "Applications")} {
			p := filepath.Join(root, name+".app")
			if _, err := os.Stat(p); err != nil {
				continue
			}
			if exec.Command("/usr/bin/open", "-na", p, "--args", "--app=file://"+(pathURL(page)), "--window-size=1360,860").Run() == nil {
				return nil
			}
		}
	}
	return exec.Command("/usr/bin/open", "-a", "Safari", page).Run()
}

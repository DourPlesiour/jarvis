// Command jarvis is Jarvis — PC Control Center, a personal productivity and
// system-management app for Windows and Mac.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"jarvis/internal/api"
	"jarvis/internal/app"
	"jarvis/internal/config"
)

func main() {
	minimized := flag.Bool("minimized", false, "start hidden in the system tray")
	dataDir := flag.String("data", "", "use a different data folder (testing)")
	background := flag.Bool("background", false, "Mac: run without starting another copy (used by the app itself)")
	serve := flag.Bool("serve", false, "run without a window and print the interface URL (testing)")
	selftest := flag.Bool("selftest", false, "run platform self-tests and exit")
	version := flag.Bool("version", false, "print the version")
	updateCheck := flag.Bool("update-check", false, "upgrade and check the database, print the result as JSON and exit (used by the updater)")
	flag.Parse()

	if *version {
		fmt.Println(config.AppName, config.Version)
		return
	}
	if *updateCheck {
		attachConsole()
		os.Exit(runUpdateCheck(*dataDir))
	}
	if *selftest {
		attachConsole()
		os.Exit(runSelfTest(*dataDir))
	}
	if !*serve && !singleInstance(start{dataDir: *dataDir, minimized: *minimized, background: *background}) {
		return
	}
	a, err := app.New(config.ResolvePaths(*dataDir))
	if err != nil {
		fatal("Jarvis couldn't start", err)
	}
	srv := api.New(a)
	if err := srv.Start(); err != nil {
		fatal("Jarvis couldn't start its interface", err)
	}
	a.StartBackground()
	if *serve || !hasWindowHost {
		fmt.Println(srv.URL())
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
		<-ch
	} else {
		runHost(a, srv, *minimized)
	}
	srv.Stop()
	a.Close()
}

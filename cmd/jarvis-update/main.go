// Command jarvis-update updates an existing Jarvis installation in place.
// The new program files are embedded (payload/update.zip), so this single
// file is the whole update: run it, and it finds Jarvis, closes it, backs
// up, replaces the program files, upgrades the data, checks everything,
// rolls back if anything fails, and starts the new version.
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"jarvis/internal/updater"
)

//go:embed payload
var payloadFS embed.FS

type consoleUI struct {
	out    io.Writer
	silent bool
}

func (u consoleUI) Step(msg string) { fmt.Fprintf(u.out, "\n» %s\n", msg) }
func (u consoleUI) Info(msg string) { fmt.Fprintf(u.out, "  %s\n", msg) }
func (u consoleUI) Confirm(title, msg string) bool {
	if u.silent {
		return true
	}
	return updater.MessageBox(title, msg, "yesno")
}
func (u consoleUI) RetryCancel(title, msg string) bool {
	if u.silent {
		return false
	}
	return updater.MessageBox(title, msg, "retrycancel")
}

func defaultDataDir() string {
	if runtime.GOOS == "windows" {
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			return filepath.Join(v, "Jarvis")
		}
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "Jarvis")
}

func main() {
	target := flag.String("target", "", "install folder to update (default: found automatically)")
	dataDir := flag.String("data", "", "Jarvis data folder (default: %LOCALAPPDATA%\\Jarvis)")
	yes := flag.Bool("yes", false, "don't ask questions (silent update)")
	noLaunch := flag.Bool("no-launch", false, "don't start Jarvis afterwards")
	repair := flag.Bool("repair", false, "reinstall the program files even if this version is already installed")
	elevated := flag.Bool("elevated", false, "internal: running as administrator for an all-users install")
	showManifest := flag.Bool("manifest", false, "print the embedded package manifest and exit")
	flag.Parse()

	payload, _ := payloadFS.ReadFile("payload/update.zip")
	m, _, perr := updater.ReadPayload(payload)
	if *showManifest {
		if perr != nil {
			fmt.Println(perr)
			os.Exit(1)
		}
		fmt.Printf("Jarvis update %s (from %s or newer), schema %d, built %s\n", m.Version, m.MinFromVersion, m.Schema, m.BuiltAt)
		for _, f := range m.Files {
			fmt.Printf("  %-32s %10d  %s\n", f.Name, f.Size, f.SHA256)
		}
		return
	}
	if *dataDir == "" {
		*dataDir = defaultDataDir()
	}
	os.MkdirAll(filepath.Join(*dataDir, "Logs"), 0o755)
	logf, _ := os.Create(filepath.Join(*dataDir, "Logs", "update-"+time.Now().Format("20060102-150405")+".log"))
	var out io.Writer = os.Stdout
	if logf != nil {
		out = io.MultiWriter(os.Stdout, logf)
		defer logf.Close()
	}
	ui := consoleUI{out: out, silent: *yes}
	title := "Jarvis Update"
	if m != nil {
		title = "Jarvis Update " + m.Version
	}
	fmt.Fprintf(out, "%s\n%s\n", title, strings.Repeat("─", len(title)))
	if perr != nil {
		fail(ui, title, perr.Error(), *yes)
	}
	res, err := updater.Run(context.Background(), updater.Options{Payload: payload, TargetDir: *target, DataDir: *dataDir, Assume: *yes || *elevated,
		NoLaunch: *noLaunch || *elevated, Repair: *repair, Platform: platform(), UI: ui})
	if updater.NeedsElevation(err) && !*elevated {
		dir := *target
		if res != nil && res.Dir != "" {
			dir = res.Dir
		}
		ui.Step("This copy of Jarvis is installed for all users; Windows will ask for administrator permission.")
		if !*yes && !ui.Confirm(title, fmt.Sprintf("Jarvis %s → %s\n\nJarvis is installed for all users, so Windows needs your permission to update it. Continue?", res.From, m.Version)) {
			fail(ui, title, "The update was cancelled. Nothing was changed.", *yes)
		}
		args := fmt.Sprintf(`--elevated --yes --target "%s" --data "%s"`, dir, *dataDir)
		if *repair {
			args += " --repair"
		}
		code, eerr := updater.RunElevated(args)
		if eerr != nil || code != 0 {
			msg := "The update didn't complete. Nothing was changed, or the previous version was restored. Details are in " + filepath.Join(*dataDir, "Logs")
			if eerr != nil {
				msg = eerr.Error() + ". Nothing was changed."
			}
			fail(ui, title, msg, *yes)
		}
		if !*noLaunch {
			platform().Launch(filepath.Join(dir, "Jarvis.exe"))
		}
		done(ui, title, fmt.Sprintf("Jarvis was updated to %s.", m.Version), *yes)
		return
	}
	if err != nil {
		if err == updater.ErrCancelled {
			ui.Info("Cancelled. Nothing was changed.")
			os.Exit(1)
		}
		fail(ui, title, err.Error(), *yes)
	}
	if res.AlreadyDone {
		done(ui, title, "Jarvis "+m.Version+" is already installed — nothing to do.", *yes)
		return
	}
	msg := fmt.Sprintf("Jarvis was updated from %s to %s.\n\nYour settings, history and data were kept. A copy of the previous version is in:\n%s", res.From, res.To, res.BackupDir)
	if res.Check != nil && res.Check.PreUpgrade != "" {
		msg += "\n\nThe database was upgraded; a copy made just before is:\n" + res.Check.PreUpgrade
	}
	if res.LaunchedExe != "" {
		msg += "\n\nJarvis is starting now."
	}
	done(ui, title, msg, *yes)
}

func done(ui consoleUI, title, msg string, silent bool) {
	ui.Step("Done")
	ui.Info(strings.ReplaceAll(msg, "\n", "\n  "))
	if !silent {
		updater.MessageBox(title, msg, "info")
	}
}

func fail(ui consoleUI, title, msg string, silent bool) {
	ui.Step("The update did not complete")
	ui.Info(msg)
	if !silent {
		updater.MessageBox(title, msg, "error")
	}
	os.Exit(2)
}

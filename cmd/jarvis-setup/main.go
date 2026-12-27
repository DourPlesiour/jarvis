// Command jarvis-setup installs Jarvis, or updates the copy that is already
// installed. It is one file with one window: fast install or your own choices,
// progress, done. No console.
//
// Updates run through internal/updater (copy first, check, undo on failure).
// First installs run the embedded Inno Setup package without its own window,
// so Windows gets a normal uninstaller.
//
// For scripts:  Jarvis-Setup.exe --yes [--target DIR] [--data DIR] [--no-launch] [--repair]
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

type options struct {
	target, data     string
	yes, noLaunch    bool
	repair, elevated bool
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
	var o options
	flag.StringVar(&o.target, "target", "", "install folder to update (default: found automatically)")
	flag.StringVar(&o.data, "data", "", "Jarvis data folder (default: %LOCALAPPDATA%\\Jarvis)")
	flag.BoolVar(&o.yes, "yes", false, "no window: update or install with the default choices")
	flag.BoolVar(&o.noLaunch, "no-launch", false, "don't start Jarvis afterwards")
	flag.BoolVar(&o.repair, "repair", false, "reinstall the program files even if this version is already installed")
	flag.BoolVar(&o.elevated, "elevated", false, "internal: running as administrator for an all-users install")
	showManifest := flag.Bool("manifest", false, "print what is inside and exit")
	attachConsole()
	flag.Parse()

	payload, _ := payloadFS.ReadFile("payload/update.zip")
	core, _ := payloadFS.ReadFile("payload/core.exe")
	m, _, err := updater.ReadPayload(payload)
	if *showManifest {
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Printf("Jarvis %s (updates %s or newer), schema %d, built %s, first install: %v\n", m.Version, m.MinFromVersion, m.Schema, m.BuiltAt, len(core) > 0)
		for _, f := range m.Files {
			fmt.Printf("  %-32s %10d  %s\n", f.Name, f.Size, f.SHA256)
		}
		return
	}
	if err != nil {
		updater.MessageBox("Jarvis Setup", "This setup file is damaged. Please download it again.\n\n"+err.Error(), "error")
		os.Exit(2)
	}
	if o.data == "" {
		o.data = defaultDataDir()
	}
	var out io.Writer = os.Stdout
	os.MkdirAll(filepath.Join(o.data, "Logs"), 0o755)
	if f, err := os.Create(filepath.Join(o.data, "Logs", "setup-"+time.Now().Format("20060102-150405")+".log")); err == nil {
		defer f.Close()
		out = tee{f, os.Stdout}
	}
	fmt.Fprintf(out, "Jarvis Setup %s\n", m.Version)
	in := &installer{o: o, m: m, payload: payload, core: core, pf: platform(), log: out}
	if o.yes || !hasWindow {
		os.Exit(in.silent())
	}
	os.Exit(runWindow(in))
}

// tee writes to the log and, when there is one, the console.
type tee struct{ log, console io.Writer }

func (t tee) Write(b []byte) (int, error) { t.console.Write(b); return t.log.Write(b) }

// choice is what the person picked in the window.
type choice struct {
	Dir     string `json:"dir"`
	Desktop bool   `json:"desktop"`
	Startup bool   `json:"startup"`
	All     bool   `json:"all"` // for everyone on this PC
}

type installer struct {
	o       options
	m       *updater.Manifest
	payload []byte
	core    []byte
	pf      updater.Platform
	log     io.Writer
}

// state says what this run would do.
type state struct {
	Mode    string `json:"mode"` // install | update | same | newer
	Version string `json:"version"`
	From    string `json:"from,omitempty"`
	Dir     string `json:"dir"`
	AllDir  string `json:"allDir"`
	Size    int64  `json:"size"`
}

func (in *installer) look() state {
	s := state{Mode: "install", Version: in.m.Version, Dir: defaultDir(false), AllDir: defaultDir(true)}
	for _, f := range in.m.Files {
		s.Size += f.Size
	}
	found, ok := updater.Find(in.pf)
	if in.o.target != "" {
		found, ok = updater.Install{Dir: in.o.target, Version: updater.ExeVersion(filepath.Join(in.o.target, "Jarvis.exe"))}, true
	}
	if !ok {
		return s
	}
	s.Dir, s.From, s.Mode = found.Dir, found.Version, "update"
	if s.From != "" {
		switch c := updater.CompareVersions(s.From, in.m.Version); {
		case c == 0:
			s.Mode = "same"
		case c > 0:
			s.Mode = "newer"
		}
	}
	return s
}

// outcome is shown on the last page.
type outcome struct {
	From   string `json:"from,omitempty"`
	Dir    string `json:"dir"`
	Backup string `json:"backup,omitempty"`
}

// update replaces the installed copy.
func (in *installer) update(s state, ui updater.UI) (outcome, error) {
	opt := updater.Options{Payload: in.payload, TargetDir: s.Dir, DataDir: in.o.data, Assume: in.o.yes, NoLaunch: true, Repair: in.o.repair || s.Mode == "same", Platform: in.pf, UI: ui}
	res, err := updater.Run(context.Background(), opt)
	if updater.NeedsElevation(err) {
		if in.o.elevated {
			return outcome{}, fmt.Errorf("this folder is protected, also for an administrator: %s", s.Dir)
		}
		ui.Step("Waiting for your permission (this copy is for everyone on this PC)…")
		args := fmt.Sprintf(`--elevated --yes --no-launch --target "%s" --data "%s"`, s.Dir, in.o.data)
		if opt.Repair {
			args += " --repair"
		}
		code, err := updater.RunElevated(args)
		if err != nil {
			return outcome{}, fmt.Errorf("%w. Nothing was changed", err)
		}
		if code != 0 {
			return outcome{}, fmt.Errorf("the update didn't finish. Your previous version is still there. Details are in %s", filepath.Join(in.o.data, "Logs"))
		}
		return outcome{From: s.From, Dir: s.Dir}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	if res.AlreadyDone && s.Mode == "update" {
		return outcome{}, fmt.Errorf("the updater found version %s already there, so nothing was replaced", s.Version)
	}
	return outcome{From: res.From, Dir: res.Dir, Backup: res.BackupDir}, nil
}

// run does what state and choice say.
func (in *installer) run(s state, c choice, ui updater.UI, progress func(done, total int64)) (outcome, error) {
	if s.Mode == "install" {
		return in.install(c, ui, progress)
	}
	return in.update(s, ui)
}

func (in *installer) silent() int {
	s := in.look()
	ui := consoleUI{in.log}
	if s.Mode == "newer" {
		ui.Info("A newer Jarvis (" + s.From + ") is already installed. Nothing was changed.")
		return 2
	}
	if s.Mode == "same" && !in.o.repair {
		ui.Info("Jarvis " + s.Version + " is already installed. Nothing to do.")
		return 0
	}
	res, err := in.run(s, choice{Dir: s.Dir, Desktop: true}, ui, func(int64, int64) {})
	if err != nil {
		ui.Step("Not finished")
		ui.Info(err.Error())
		return 2
	}
	ui.Step("Done")
	ui.Info("Jarvis " + s.Version + " is in " + res.Dir)
	if !in.o.noLaunch {
		in.pf.Launch(filepath.Join(res.Dir, "Jarvis.exe"))
	}
	return 0
}

type consoleUI struct{ out io.Writer }

func (u consoleUI) Step(msg string) { fmt.Fprintf(u.out, "\n> %s\n", msg) }
func (u consoleUI) Info(msg string) {
	fmt.Fprintf(u.out, "  %s\n", strings.ReplaceAll(msg, "\n", "\n  "))
}
func (u consoleUI) Confirm(title, msg string) bool     { return true }
func (u consoleUI) RetryCancel(title, msg string) bool { return false }

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/fsops"
	"jarvis/internal/inventory"
	"jarvis/internal/safety"
	"jarvis/internal/startup"
	"jarvis/internal/store"
	"jarvis/internal/transfer"
	"jarvis/internal/winx"
)

// runSelfTest exercises the platform integrations and prints a report.
// Run "Jarvis.exe --selftest" from a terminal to check a PC.
func runSelfTest(dataDir string) int {
	failed := 0
	check := func(name string, ok bool, detail string) {
		mark := "PASS"
		if !ok {
			mark = "FAIL"
			failed++
		}
		fmt.Printf("[%s] %-38s %s\n", mark, name, detail)
	}
	warn := func(name, detail string) { fmt.Printf("[INFO] %-38s %s\n", name, detail) }
	fmt.Printf("Jarvis %s self-test — %s\n\n", config.Version, time.Now().Format(time.RFC1123))

	known := winx.KnownFolders()
	check("Known folders (Documents, Downloads)", known.Documents != "" && known.Downloads != "", known.Documents+" | "+known.Downloads)
	sys := winx.GetSystemDirs()
	check("System folders", sys.SystemRoot != "" && sys.ProgramFiles != "", sys.SystemRoot+" | "+sys.ProgramFiles)
	drives := winx.Drives()
	fixed := 0
	for _, d := range drives {
		if d.Type == "fixed" && d.Ready {
			fixed++
		}
	}
	check("Drives", fixed > 0, fmt.Sprintf("%d drive(s), %d ready fixed", len(drives), fixed))
	si := winx.GetSystemInfo()
	check("System info", si.CPUCount > 0, fmt.Sprintf("%s · %s · %d CPUs · %d MB RAM", si.ComputerName, si.OS, si.CPUCount, si.MemTotal>>20))

	tmp := dataDir
	if tmp == "" {
		tmp = filepath.Join(os.TempDir(), fmt.Sprintf("jarvis-selftest-%d", time.Now().UnixNano()))
	}
	os.MkdirAll(tmp, 0o755)
	defer os.RemoveAll(tmp)
	db, err := store.Open(filepath.Join(tmp, "selftest.db"))
	check("SQLite database", err == nil, fmt.Sprint(err))
	if err != nil {
		return 1
	}
	defer db.Close()
	res, err := db.IntegrityCheck()
	check("Database integrity + migrations", err == nil && res == "ok", fmt.Sprintf("%s, schema v%d", res, db.SchemaVersion()))
	if err := db.BackupTo(filepath.Join(tmp, "copy.db")); err != nil {
		check("Database online backup", false, err.Error())
	} else {
		check("Database online backup", true, "VACUUM INTO ok")
	}

	inv := inventory.New(db)
	guard := safety.NewGuard(safety.Env{Sys: sys, Known: known, AppDirs: inv.AppDirs()}, func() bool { return true })
	sys32 := filepath.Join(sys.SystemRoot, "System32", "kernel32.dll")
	v1 := guard.Classify(sys32)
	check("Safety: System32 is Level 1", v1.Level == safety.Critical, v1.Reason)
	v2 := guard.Classify(filepath.Join(sys.ProgramFiles, "Some App", "app.exe"))
	check("Safety: Program Files is Level 2", v2.Level == safety.Program, v2.Reason)
	v3 := guard.Classify(filepath.Join(known.Downloads, "file.zip"))
	check("Safety: Downloads content is Level 3", v3.Level == safety.Personal, v3.Reason)
	v4 := guard.Classify(known.Downloads)
	check("Safety: Downloads folder itself is Level 1", v4.Level == safety.Critical, v4.Reason)
	meta := winx.FileMetaOf(sys32, true)
	check("File attributes (kernel32.dll)", meta.Exists, fmt.Sprintf("system=%v owner=%s", meta.System, meta.OwnerSID))
	if meta.OwnedByTrustedInstall {
		warn("TrustedInstaller ownership", "detected (extra Level 1 signal)")
	} else {
		warn("TrustedInstaller ownership", "not reported on this system")
	}
	vi := winx.FileVersion(sys32)
	check("Version info (kernel32.dll)", vi.FileVersion != "", vi.FileVersion+" "+vi.CompanyName)

	// journaled move + undo inside a personal temp area
	work := filepath.Join(os.TempDir(), fmt.Sprintf("jarvis-selftest-files-%d", time.Now().UnixNano()))
	os.MkdirAll(work, 0o755)
	defer os.RemoveAll(work)
	g2 := safety.NewGuard(safety.Env{Sys: sys, Known: known, PersonalRoots: []string{work}}, func() bool { return true })
	ex := &fsops.Executor{DB: db, Guard: g2}
	src := filepath.Join(work, "a.txt")
	os.WriteFile(src, []byte("jarvis"), 0o644)
	r, err := ex.Run(context.Background(), []fsops.Action{{Kind: fsops.KindMove, Src: src, Dst: filepath.Join(work, "Sub", "a.txt")}}, fsops.RunOptions{OpKind: "selftest", Mode: safety.Mode{Feature: "organizer"}})
	okMove := err == nil && r.Operation.Succeeded == 1
	check("Journaled move", okMove, fmt.Sprint(err))
	if okMove {
		u, err := ex.Undo(r.Operation.ID)
		_, statErr := os.Stat(src)
		check("Undo", err == nil && u.Restored == 1 && statErr == nil, fmt.Sprint(err))
	}
	// Recycle Bin
	rb := filepath.Join(work, "recycle-me.txt")
	os.WriteFile(rb, []byte("bye"), 0o644)
	if winx.CanRecycle(rb) {
		err = winx.RecycleFiles([]string{rb})
		_, statErr := os.Stat(rb)
		check("Recycle Bin (SHFileOperation)", err == nil && os.IsNotExist(statErr), fmt.Sprint(err))
	} else {
		warn("Recycle Bin", "temp folder is not on a local fixed drive; skipped")
	}
	if info, err := winx.RecycleBinInfo(); err == nil {
		check("Recycle Bin size query", true, fmt.Sprintf("%d item(s), %d MB", info.Items, info.Bytes>>20))
	} else {
		check("Recycle Bin size query", false, err.Error())
	}
	entries := winx.UninstallEntries()
	check("Installed apps (registry)", true, fmt.Sprintf("%d registered app(s)", len(entries)))
	st := startup.List()
	check("Startup entries", true, fmt.Sprintf("%d entr(ies)", len(st)))
	err = winx.SetRunAtLogin("JarvisSelfTest", `"C:\nonexistent.exe"`, true)
	okRun := err == nil && winx.RunAtLoginEnabled("JarvisSelfTest")
	winx.SetRunAtLogin("JarvisSelfTest", "", false)
	check("Start-with-Windows registry entry", okRun && !winx.RunAtLoginEnabled("JarvisSelfTest"), fmt.Sprint(err))
	ifs := transfer.Interfaces()
	names := []string{}
	for _, i := range ifs {
		names = append(names, i.Name+"="+i.IP)
	}
	if len(ifs) > 0 {
		check("Network for Wireless Transfer", true, strings.Join(names, ", "))
	} else {
		warn("Network for Wireless Transfer", "no private LAN address found (connect to Wi-Fi to use transfers)")
	}
	free := winx.FreeBytes(work)
	check("Free-space query", free > 0, fmt.Sprintf("%d GB free", free>>30))
	fmt.Println()
	if failed == 0 {
		fmt.Println("All checks passed.")
		return 0
	}
	fmt.Printf("%d check(s) failed.\n", failed)
	return 1
}

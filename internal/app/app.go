// Package app wires every module together, owns startup/shutdown, database
// recovery and the background scheduler.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"jarvis/internal/backup"
	"jarvis/internal/cleanup"
	"jarvis/internal/config"
	"jarvis/internal/finance"
	"jarvis/internal/fsops"
	"jarvis/internal/inventory"
	"jarvis/internal/jobs"
	"jarvis/internal/launcher"
	"jarvis/internal/library"
	"jarvis/internal/organizer"
	"jarvis/internal/plugins"
	"jarvis/internal/power"
	"jarvis/internal/renamer"
	"jarvis/internal/safety"
	"jarvis/internal/storage"
	"jarvis/internal/store"
	"jarvis/internal/transfer"
	"jarvis/internal/wallpaper"
	"jarvis/internal/wellbeing"
	"jarvis/internal/winx"
	"jarvis/internal/work"
)

// Notice is shown once in the interface (e.g. database recovered).
type Notice struct {
	Level   string `json:"level"` // info | warning | error
	Message string `json:"message"`
}

// App holds every module.
type App struct {
	Paths    config.Paths
	Sys      winx.SystemDirs
	Known    config.Known
	ExePath  string
	Log      *log.Logger
	Notices  []Notice
	Settings *config.Manager

	mu        sync.RWMutex
	DB        *store.DB
	Guard     *safety.Guard
	Exec      *fsops.Executor
	Jobs      *jobs.Manager
	Organizer *organizer.Organizer
	Renamer   *renamer.Renamer
	Inventory *inventory.Inventory
	Storage   *storage.Analyzer
	Cleaner   *cleanup.Cleaner
	Plugins   *plugins.Manager
	Transfer  *transfer.Service
	Launcher  *launcher.Launcher
	Backup    *backup.Service
	Finance   *finance.Service
	Work      *work.Service
	Library   *library.Service
	Breaks    *wellbeing.Service
	Power     *power.Service
	Wallpaper *wallpaper.Service

	// Hooks supplied by the window host.
	HostNotify func(title, message string)
	OwnerHWND  func() uintptr
	ShowPage   func(page string) // open the window on a page

	notes noteList

	lastCleanup *cleanup.Result
	stop        context.CancelFunc
	logFile     *os.File
	financeBusy atomic.Bool
	eqMu        sync.Mutex
}

// New starts the application core.
func New(paths config.Paths) (*App, error) {
	if err := paths.EnsureDirs(); err != nil {
		return nil, fmt.Errorf("can't create %s: %w", paths.DataDir, err)
	}
	a := &App{Paths: paths, Sys: winx.GetSystemDirs(), Known: winx.KnownFolders(), Jobs: jobs.NewManager()}
	a.ExePath, _ = os.Executable()
	a.Log, a.logFile = openLog(paths.LogDir)
	db, err := a.openDatabase()
	if err != nil {
		return nil, err
	}
	a.DB = db
	if n, err := db.RecoverInterrupted(); err == nil && n > 0 {
		a.Notices = append(a.Notices, Notice{"warning", fmt.Sprintf("%d file operation(s) were interrupted last time (e.g. power loss). Completed steps were kept and can be undone from History.", n)})
	}
	defaults := config.Defaults(a.Known, paths)
	a.Settings, err = config.NewManager(db, defaults)
	if err != nil {
		return nil, err
	}
	a.Guard = safety.NewGuard(safety.Env{}, func() bool { return a.Settings.Get().SafetyLock })
	a.buildModules()
	a.RefreshGuard()
	a.updateNotice()
	a.Log.Printf("Jarvis %s started (data: %s)", config.Version, paths.DataDir)
	return a, nil
}

func openLog(dir string) (*log.Logger, *os.File) {
	name := filepath.Join(dir, "jarvis-"+time.Now().Format("2006-01-02")+".log")
	f, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	var w io.Writer = os.Stderr
	if err == nil {
		w = f
	}
	// keep 14 days of logs
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 14*24*time.Hour && strings.HasPrefix(e.Name(), "jarvis-") {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	return log.New(w, "", log.LstdFlags), f
}

// dbBackupDir holds automatic internal database snapshots used for recovery.
func (a *App) dbBackupDir() string { return filepath.Join(a.Paths.DataDir, "DatabaseBackups") }

// openDatabase opens the database; if it is damaged it is set aside and the
// newest healthy internal snapshot is restored (or a fresh one is created).
func (a *App) openDatabase() (*store.DB, error) {
	db, err := store.Open(a.Paths.DBPath)
	if errors.Is(err, store.ErrMigration) {
		// The file is healthy but couldn't be upgraded: never set it aside or
		// replace it with a snapshot. Stop and explain instead.
		a.Log.Printf("database upgrade failed: %v", err)
		return nil, fmt.Errorf("%v. Your data is unchanged; a copy made before the upgrade is in %s", err, a.dbBackupDir())
	}
	if err == nil {
		if res, ierr := db.IntegrityCheck(); ierr == nil && res == "ok" {
			return db, nil
		} else {
			a.Log.Printf("database integrity check failed: %v %s", ierr, res)
			db.Close()
		}
	} else {
		a.Log.Printf("database open failed: %v", err)
	}
	bad := a.Paths.DBPath + ".damaged-" + time.Now().Format("20060102-150405")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Rename(a.Paths.DBPath+suffix, bad+suffix)
	}
	snaps, _ := filepath.Glob(filepath.Join(a.dbBackupDir(), "jarvis-*.db"))
	sort.Sort(sort.Reverse(sort.StringSlice(snaps)))
	for _, snap := range snaps {
		if copyFile(snap, a.Paths.DBPath) != nil {
			continue
		}
		if db, err := store.Open(a.Paths.DBPath); err == nil {
			if res, _ := db.IntegrityCheck(); res == "ok" {
				a.Notices = append(a.Notices, Notice{"warning", "Jarvis's database was damaged and has been restored from the automatic snapshot " + filepath.Base(snap) + ". The damaged copy was kept as " + filepath.Base(bad) + "."})
				return db, nil
			}
			db.Close()
		}
		os.Remove(a.Paths.DBPath)
	}
	db, err = store.Open(a.Paths.DBPath)
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(bad); statErr == nil {
		a.Notices = append(a.Notices, Notice{"error", "Jarvis's database was damaged and no healthy snapshot was found, so a new one was started. The damaged copy was kept as " + filepath.Base(bad) + "."})
	}
	return db, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (a *App) buildModules() {
	db := a.DB
	a.Exec = &fsops.Executor{DB: db, Guard: a.Guard}
	a.Organizer = &organizer.Organizer{DB: db, Guard: a.Guard, Exec: a.Exec}
	a.Renamer = &renamer.Renamer{Guard: a.Guard, Exec: a.Exec}
	a.Inventory = inventory.New(db)
	a.Storage = &storage.Analyzer{DB: db, Guard: a.Guard}
	a.Cleaner = &cleanup.Cleaner{DB: db, Guard: a.Guard, Exec: a.Exec, Inventory: a.Inventory, Sys: a.Sys}
	a.Cleaner.Known.Downloads, a.Cleaner.Known.Desktop = a.Known.Downloads, a.Known.Desktop
	a.Plugins = plugins.New(db, a.Sys, a.Known.Documents)
	a.Launcher = &launcher.Launcher{DB: db}
	comp, _ := os.Hostname()
	a.Backup = &backup.Service{DB: db, Guard: a.Guard, Computer: comp}
	a.Transfer = &transfer.Service{DB: db, Guard: a.Guard, Settings: a.Settings.Get, CertDir: a.Paths.CertDir, Label: comp,
		Logf: a.Log.Printf, OnEvent: func(kind, msg string) {
			if kind == "confirm" || kind == "recording" || kind == "ended" {
				a.Notify("Jarvis · Wireless Transfer", msg)
			}
		}}
	devTransfer(a.Transfer)
	a.Finance = finance.New(db, a.Paths.DataDir, a.Paths.OutputDocuments(a.Known), a.Log)
	a.Finance.Notify = a.Notify
	finance.Recycle = winx.RecycleFiles
	a.Finance.Offline = func() bool { return a.Settings.Get().OfflineMode }
	a.Finance.NetLog = a.logRequest
	a.Work = work.New(db, a.Finance)
	a.Work.Notify = a.Notify
	a.Library = &library.Service{DB: db}
	if a.Breaks == nil { // keep the running timer and window hooks when data is restored
		a.Breaks = wellbeing.New(db, func() config.Breaks { return a.Settings.Get().Breaks }, a.Log.Printf)
		a.Breaks.Notify, a.Breaks.Chime = a.Notify, a.Chime
		a.Breaks.Idle, a.Breaks.Busy, a.Breaks.Lock = winx.IdleTime, busyReason, winx.LockWorkStation
	} else {
		a.Breaks.SetDB(db)
	}
	a.buildPower()
	a.buildWallpaper()
}

// logRequest records an internet request so Settings › Privacy can show
// exactly what left this PC.
func (a *App) logRequest(rawURL, purpose, sent, result string) {
	host := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		host = u.Host
	}
	a.DB.Exec(`INSERT INTO net_log(at,host,purpose,sent,result) VALUES(?,?,?,?,?)`, store.Now(), host, purpose, sent, result)
	a.DB.Exec(`DELETE FROM net_log WHERE id <= (SELECT MAX(id) FROM net_log) - 500`)
}

// RefreshGuard rebuilds the Safety Guard's knowledge of this PC.
func (a *App) RefreshGuard() {
	set := a.Settings.Get()
	env := safety.Env{Sys: a.Sys, Known: a.Known, PersonalRoots: set.PersonalRoots,
		QuarantineDirs: []string{set.QuarantineDir}}
	env.AppDirs = a.Inventory.AppDirs()
	env.PluginDirs = a.Plugins.PluginDirs()
	for _, c := range cleanup.KnownCacheDirs(a.Sys) {
		env.CacheDirs = append(env.CacheDirs, c.Path)
	}
	if a.ExePath != "" {
		env.JarvisDirs = append(env.JarvisDirs, filepath.Dir(a.ExePath))
	}
	env.JarvisDirs = append(env.JarvisDirs, a.Paths.DataDir)
	// the quarantine and backup folders are Jarvis-managed; keep quarantine
	// personal-level (Level 3) so it can be restored/purged, data dir otherwise Level 2
	rows, err := a.DB.Query(`SELECT path, level, note FROM protected_paths`)
	if err == nil {
		for rows.Next() {
			var r safety.Rule
			rows.Scan(&r.Path, &r.Level, &r.Note)
			env.CustomRules = append(env.CustomRules, r)
		}
		rows.Close()
	}
	rows, err = a.DB.Query(`SELECT path FROM scan_exclusions`)
	if err == nil {
		for rows.Next() {
			var p string
			rows.Scan(&p)
			env.Exclusions = append(env.Exclusions, p)
		}
		rows.Close()
	}
	a.Guard.Update(env)
}

// SetLastCleanup caches the latest cleanup scan for the dashboard.
func (a *App) SetLastCleanup(r *cleanup.Result) {
	a.mu.Lock()
	a.lastCleanup = r
	a.mu.Unlock()
	if r != nil {
		sum, _ := json.Marshal(map[string]any{"summaries": r.Summaries, "finishedAt": r.FinishedAt})
		a.DB.SetSetting("cleanup.lastSummary", json.RawMessage(sum))
	}
}

// LastCleanup returns the cached cleanup result.
func (a *App) LastCleanup() *cleanup.Result {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lastCleanup
}

// StartBackground runs scheduled work until Close.
func (a *App) StartBackground() {
	ctx, cancel := context.WithCancel(context.Background())
	a.stop = cancel
	go a.runBreaks(ctx)
	go a.runPower(ctx)
	go func() {
		time.Sleep(20 * time.Second)
		a.snapshotDB(false)
		a.tick(ctx)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.tick(ctx)
			}
		}
	}()
}

func (a *App) tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			a.Log.Printf("background task error: %v", r)
		}
	}()
	set := a.Settings.Get()
	if notes := a.Organizer.RunDueSchedules(ctx, 0); len(notes) > 0 {
		a.Notify("Jarvis · Auto-organise", strings.Join(notes, "\n"))
	}
	a.Storage.Drives(set.StorageSnapshotHrs)
	// daily internal DB snapshot + user-visible automatic app backup
	a.snapshotDB(false)
	if set.AutoBackupDays > 0 && time.Since(a.Backup.LastAuto()) > time.Duration(set.AutoBackupDays)*24*time.Hour {
		if _, err := a.Backup.CreateAppBackup(ctx, set.BackupDir, set, true); err != nil {
			a.Log.Printf("automatic backup failed: %v", err)
		} else {
			a.pruneAutoBackups(set.BackupKeep)
		}
	}
	if set.HistoryRetainDays > 0 {
		a.DB.PurgeHistory(set.HistoryRetainDays)
	}
	a.Work.Tick()
	// Finance runs on its own goroutine so a slow exchange-rate download
	// never delays the other scheduled work.
	if f := a.Finance; f != nil && a.financeBusy.CompareAndSwap(false, true) {
		go func() {
			defer a.financeBusy.Store(false)
			f.Tick(ctx)
		}()
	}
}

// snapshotDB writes an internal database snapshot (kept for recovery).
func (a *App) snapshotDB(force bool) error {
	dir := a.dbBackupDir()
	os.MkdirAll(dir, 0o755)
	snaps, _ := filepath.Glob(filepath.Join(dir, "jarvis-*.db"))
	sort.Strings(snaps)
	if !force && len(snaps) > 0 {
		if fi, err := os.Stat(snaps[len(snaps)-1]); err == nil && time.Since(fi.ModTime()) < 24*time.Hour {
			return nil
		}
	}
	dst := filepath.Join(dir, "jarvis-"+time.Now().Format("20060102-150405")+".db")
	if err := a.DB.BackupTo(dst); err != nil {
		a.Log.Printf("database snapshot failed: %v", err)
		return err
	}
	snaps = append(snaps, dst)
	for len(snaps) > 7 {
		os.Remove(snaps[0])
		snaps = snaps[1:]
	}
	return nil
}

// SnapshotNow forces an internal database snapshot.
func (a *App) SnapshotNow() error { return a.snapshotDB(true) }

func (a *App) pruneAutoBackups(keep int) {
	autos := a.Backup.AutoBackups()
	for i, r := range autos {
		if i < keep {
			continue
		}
		if r.Exists {
			if err := winx.RecycleFiles([]string{r.Path}); err != nil {
				continue
			}
		}
		a.Backup.Forget(r.ID)
	}
}

// RestoreAppData replaces the live database with one from an app-data backup.
// The current database is kept beside it as jarvis.db.before-restore-*.
func (a *App) RestoreAppData(ctx context.Context, backupPath string) error {
	dbPath, _, err := backup.ExtractAppDB(ctx, backupPath, a.Paths.TempDir)
	if err != nil {
		return err
	}
	a.Transfer.Stop("Jarvis is restoring its data")
	a.mu.Lock()
	defer a.mu.Unlock()
	keep := a.Paths.DBPath + ".before-restore-" + time.Now().Format("20060102-150405")
	if err := a.DB.BackupTo(keep); err != nil {
		os.Remove(dbPath)
		return fmt.Errorf("couldn't save the current data before restoring: %w", err)
	}
	a.DB.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		os.Remove(a.Paths.DBPath + suffix)
	}
	if err := copyFile(dbPath, a.Paths.DBPath); err != nil {
		copyFile(keep, a.Paths.DBPath)
		db, _ := store.Open(a.Paths.DBPath)
		a.DB = db
		a.buildModules()
		return err
	}
	os.Remove(dbPath)
	db, err := store.Open(a.Paths.DBPath)
	if err != nil {
		copyFile(keep, a.Paths.DBPath)
		db, _ = store.Open(a.Paths.DBPath)
	}
	a.DB = db
	if m, err := config.NewManager(db, config.Defaults(a.Known, a.Paths)); err == nil {
		a.Settings = m
	}
	a.Guard = safety.NewGuard(safety.Env{}, func() bool { return a.Settings.Get().SafetyLock })
	a.buildModules()
	go a.RefreshGuard()
	a.Log.Printf("app data restored from %s (previous data kept at %s)", backupPath, keep)
	return nil
}

// Close stops background work and closes the database.
func (a *App) Close() {
	if a.stop != nil {
		a.stop()
	}
	a.Transfer.Stop("Jarvis was closed")
	a.DB.Close()
	if a.logFile != nil {
		a.Log.SetOutput(io.Discard)
		a.logFile.Close()
	}
}

// RunAtLoginCommand returns the command registered for "Start with Windows".
func (a *App) RunAtLoginCommand() string {
	if a.Sys.Mac {
		return `"` + a.ExePath + `" --background --minimized`
	}
	return `"` + a.ExePath + `" --minimized`
}

// updateNotice tells you once that the updater installed a new version.
func (a *App) updateNotice() {
	p := filepath.Join(a.Paths.DataDir, "Updates", "last-update.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var u struct {
		From      string `json:"from"`
		To        string `json:"to"`
		BackupDir string `json:"backupDir"`
		Shown     bool   `json:"shown"`
	}
	if json.Unmarshal(b, &u) != nil || u.Shown || u.To != config.Version {
		return
	}
	a.Notices = append(a.Notices, Notice{"info", fmt.Sprintf("Jarvis was updated from %s to %s. Your data was kept. New in 6: Control. Set the sound of every speaker and headphone, turn Bluetooth, USB and other devices on and off, change the wallpaper, manage the tray, and shut down, restart or wake this PC now or on a schedule. A copy of the previous version is in %s.", u.From, u.To, u.BackupDir)})
	var m map[string]any
	json.Unmarshal(b, &m)
	m["shown"] = true
	nb, _ := json.MarshalIndent(m, "", "  ")
	os.WriteFile(p, nb, 0o644)
}

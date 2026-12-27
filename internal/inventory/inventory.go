// Package inventory keeps a local history of installed applications. Each
// scan is compared with the previous one; installs, removals and version
// changes are recorded with their evidence and a confidence label so
// confirmed facts are never mixed up with inferences.
package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// App is an application record.
type App struct {
	ID              int64  `json:"id"`
	Key             string `json:"key"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Publisher       string `json:"publisher"`
	InstallLocation string `json:"installLocation"`
	InstallDate     string `json:"installDate"`
	UninstallString string `json:"uninstallString"`
	DisplayIcon     string `json:"displayIcon"`
	SizeKB          int64  `json:"sizeKb"`
	Source          string `json:"source"`
	FirstSeen       string `json:"firstSeen"`
	LastSeen        string `json:"lastSeen"`
	Status          string `json:"status"`
	RemovedAt       string `json:"removedAt"`
	Baseline        bool   `json:"baseline"`
	LocationExists  bool   `json:"locationExists"`
}

// Event is a recorded change.
type Event struct {
	ID         int64  `json:"id"`
	AppID      int64  `json:"appId"`
	AppName    string `json:"appName"`
	Event      string `json:"event"` // installed | uninstalled | version_changed | reappeared | first_seen
	OccurredAt string `json:"occurredAt"`
	DetectedAt string `json:"detectedAt"`
	Confidence string `json:"confidence"` // confirmed | inferred
	Evidence   string `json:"evidence"`
	OldValue   string `json:"oldValue"`
	NewValue   string `json:"newValue"`
	Source     string `json:"source"`
}

// ScanResult summarises a scan.
type ScanResult struct {
	Total           int      `json:"total"`
	Added           int      `json:"added"`
	Removed         int      `json:"removed"`
	Changed         int      `json:"changed"`
	Baseline        bool     `json:"baseline"`
	InstallerEvents int      `json:"installerEvents"`
	Warnings        []string `json:"warnings"`
	TakenAt         string   `json:"takenAt"`
}

// Inventory is the module.
type Inventory struct {
	DB *store.DB
	// Hooks so tests can inject data.
	Entries   func() []winx.UninstallEntry
	StoreApps func() ([]winx.UninstallEntry, error)
	MSIEvents func(int) ([]winx.InstallerEvent, error)
}

// New returns an inventory using the real Windows sources.
func New(db *store.DB) *Inventory {
	return &Inventory{DB: db, Entries: winx.UninstallEntries, StoreApps: winx.StoreApps, MSIEvents: winx.InstallerEvents}
}

func (inv *Inventory) addEvent(tx *sql.Tx, e Event) {
	var ref any
	if e.Source == "Windows Installer log" {
		ref = e.OldValue
		e.OldValue = ""
	}
	tx.Exec(`INSERT OR IGNORE INTO app_events(app_id,app_name,event,occurred_at,detected_at,confidence,evidence,old_value,new_value,source,source_ref)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, nullID(e.AppID), e.AppName, e.Event, e.OccurredAt, e.DetectedAt, e.Confidence, e.Evidence, e.OldValue, e.NewValue, e.Source, ref)
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// Scan reads installed applications and records differences.
func (inv *Inventory) Scan(ctx context.Context, includeStore bool) (*ScanResult, error) {
	res := &ScanResult{TakenAt: store.Now(), Warnings: []string{}}
	entries := inv.Entries()
	storeOK := true
	if includeStore && inv.StoreApps != nil {
		sa, err := inv.StoreApps()
		if err != nil {
			storeOK = false
			res.Warnings = append(res.Warnings, "Microsoft Store apps couldn't be read this time, so their status wasn't changed: "+err.Error())
		}
		entries = append(entries, sa...)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var prevSnap string
	inv.DB.QueryRow(`SELECT COALESCE(MAX(taken_at),'') FROM inventory_snapshots`).Scan(&prevSnap)
	res.Baseline = prevSnap == ""
	existing := map[string]App{}
	all, err := inv.list("")
	if err != nil {
		return nil, err
	}
	for _, a := range all {
		existing[a.Key] = a
	}
	now := res.TakenAt
	seen := map[string]bool{}
	err = inv.DB.Tx(func(tx *sql.Tx) error {
		for _, e := range entries {
			seen[e.Key] = true
			prev, ok := existing[e.Key]
			if !ok {
				r, err := tx.Exec(`INSERT INTO apps(app_key,name,version,publisher,install_location,install_date,uninstall_string,display_icon,estimated_size_kb,source,first_seen,last_seen,status,baseline)
					VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'installed',?)`, e.Key, e.Name, e.Version, e.Publisher, e.InstallLocation, e.InstallDate, e.UninstallString, e.DisplayIcon, e.EstimatedSizeKB, e.Source, now, now, store.BoolInt(res.Baseline))
				if err != nil {
					return err
				}
				id, _ := r.LastInsertId()
				if !res.Baseline {
					res.Added++
					ev := Event{AppID: id, AppName: e.Name, Event: "installed", DetectedAt: now, Confidence: "confirmed", NewValue: e.Version, Source: "Installed apps list",
						Evidence: fmt.Sprintf("New in the list of installed apps since the previous scan (%s).", short(prevSnap))}
					if e.InstallDate != "" {
						ev.OccurredAt = e.InstallDate
						ev.Evidence += " " + winx.Local("Windows") + " records the install date as " + e.InstallDate + "."
					} else {
						ev.Evidence += " Exact install time unknown."
					}
					inv.addEvent(tx, ev)
				}
				continue
			}
			if prev.Status == "removed" {
				res.Added++
				inv.addEvent(tx, Event{AppID: prev.ID, AppName: e.Name, Event: "reappeared", DetectedAt: now, Confidence: "confirmed", NewValue: e.Version,
					Source: "Installed apps list", Evidence: "The app is registered again (reinstalled or restored)."})
			}
			if prev.Version != e.Version && prev.Version != "" && e.Version != "" {
				res.Changed++
				inv.addEvent(tx, Event{AppID: prev.ID, AppName: e.Name, Event: "version_changed", DetectedAt: now, Confidence: "confirmed",
					OldValue: prev.Version, NewValue: e.Version, Source: "Installed apps list", Evidence: "Registered version changed between scans."})
			}
			_, err := tx.Exec(`UPDATE apps SET name=?,version=?,publisher=?,install_location=?,install_date=?,uninstall_string=?,display_icon=?,estimated_size_kb=?,source=?,last_seen=?,status='installed',removed_detected_at=NULL WHERE id=?`,
				e.Name, e.Version, e.Publisher, e.InstallLocation, e.InstallDate, e.UninstallString, e.DisplayIcon, e.EstimatedSizeKB, e.Source, now, prev.ID)
			if err != nil {
				return err
			}
		}
		// removals — only if this scan clearly worked
		if len(entries) == 0 && len(existing) > 0 {
			res.Warnings = append(res.Warnings, "No installed apps were found this time, so no removals were recorded.")
			return nil
		}
		for key, a := range existing {
			if seen[key] || a.Status != "installed" {
				continue
			}
			if a.Source == "Microsoft Store" && (!storeOK || !includeStore) {
				continue
			}
			res.Removed++
			tx.Exec(`UPDATE apps SET status='removed', removed_detected_at=? WHERE id=?`, now, a.ID)
			ev := Event{AppID: a.ID, AppName: a.Name, Event: "uninstalled", DetectedAt: now, Confidence: "confirmed", OldValue: a.Version, Source: "Installed apps list",
				Evidence: fmt.Sprintf("It disappeared from the list of installed apps between %s and %s.", short(a.LastSeen), short(now))}
			if a.InstallLocation != "" {
				if _, err := os.Stat(a.InstallLocation); err == nil {
					ev.Evidence += " Its folder still exists at " + a.InstallLocation + " (possible leftovers)."
				} else {
					ev.Evidence += " Its install folder is gone."
				}
			}
			inv.addEvent(tx, ev)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Windows Installer event log (confirmed MSI installs/removals, including history before Jarvis)
	if inv.MSIEvents != nil {
		evs, err := inv.MSIEvents(500)
		if err != nil {
			res.Warnings = append(res.Warnings, "Windows Installer history unavailable: "+err.Error())
		}
		inv.DB.Tx(func(tx *sql.Tx) error {
			for _, me := range evs {
				ev := Event{AppName: me.Product, Event: "installed", OccurredAt: me.Time.Local().Format("2006-01-02 15:04"), DetectedAt: now,
					Confidence: "confirmed", NewValue: me.Version, Source: "Windows Installer log", OldValue: me.RecordID,
					Evidence: fmt.Sprintf("Windows Installer event %d recorded a successful operation.", me.EventID)}
				if me.Removal {
					ev.Event = "uninstalled"
				}
				before := 0
				tx.QueryRow(`SELECT COUNT(*) FROM app_events WHERE source=? AND source_ref=?`, ev.Source, me.RecordID).Scan(&before)
				if before == 0 {
					res.InstallerEvents++
				}
				inv.addEvent(tx, ev)
			}
			return nil
		})
	}
	var total int
	inv.DB.QueryRow(`SELECT COUNT(*) FROM apps WHERE status='installed'`).Scan(&total)
	res.Total = total
	inv.DB.Exec(`INSERT INTO inventory_snapshots(taken_at,app_count,added,removed,changed,baseline) VALUES(?,?,?,?,?,?)`, now, total, res.Added, res.Removed, res.Changed, store.BoolInt(res.Baseline))
	return res, nil
}

func short(ts string) string {
	if ts == "" {
		return "an earlier scan"
	}
	t := store.ParseTime(ts)
	if t.IsZero() {
		return ts
	}
	return t.Local().Format("2 Jan 2006 15:04")
}

func (inv *Inventory) list(status string) ([]App, error) {
	q := `SELECT id,app_key,name,version,publisher,install_location,install_date,uninstall_string,display_icon,estimated_size_kb,source,first_seen,last_seen,status,COALESCE(removed_detected_at,''),baseline FROM apps`
	args := []any{}
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY name COLLATE NOCASE`
	rows, err := inv.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		var a App
		var b int
		if err := rows.Scan(&a.ID, &a.Key, &a.Name, &a.Version, &a.Publisher, &a.InstallLocation, &a.InstallDate, &a.UninstallString,
			&a.DisplayIcon, &a.SizeKB, &a.Source, &a.FirstSeen, &a.LastSeen, &a.Status, &a.RemovedAt, &b); err != nil {
			return nil, err
		}
		a.Baseline = b == 1
		out = append(out, a)
	}
	return out, rows.Err()
}

// Apps returns applications by status ("installed", "removed" or "" for all).
func (inv *Inventory) Apps(status string) ([]App, error) {
	apps, err := inv.list(status)
	for i := range apps {
		if apps[i].InstallLocation != "" {
			_, e := os.Stat(apps[i].InstallLocation)
			apps[i].LocationExists = e == nil
		}
	}
	return apps, err
}

// Get returns one app.
func (inv *Inventory) Get(id int64) (*App, error) {
	all, err := inv.list("")
	if err != nil {
		return nil, err
	}
	for _, a := range all {
		if a.ID == id {
			return &a, nil
		}
	}
	return nil, fmt.Errorf("app not found")
}

// Events returns recent change events.
func (inv *Inventory) Events(limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 300
	}
	rows, err := inv.DB.Query(`SELECT id,COALESCE(app_id,0),app_name,event,occurred_at,detected_at,confidence,evidence,old_value,new_value,source
		FROM app_events ORDER BY CASE WHEN occurred_at<>'' THEN occurred_at ELSE detected_at END DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		rows.Scan(&e.ID, &e.AppID, &e.AppName, &e.Event, &e.OccurredAt, &e.DetectedAt, &e.Confidence, &e.Evidence, &e.OldValue, &e.NewValue, &e.Source)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Snapshot is one scan's summary.
type Snapshot struct {
	TakenAt  string `json:"takenAt"`
	AppCount int    `json:"appCount"`
	Added    int    `json:"added"`
	Removed  int    `json:"removed"`
	Changed  int    `json:"changed"`
	Baseline bool   `json:"baseline"`
}

// Snapshots returns scan history.
func (inv *Inventory) Snapshots(limit int) ([]Snapshot, error) {
	rows, err := inv.DB.Query(`SELECT taken_at,app_count,added,removed,changed,baseline FROM inventory_snapshots ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Snapshot{}
	for rows.Next() {
		var s Snapshot
		var b int
		rows.Scan(&s.TakenAt, &s.AppCount, &s.Added, &s.Removed, &s.Changed, &b)
		s.Baseline = b == 1
		out = append(out, s)
	}
	return out, rows.Err()
}

// AppDirs returns install folders for the Safety Guard.
func (inv *Inventory) AppDirs() []safety.AppDir {
	apps, _ := inv.list("installed")
	var out []safety.AppDir
	for _, a := range apps {
		if a.InstallLocation != "" {
			out = append(out, safety.AppDir{Path: a.InstallLocation, Name: a.Name})
		}
	}
	return out
}

// --------------------------------------------------------------- leftovers

// Leftover is a folder that may belong to software that is no longer installed.
type Leftover struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Files      int    `json:"files"`
	Modified   string `json:"modified"`
	Reason     string `json:"reason"`
	Confidence string `json:"confidence"` // likely | possible
	RelatedApp string `json:"relatedApp"`
	Truncated  bool   `json:"truncated"`
}

var systemFolders = map[string]bool{}

func init() {
	for _, n := range []string{"microsoft", "windows", "common files", "package cache", "packages", "temp", "microsoft.net",
		"windowsapps", "modifiablewindowsapps", "internet explorer", "msbuild", "reference assemblies", "dotnet", "windows defender",
		"windows mail", "windows media player", "windows nt", "windows photo viewer", "windows portable devices", "windows security",
		"windowspowershell", "uninstall information", "windows defender advanced threat protection", "windows sidebar", "microsoft office",
		"microsoft onedrive", "onedrive", "crashdumps", "d3dscache", "connecteddevicesplatform", "comms", "peernetworking", "programs",
		"publishers", "virtualstore", "history", "regid.1991-06.com.microsoft", "ssh", "usoshared", "usoprivate", "softwaredistribution",
		"device stage", "desktop", "documents", "start menu", "templates", "application data", "jarvis", "nvidia corporation", "nvidia",
		"intel", "amd", "realtek", "package", "regid", "oem", "dell", "hp", "lenovo", "asus",
		"system32", "fonts", "squirreltemp", "identities", "media center programs", "msn", "gamebar", "xbox", "ati",
		"workspaces", "crypto", "credentials", "protect", "systemcertificates", "spoolerlogs", "soft", "vault", "wsl"} {
		systemFolders[n] = true
	}
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FindLeftovers looks for program-data folders not matching any installed
// application. Every result is an inference to review, never deleted automatically.
func (inv *Inventory) FindLeftovers(ctx context.Context, sys winx.SystemDirs, progress func(string)) ([]Leftover, error) {
	apps, err := inv.list("")
	if err != nil {
		return nil, err
	}
	type tok struct {
		name, pub, loc string
		removed        bool
		app            string
	}
	var toks []tok
	for _, a := range apps {
		toks = append(toks, tok{name: norm(a.Name), pub: norm(a.Publisher), loc: safety.Norm(a.InstallLocation), removed: a.Status == "removed", app: a.Name})
	}
	if sys.Mac { // folder names in Library rarely match app names: too many wrong guesses
		return []Leftover{}, nil
	}
	parents := []string{sys.ProgramFiles, sys.ProgramFilesX86, sys.ProgramData, sys.AppData, sys.LocalAppData}
	if sys.LocalAppData != "" {
		parents = append(parents, filepath.Join(sys.LocalAppData, "Programs"))
	}
	out := []Leftover{}
	seen := map[string]bool{}
	for _, parent := range parents {
		if parent == "" || seen[strings.ToLower(parent)] {
			continue
		}
		seen[strings.ToLower(parent)] = true
		ents, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			lname := strings.ToLower(name)
			if systemFolders[lname] || strings.HasPrefix(lname, "windows") || strings.HasPrefix(lname, "microsoft") || strings.HasPrefix(lname, "{") || strings.HasPrefix(lname, ".") {
				continue
			}
			full := filepath.Join(parent, name)
			if info, err := os.Lstat(full); err != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			nfull := safety.Norm(full)
			nn := norm(name)
			if len(nn) < 3 {
				continue
			}
			matchedInstalled, matchedRemoved := false, ""
			for _, t := range toks {
				hit := false
				if t.loc != "" && (strings.HasPrefix(t.loc, nfull) || strings.HasPrefix(nfull, t.loc)) {
					hit = true
				} else if strings.Contains(t.name, nn) || (len(t.pub) >= 3 && (strings.Contains(t.pub, nn) || strings.Contains(nn, t.pub))) || (len(t.name) >= 4 && strings.Contains(nn, t.name)) {
					hit = true
				}
				if hit {
					if t.removed {
						if matchedRemoved == "" {
							matchedRemoved = t.app
						}
					} else {
						matchedInstalled = true
						break
					}
				}
			}
			if matchedInstalled {
				continue
			}
			if progress != nil {
				progress(full)
			}
			size, files, mod, trunc := dirSize(ctx, full, 20000, 4*time.Second)
			if files == 0 && size == 0 && mod.IsZero() {
				continue
			}
			l := Leftover{Path: full, Size: size, Files: files, Modified: store.FormatTime(mod), Truncated: trunc}
			if matchedRemoved != "" {
				l.Confidence, l.RelatedApp = "likely", matchedRemoved
				l.Reason = fmt.Sprintf("Belongs to %s, which Jarvis saw being uninstalled.", matchedRemoved)
			} else {
				l.Confidence = "possible"
				l.Reason = "No installed app matches this folder's name. It may be left over from removed software — or used by a tool Windows doesn't list. Review before removing."
			}
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence == "likely"
		}
		return out[i].Size > out[j].Size
	})
	return out, nil
}

func dirSize(ctx context.Context, dir string, maxFiles int, maxTime time.Duration) (size int64, files int, newest time.Time, truncated bool) {
	deadline := time.Now().Add(maxTime)
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil || files >= maxFiles || time.Now().After(deadline) {
			truncated = true
			return filepath.SkipAll
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil {
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			if !d.IsDir() {
				files++
				size += info.Size()
			}
		}
		return nil
	})
	return
}

// Uninstall launches an app's official uninstaller.
func (inv *Inventory) Uninstall(id int64) error {
	a, err := inv.Get(id)
	if err != nil {
		return err
	}
	if a.Source == "Microsoft Store" {
		return winx.OpenSettingsPage("ms-settings:appsfeatures")
	}
	if a.Source == "Applications" { // Mac: you move the app to the Trash yourself
		return winx.RevealInExplorer(a.InstallLocation)
	}
	if a.UninstallString == "" {
		return fmt.Errorf("%s doesn't register an uninstaller; use Windows Settings > Apps > Installed apps", a.Name)
	}
	return winx.RunCommandLine(a.UninstallString)
}

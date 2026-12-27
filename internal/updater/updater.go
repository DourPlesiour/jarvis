// Package updater applies a Jarvis update package to an existing installation
// without reinstalling and without touching user data.
//
// Sequence (each step is recorded in a journal, so an interrupted update is
// rolled back cleanly the next time the updater runs):
//
//  1. find the installation and read its version
//  2. check compatibility (minimum version, no downgrade, 64-bit Windows)
//  3. close Jarvis gracefully (never forcibly without asking)
//  4. back up the program files being replaced and the database
//  5. unpack the new files next to the old ones and verify SHA-256
//  6. swap files using renames (the running updater never overwrites a file in use)
//  7. run the new Jarvis.exe --update-check: it backs up the database, applies
//     migrations, checks integrity and reports its version and schema
//  8. on any failure: put the old files and the database copy back
//  9. tidy up, update the version shown in Apps & Features, start Jarvis
package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Manifest describes an update package (manifest.json inside the payload).
type Manifest struct {
	App            string      `json:"app"`
	Version        string      `json:"version"`
	MinFromVersion string      `json:"minFromVersion"`
	Schema         int         `json:"schema"`
	BuiltAt        string      `json:"builtAt"`
	AppID          string      `json:"appId"`
	Files          []FileEntry `json:"files"`
	Notes          []string    `json:"notes"`
}

// FileEntry is one program file (path relative to the install folder).
type FileEntry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Exec   bool   `json:"exec,omitempty"`
}

// Install is a detected Jarvis installation.
type Install struct {
	Dir          string `json:"dir"`
	Version      string `json:"version"`
	Scope        string `json:"scope"` // user | machine | portable
	UninstallKey string `json:"uninstallKey"`
}

// Platform hides OS specifics (Windows registry, windows, elevation).
type Platform interface {
	FindInstalls() []Install
	IsRunning() bool
	RequestClose() error // ask a running Jarvis to exit normally
	CanWrite(dir string) bool
	SetDisplayVersion(in Install, version string) error
	Launch(exe string) error
}

// UI receives progress and asks questions.
type UI interface {
	Step(msg string)
	Info(msg string)
	Confirm(title, msg string) bool
	RetryCancel(title, msg string) bool
}

// Options controls an update run.
type Options struct {
	Payload   []byte // zip with manifest.json + files
	TargetDir string // explicit install folder (optional)
	DataDir   string // %LOCALAPPDATA%\Jarvis
	Assume    bool   // don't ask (silent / already confirmed)
	NoLaunch  bool
	Repair    bool // reinstall files even when the same version is installed
	Platform  Platform
	UI        UI
	// CheckTimeout bounds the post-update validation run.
	CheckTimeout time.Duration
}

// Result is what happened.
type Result struct {
	From, To     string
	Dir          string
	BackupDir    string
	RolledBack   bool
	AlreadyDone  bool
	Check        *CheckResult
	LaunchedExe  string
	Recovered    bool
	RecoveredMsg string
}

// CheckResult is printed by "Jarvis.exe --update-check".
type CheckResult struct {
	App            string `json:"app"`
	Version        string `json:"version"`
	Schema         int    `json:"schema"`
	ExpectedSchema int    `json:"expectedSchema"`
	Integrity      string `json:"integrity"`
	DataDir        string `json:"dataDir"`
	PreUpgrade     string `json:"preUpgradeBackup"`
	OK             bool   `json:"ok"`
	Error          string `json:"error"`
}

// ErrCancelled means the user chose not to continue.
var ErrCancelled = errors.New("update cancelled")

// ---------------------------------------------------------------- versions

// CompareVersions compares dotted versions ("1.10.0" > "1.9.2").
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(strings.TrimFunc(pa[i], func(r rune) bool { return r < '0' || r > '9' }))
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(strings.TrimFunc(pb[i], func(r rune) bool { return r < '0' || r > '9' }))
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// ---------------------------------------------------------------- payload

// ReadPayload opens the package and checks the manifest.
func ReadPayload(b []byte) (*Manifest, *zip.Reader, error) {
	if len(b) == 0 {
		return nil, nil, errors.New("this updater doesn't contain an update package (build it with build-update)")
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, nil, fmt.Errorf("the update package is damaged: %w", err)
	}
	var m Manifest
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, nil, err
			}
			err = json.NewDecoder(rc).Decode(&m)
			rc.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("the update manifest is damaged: %w", err)
			}
		}
	}
	if m.App != "Jarvis" || m.Version == "" || len(m.Files) == 0 {
		return nil, nil, errors.New("this isn't a Jarvis update package")
	}
	for _, e := range m.Files {
		if e.Name == "" || strings.Contains(e.Name, "..") || filepath.IsAbs(e.Name) {
			return nil, nil, fmt.Errorf("unsafe file name in the package: %q", e.Name)
		}
	}
	return &m, zr, nil
}

func zipFile(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == "files/"+name {
			return f
		}
	}
	return nil
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	fi, _ := in.Stat()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, fi.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ---------------------------------------------------------------- journal

// Journal records progress so an interrupted update can be undone.
type Journal struct {
	State     string   `json:"state"` // started | backed-up | staged | swapping | swapped | checked | done | rolled-back
	From      string   `json:"from"`
	To        string   `json:"to"`
	Dir       string   `json:"dir"`
	BackupDir string   `json:"backupDir"`
	Staging   string   `json:"staging"`
	Swapped   []string `json:"swapped"` // files already replaced (relative)
	Added     []string `json:"added"`   // files that didn't exist before
	DBCopied  bool     `json:"dbCopied"`
	Started   string   `json:"started"`
	Updated   string   `json:"updated"`
}

func journalPath(dataDir string) string {
	return filepath.Join(dataDir, "Updates", "update-journal.json")
}

func writeJournal(dataDir string, j *Journal) error {
	j.Updated = time.Now().Format(time.RFC3339)
	b, _ := json.MarshalIndent(j, "", "  ")
	p := journalPath(dataDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func readJournal(dataDir string) *Journal {
	b, err := os.ReadFile(journalPath(dataDir))
	if err != nil {
		return nil
	}
	var j Journal
	if json.Unmarshal(b, &j) != nil {
		return nil
	}
	return &j
}

var dbFiles = []string{"jarvis.db", "jarvis.db-wal", "jarvis.db-shm"}

// rollback restores the previous program files (and database, if copied).
func rollback(j *Journal, dataDir string, ui UI, restoreDB bool) error {
	var errs []string
	for _, rel := range j.Swapped {
		bak := filepath.Join(j.BackupDir, "program", rel)
		dst := filepath.Join(j.Dir, rel)
		if _, err := os.Stat(bak); err != nil {
			continue
		}
		// move the new file aside first (it may not be deletable if in use)
		os.Rename(dst, dst+".failed-update")
		if err := copyFile(bak, dst); err != nil {
			errs = append(errs, rel+": "+err.Error())
			os.Rename(dst+".failed-update", dst)
			continue
		}
		os.Remove(dst + ".failed-update")
	}
	for _, rel := range j.Added {
		os.Remove(filepath.Join(j.Dir, rel))
	}
	if restoreDB && j.DBCopied {
		for _, n := range dbFiles {
			src := filepath.Join(j.BackupDir, "data", n)
			dst := filepath.Join(dataDir, n)
			if _, err := os.Stat(src); err == nil {
				if err := copyFile(src, dst); err != nil {
					errs = append(errs, n+": "+err.Error())
				}
			} else {
				os.Remove(dst) // didn't exist before the update
			}
		}
	}
	if j.Staging != "" {
		os.RemoveAll(j.Staging)
	}
	if len(errs) > 0 {
		return fmt.Errorf("some files couldn't be restored: %s (the copies are in %s)", strings.Join(errs, "; "), j.BackupDir)
	}
	j.State = "rolled-back"
	writeJournal(dataDir, j)
	if ui != nil {
		ui.Info("The previous version was restored.")
	}
	return nil
}

// Recover finishes or undoes an update that was interrupted (power cut,
// crash). It is safe to call at any time; it does nothing when the last
// update completed.
func Recover(dataDir string, ui UI) (bool, string, error) {
	j := readJournal(dataDir)
	if j == nil || j.State == "done" || j.State == "rolled-back" {
		return false, "", nil
	}
	switch j.State {
	case "checked":
		// the new version was installed and validated; only tidying was left
		j.State = "done"
		writeJournal(dataDir, j)
		return true, "The update to " + j.To + " had finished its checks; it is now marked complete.", nil
	case "started", "backed-up", "staged":
		// nothing was replaced yet
		if j.Staging != "" {
			os.RemoveAll(j.Staging)
		}
		j.State = "rolled-back"
		writeJournal(dataDir, j)
		return true, "An earlier update to " + j.To + " was interrupted before any file changed. Nothing needed repairing.", nil
	default:
		if ui != nil {
			ui.Step("Repairing an interrupted update (restoring " + j.From + ")…")
		}
		err := rollback(j, dataDir, ui, true)
		return true, "An earlier update to " + j.To + " was interrupted. Jarvis " + j.From + " and its data were restored.", err
	}
}

// ---------------------------------------------------------------- main flow

// Run performs the update.
func Run(ctx context.Context, o Options) (*Result, error) {
	ui, pf := o.UI, o.Platform
	if o.CheckTimeout == 0 {
		o.CheckTimeout = 3 * time.Minute
	}
	m, zr, err := ReadPayload(o.Payload)
	if err != nil {
		return nil, err
	}
	res := &Result{To: m.Version}
	if rec, msg, err := Recover(o.DataDir, ui); rec {
		res.Recovered, res.RecoveredMsg = true, msg
		if err != nil {
			return res, err
		}
		ui.Info(msg)
	}

	// 1. find the installation
	ui.Step("Looking for your Jarvis installation…")
	in, err := pickInstall(o, pf, m)
	if err != nil {
		return res, err
	}
	res.Dir, res.From = in.Dir, in.Version
	exe := filepath.Join(in.Dir, "Jarvis.exe")
	ui.Info(fmt.Sprintf("Found Jarvis %s in %s", orUnknown(in.Version), in.Dir))

	// 2. compatibility
	if in.Version != "" {
		switch c := CompareVersions(in.Version, m.Version); {
		case c > 0:
			return res, fmt.Errorf("the installed Jarvis (%s) is newer than this update (%s). Nothing was changed", in.Version, m.Version)
		case c == 0 && !o.Repair:
			res.AlreadyDone = true
			ui.Info("Jarvis " + m.Version + " is already installed. Nothing to do. (Run the updater with --repair to reinstall the program files.)")
			return res, nil
		}
		if m.MinFromVersion != "" && CompareVersions(in.Version, m.MinFromVersion) < 0 {
			return res, fmt.Errorf("this update needs Jarvis %s or newer, but %s is installed. Remove the old one in Windows Settings first; your data stays", m.MinFromVersion, in.Version)
		}
	}
	if !pf.CanWrite(in.Dir) {
		return res, errNeedsElevation
	}
	if !o.Assume && !ui.Confirm("Update Jarvis", fmt.Sprintf("Update Jarvis %s to %s?\n\nJarvis will be closed for a moment. Your settings, history, finance records and backups are kept, and a copy of everything replaced is saved first so the update can be undone if anything goes wrong.", orUnknown(in.Version), m.Version)) {
		return res, ErrCancelled
	}

	// 3. close Jarvis
	if pf.IsRunning() {
		ui.Step("Closing Jarvis…")
		for {
			pf.RequestClose()
			if waitClosed(pf, 25*time.Second) {
				break
			}
			if o.Assume || !ui.RetryCancel("Jarvis is still open", "Please close Jarvis (right-click its tray icon › Exit) and click Retry.") {
				return res, errors.New("Jarvis is still running, so the update was not applied. Nothing was changed")
			}
		}
		time.Sleep(700 * time.Millisecond) // let the database close its files
	}

	// 4. back up
	ts := time.Now().Format("20060102-150405")
	j := &Journal{State: "started", From: in.Version, To: m.Version, Dir: in.Dir, Started: time.Now().Format(time.RFC3339),
		BackupDir: filepath.Join(o.DataDir, "Updates", "backup-"+safe(orUnknown(in.Version))+"-to-"+safe(m.Version)+"-"+ts)}
	res.BackupDir = j.BackupDir
	if err := writeJournal(o.DataDir, j); err != nil {
		return res, fmt.Errorf("can't write to %s: %w", o.DataDir, err)
	}
	ui.Step("Saving a copy of the current program files and database…")
	for _, e := range m.Files {
		src := filepath.Join(in.Dir, filepath.FromSlash(e.Name))
		if _, err := os.Stat(src); err == nil {
			if err := copyFile(src, filepath.Join(j.BackupDir, "program", filepath.FromSlash(e.Name))); err != nil {
				return res, abort(j, o.DataDir, fmt.Errorf("couldn't back up %s: %w", e.Name, err))
			}
		}
	}
	for _, n := range dbFiles {
		src := filepath.Join(o.DataDir, n)
		if _, err := os.Stat(src); err == nil {
			if err := copyFile(src, filepath.Join(j.BackupDir, "data", n)); err != nil {
				return res, abort(j, o.DataDir, fmt.Errorf("couldn't back up the database: %w", err))
			}
			j.DBCopied = true
		}
	}
	j.State = "backed-up"
	writeJournal(o.DataDir, j)

	// 5. stage + verify
	ui.Step("Unpacking and verifying the new files…")
	j.Staging = filepath.Join(in.Dir, ".jarvis-update-"+ts)
	for _, e := range m.Files {
		f := zipFile(zr, e.Name)
		if f == nil {
			return res, abort(j, o.DataDir, fmt.Errorf("%s is missing from the update package", e.Name))
		}
		dst := filepath.Join(j.Staging, filepath.FromSlash(e.Name))
		if err := extract(f, dst, e.Exec); err != nil {
			return res, abort(j, o.DataDir, fmt.Errorf("couldn't unpack %s: %w", e.Name, err))
		}
		if h, err := hashFile(dst); err != nil || h != e.SHA256 {
			return res, abort(j, o.DataDir, fmt.Errorf("%s failed its SHA-256 check — the update package is damaged", e.Name))
		}
	}
	j.State = "staged"
	writeJournal(o.DataDir, j)

	// 6. swap
	ui.Step("Installing the new version…")
	j.State = "swapping"
	writeJournal(o.DataDir, j)
	for _, e := range m.Files {
		rel := filepath.FromSlash(e.Name)
		dst := filepath.Join(in.Dir, rel)
		existed := fileExists(dst)
		if existed {
			old := dst + ".old-" + ts
			if err := os.Rename(dst, old); err != nil {
				return res, fail(j, o.DataDir, ui, false, fmt.Errorf("couldn't replace %s (is it open?): %w", e.Name, err))
			}
			j.Swapped = append(j.Swapped, rel)
		} else {
			j.Added = append(j.Added, rel)
		}
		writeJournal(o.DataDir, j)
		os.MkdirAll(filepath.Dir(dst), 0o755)
		if err := os.Rename(filepath.Join(j.Staging, rel), dst); err != nil {
			return res, fail(j, o.DataDir, ui, false, fmt.Errorf("couldn't install %s: %w", e.Name, err))
		}
	}
	j.State = "swapped"
	writeJournal(o.DataDir, j)

	// 7. migrate + validate with the new executable
	ui.Step("Upgrading your data and checking the new version…")
	chk, err := RunCheck(ctx, exe, o.DataDir, o.CheckTimeout)
	res.Check = chk
	if err == nil {
		switch {
		case chk.Version != m.Version:
			err = fmt.Errorf("the new program reports version %q instead of %s", chk.Version, m.Version)
		case m.Schema > 0 && chk.Schema != m.Schema:
			err = fmt.Errorf("the database is at version %d, expected %d", chk.Schema, m.Schema)
		case chk.Integrity != "ok":
			err = fmt.Errorf("the database integrity check reported: %s", chk.Integrity)
		}
	}
	if err != nil {
		return res, fail(j, o.DataDir, ui, true, fmt.Errorf("the new version didn't pass its checks: %w", err))
	}
	j.State = "checked"
	writeJournal(o.DataDir, j)

	// 8. finish
	ui.Step("Finishing…")
	for _, rel := range j.Swapped {
		os.Remove(filepath.Join(in.Dir, rel) + ".old-" + ts) // best effort
	}
	os.RemoveAll(j.Staging)
	if err := pf.SetDisplayVersion(in, m.Version); err != nil {
		ui.Info("Note: couldn't update the version shown in Apps & Features (" + err.Error() + ").")
	}
	writeLastUpdate(o.DataDir, in.Version, m.Version, j.BackupDir)
	j.State = "done"
	writeJournal(o.DataDir, j)
	pruneBackups(filepath.Join(o.DataDir, "Updates"), 3)
	if !o.NoLaunch {
		if err := pf.Launch(exe); err == nil {
			res.LaunchedExe = exe
		}
	}
	return res, nil
}

var errNeedsElevation = errors.New("needs-elevation")

// NeedsElevation reports whether Run stopped because the install folder needs administrator rights.
func NeedsElevation(err error) bool { return errors.Is(err, errNeedsElevation) }

func orUnknown(v string) string {
	if v == "" {
		return "(unknown version)"
	}
	return v
}

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '.' || r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return '_'
	}, s)
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func waitClosed(pf Platform, d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if !pf.IsRunning() {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return !pf.IsRunning()
}

func extract(f *zip.File, dst string, execBit bool) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if execBit {
		mode = 0o755
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(rc, 1<<30)); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// abort is used before any program file changed.
func abort(j *Journal, dataDir string, err error) error {
	if j.Staging != "" {
		os.RemoveAll(j.Staging)
	}
	j.State = "rolled-back"
	writeJournal(dataDir, j)
	return fmt.Errorf("%w. Nothing was changed", err)
}

// fail rolls back after files were swapped.
func fail(j *Journal, dataDir string, ui UI, restoreDB bool, cause error) error {
	ui.Step("Something went wrong — restoring the previous version…")
	if err := rollback(j, dataDir, ui, restoreDB || j.State == "swapped"); err != nil {
		return fmt.Errorf("%v. Restoring also failed: %v", cause, err)
	}
	return fmt.Errorf("%w. Jarvis %s was restored and your data is unchanged", cause, orUnknown(j.From))
}

func pickInstall(o Options, pf Platform, m *Manifest) (Install, error) {
	if o.TargetDir != "" {
		in := Install{Dir: o.TargetDir, Scope: "portable"}
		for _, x := range pf.FindInstalls() {
			if strings.EqualFold(filepath.Clean(x.Dir), filepath.Clean(o.TargetDir)) {
				in = x
			}
		}
		if !fileExists(filepath.Join(in.Dir, "Jarvis.exe")) {
			return in, fmt.Errorf("Jarvis.exe wasn't found in %s", in.Dir)
		}
		if v := ExeVersion(filepath.Join(in.Dir, "Jarvis.exe")); v != "" {
			in.Version = v // the program itself is the most reliable source
		}
		return in, nil
	}
	if in, ok := Find(pf); ok {
		return in, nil
	}
	return Install{}, errors.New("Jarvis doesn't seem to be installed on this PC. Run the setup program without --yes to install it, or add --target \"C:\\path\\to\\Jarvis\"")
}

// Find returns the installed copy of Jarvis that an update should replace.
func Find(pf Platform) (Install, bool) {
	var found []Install
	for _, x := range pf.FindInstalls() {
		if fileExists(filepath.Join(x.Dir, "Jarvis.exe")) {
			if v := ExeVersion(filepath.Join(x.Dir, "Jarvis.exe")); v != "" {
				x.Version = v // the program itself is the most reliable source
			}
			found = append(found, x)
		}
	}
	if len(found) == 0 {
		return Install{}, false
	}
	// prefer the per-user install (the default), then the newest
	sort.SliceStable(found, func(a, b int) bool {
		if found[a].Scope != found[b].Scope {
			return found[a].Scope == "user"
		}
		return CompareVersions(found[a].Version, found[b].Version) > 0
	})
	return found[0], true
}

// ExeVersion asks an installed Jarvis.exe for its version ("Jarvis 1.0.0").
func ExeVersion(exe string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	f := strings.Fields(strings.TrimSpace(string(out)))
	if len(f) >= 2 && f[0] == "Jarvis" {
		return f[1]
	}
	return ""
}

// RunCheck runs the new executable's self-check (migrations + integrity).
func RunCheck(ctx context.Context, exe, dataDir string, timeout time.Duration) (*CheckResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--update-check", "--data", dataDir)
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	var c CheckResult
	out := stdout.Bytes()
	if i := bytes.IndexByte(out, '{'); i >= 0 {
		out = out[i:]
	}
	if err := json.Unmarshal(out, &c); err != nil {
		msg := strings.TrimSpace(stderr.String() + " " + stdout.String())
		if runErr != nil {
			return nil, fmt.Errorf("the new Jarvis.exe didn't start (%v) %s", runErr, msg)
		}
		return nil, fmt.Errorf("unexpected answer from the new Jarvis.exe: %s", msg)
	}
	if !c.OK {
		return &c, errors.New(c.Error)
	}
	return &c, nil
}

// LastUpdate is read by Jarvis once to tell you it was updated.
type LastUpdate struct {
	From      string `json:"from"`
	To        string `json:"to"`
	At        string `json:"at"`
	BackupDir string `json:"backupDir"`
	Shown     bool   `json:"shown"`
}

func writeLastUpdate(dataDir, from, to, backup string) {
	b, _ := json.MarshalIndent(LastUpdate{From: from, To: to, At: time.Now().Format(time.RFC3339), BackupDir: backup}, "", "  ")
	os.WriteFile(filepath.Join(dataDir, "Updates", "last-update.json"), b, 0o644)
}

// pruneBackups keeps the newest `keep` update backups.
func pruneBackups(dir string, keep int) {
	m, _ := filepath.Glob(filepath.Join(dir, "backup-*"))
	sort.Strings(m)
	type item struct {
		p string
		t time.Time
	}
	var list []item
	for _, p := range m {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			list = append(list, item{p, fi.ModTime()})
		}
	}
	sort.Slice(list, func(a, b int) bool { return list[a].t.After(list[b].t) })
	for i, it := range list {
		if i >= keep {
			os.RemoveAll(it.p)
		}
	}
}

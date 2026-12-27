//go:build !windows

package updater

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testUI struct{ log []string }

func (u *testUI) Step(m string)                { u.log = append(u.log, "STEP "+m) }
func (u *testUI) Info(m string)                { u.log = append(u.log, m) }
func (u *testUI) Confirm(t, m string) bool     { return true }
func (u *testUI) RetryCancel(t, m string) bool { return false }

// fakeExe writes a stand-in Jarvis.exe (shell script) that reports a version
// and answers --update-check. checkOK=false simulates a broken new version
// that damages the database during its check.
func fakeExe(t *testing.T, path, version string, checkOK bool) {
	t.Helper()
	check := `echo "MIGRATED" >> "$3/jarvis.db"; echo '{"app":"Jarvis","version":"` + version + `","schema":2,"expectedSchema":2,"integrity":"ok","ok":true}'`
	if !checkOK {
		check = `echo "CORRUPTED" >> "$3/jarvis.db"; echo '{"app":"Jarvis","version":"` + version + `","ok":false,"error":"integrity check failed"}'; exit 2`
	}
	script := "#!/bin/sh\ncase \"$1\" in\n --version) echo \"Jarvis " + version + "\";;\n --update-check) " + check + ";;\nesac\n"
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	install, data, build string
	pf                   *DevPlatform
	ui                   *testUI
}

func setup(t *testing.T, installed string) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{install: filepath.Join(root, "Programs", "Jarvis"), data: filepath.Join(root, "LocalAppData", "Jarvis"), build: filepath.Join(root, "build"), ui: &testUI{}}
	fakeExe(t, filepath.Join(f.install, "Jarvis.exe"), installed, true)
	os.MkdirAll(filepath.Join(f.install, "docs"), 0o755)
	os.WriteFile(filepath.Join(f.install, "docs", "USER_GUIDE.md"), []byte("old guide"), 0o644)
	os.WriteFile(filepath.Join(f.install, "unins000.exe"), []byte("uninstaller"), 0o644)
	os.MkdirAll(f.data, 0o755)
	os.WriteFile(filepath.Join(f.data, "jarvis.db"), []byte("ORIGINAL-DATA\n"), 0o644)
	f.pf = &DevPlatform{DataDir: f.data, Installs: []Install{{Dir: f.install, Scope: "user"}}}
	return f
}

func (f *fixture) payload(t *testing.T, version string, checkOK bool, mutate func(*Manifest)) []byte {
	t.Helper()
	exe := filepath.Join(f.build, version, "Jarvis.exe")
	fakeExe(t, exe, version, checkOK)
	guide := filepath.Join(f.build, version, "USER_GUIDE.md")
	os.WriteFile(guide, []byte("new guide "+version), 0o644)
	notes := filepath.Join(f.build, version, "FINANCE.md")
	os.WriteFile(notes, []byte("finance docs"), 0o644)
	m := Manifest{App: "Jarvis", Version: version, MinFromVersion: "1.0.0", Schema: 2}
	if mutate != nil {
		mutate(&m)
	}
	b, err := BuildPackage(m, []PackFile{{Name: "Jarvis.exe", Path: exe, Exec: true}, {Name: "docs/USER_GUIDE.md", Path: guide}, {Name: "docs/FINANCE.md", Path: notes}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *fixture) run(t *testing.T, payload []byte) (*Result, error) {
	return Run(context.Background(), Options{Payload: payload, DataDir: f.data, Assume: true, Platform: f.pf, UI: f.ui})
}

func read(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func TestSuccessfulUpdatePreservesDataAndCanRunAgain(t *testing.T) {
	f := setup(t, "1.0.0")
	os.WriteFile(f.pf.runningMarker(), []byte("running"), 0o644) // Jarvis is open
	res, err := f.run(t, f.payload(t, "1.1.0", true, nil))
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(f.ui.log, "\n"))
	}
	if res.From != "1.0.0" || res.To != "1.1.0" || f.pf.Closes == 0 {
		t.Fatalf("result %+v closes=%d", res, f.pf.Closes)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "1.1.0" {
		t.Fatalf("installed version %q", v)
	}
	if read(t, filepath.Join(f.install, "docs", "USER_GUIDE.md")) != "new guide 1.1.0" || read(t, filepath.Join(f.install, "docs", "FINANCE.md")) != "finance docs" {
		t.Fatal("docs not updated")
	}
	if read(t, filepath.Join(f.install, "unins000.exe")) != "uninstaller" {
		t.Fatal("files outside the package must be left alone")
	}
	if db := read(t, filepath.Join(f.data, "jarvis.db")); !strings.HasPrefix(db, "ORIGINAL-DATA") || !strings.Contains(db, "MIGRATED") {
		t.Fatalf("data not kept/migrated: %q", db)
	}
	if read(t, filepath.Join(res.BackupDir, "program", "Jarvis.exe")) == "" || read(t, filepath.Join(res.BackupDir, "data", "jarvis.db")) != "ORIGINAL-DATA\n" {
		t.Fatal("backup of old version/data missing")
	}
	leftovers, _ := filepath.Glob(filepath.Join(f.install, "*.old-*"))
	staging, _ := filepath.Glob(filepath.Join(f.install, ".jarvis-update-*"))
	if len(leftovers)+len(staging) != 0 {
		t.Fatalf("leftovers: %v %v", leftovers, staging)
	}
	if j := readJournal(f.data); j == nil || j.State != "done" {
		t.Fatalf("journal %+v", j)
	}
	var lu LastUpdate
	json.Unmarshal([]byte(read(t, filepath.Join(f.data, "Updates", "last-update.json"))), &lu)
	if lu.From != "1.0.0" || lu.To != "1.1.0" || lu.Shown {
		t.Fatalf("last-update %+v", lu)
	}
	if len(f.pf.Launched) != 1 {
		t.Fatal("Jarvis wasn't started afterwards")
	}
	// idempotent: running the same update again changes nothing
	res2, err := f.run(t, f.payload(t, "1.1.0", true, nil))
	if err != nil || !res2.AlreadyDone {
		t.Fatalf("second run: %+v %v", res2, err)
	}
}

func TestFailedValidationRollsBackFilesAndDatabase(t *testing.T) {
	f := setup(t, "1.0.0")
	_, err := f.run(t, f.payload(t, "1.1.0", false, nil))
	if err == nil || !strings.Contains(err.Error(), "restored") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "1.0.0" {
		t.Fatalf("old version not restored: %q", v)
	}
	if db := read(t, filepath.Join(f.data, "jarvis.db")); db != "ORIGINAL-DATA\n" {
		t.Fatalf("database not restored: %q", db)
	}
	if read(t, filepath.Join(f.install, "docs", "USER_GUIDE.md")) != "old guide" {
		t.Fatal("docs not restored")
	}
	if _, err := os.Stat(filepath.Join(f.install, "docs", "FINANCE.md")); !os.IsNotExist(err) {
		t.Fatal("files added by the failed update must be removed")
	}
	if j := readJournal(f.data); j.State != "rolled-back" {
		t.Fatalf("journal %s", j.State)
	}
	if len(f.pf.Launched) != 0 {
		t.Fatal("must not launch after a failed update")
	}
}

func TestCompatibilityChecks(t *testing.T) {
	f := setup(t, "1.2.0")
	if _, err := f.run(t, f.payload(t, "1.1.0", true, nil)); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("downgrade must be refused: %v", err)
	}
	f = setup(t, "0.9.0")
	if _, err := f.run(t, f.payload(t, "1.1.0", true, nil)); err == nil || !strings.Contains(err.Error(), "needs Jarvis 1.0.0 or newer") {
		t.Fatalf("too-old install must be refused: %v", err)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "0.9.0" {
		t.Fatal("refused update changed files")
	}
	f = setup(t, "1.0.0")
	f.pf.Installs = nil
	if _, err := f.run(t, f.payload(t, "1.1.0", true, nil)); err == nil || !strings.Contains(err.Error(), "installed") {
		t.Fatalf("missing install: %v", err)
	}
	// explicit --target works without registry entries
	res, err := Run(context.Background(), Options{Payload: f.payload(t, "1.1.0", true, nil), TargetDir: f.install, DataDir: f.data, Assume: true, NoLaunch: true, Platform: f.pf, UI: f.ui})
	if err != nil || res.To != "1.1.0" {
		t.Fatalf("--target: %v", err)
	}
	if CompareVersions("1.10.0", "1.9.9") != 1 || CompareVersions("1.1", "1.1.0") != 0 || CompareVersions("v1.0.0", "1.0.1") != -1 {
		t.Fatal("version compare")
	}
}

func TestJarvisStillOpenAndDamagedPackageChangeNothing(t *testing.T) {
	f := setup(t, "1.0.0")
	os.WriteFile(f.pf.runningMarker(), []byte("stubborn"), 0o644)
	if testing.Short() {
		t.Skip("waits for the close timeout")
	}
	_, err := f.run(t, f.payload(t, "1.1.0", true, nil))
	if err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("expected refusal while running: %v", err)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "1.0.0" {
		t.Fatal("files changed while Jarvis was running")
	}
	os.Remove(f.pf.runningMarker())
	// damaged package: flip bytes in the stored exe
	p := f.payload(t, "1.1.0", true, func(m *Manifest) {})
	i := strings.Index(string(p), "files/Jarvis.exe")
	for k := i + 60; k < i+70; k++ {
		p[k] ^= 0x55
	}
	_, err = f.run(t, p)
	if err == nil || !strings.Contains(err.Error(), "Nothing was changed") {
		t.Fatalf("damaged package: %v", err)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "1.0.0" {
		t.Fatal("damaged package changed files")
	}
	if _, _, err := ReadPayload(nil); err == nil {
		t.Fatal("empty payload must be refused")
	}
}

func TestInterruptedUpdateIsRepairedOnNextRun(t *testing.T) {
	f := setup(t, "1.0.0")
	// simulate a power cut in the middle of the swap: the backup exists, the
	// exe was already replaced, the database was half-migrated
	payload := f.payload(t, "1.1.0", true, nil)
	bak := filepath.Join(f.data, "Updates", "backup-1.0.0-to-1.1.0-x")
	os.MkdirAll(filepath.Join(bak, "program"), 0o755)
	os.MkdirAll(filepath.Join(bak, "data"), 0o755)
	os.WriteFile(filepath.Join(bak, "program", "Jarvis.exe"), []byte(read(t, filepath.Join(f.install, "Jarvis.exe"))), 0o755)
	os.WriteFile(filepath.Join(bak, "data", "jarvis.db"), []byte("ORIGINAL-DATA\n"), 0o644)
	fakeExe(t, filepath.Join(f.install, "Jarvis.exe"), "1.1.0", true)
	os.WriteFile(filepath.Join(f.data, "jarvis.db"), []byte("HALF-MIGRATED"), 0o644)
	writeJournal(f.data, &Journal{State: "swapping", From: "1.0.0", To: "1.1.0", Dir: f.install, BackupDir: bak, Swapped: []string{"Jarvis.exe"}, DBCopied: true})
	rec, msg, err := Recover(f.data, f.ui)
	if !rec || err != nil || !strings.Contains(msg, "restored") {
		t.Fatalf("recover: %v %v %s", rec, err, msg)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "1.0.0" {
		t.Fatalf("not restored: %s", v)
	}
	if read(t, filepath.Join(f.data, "jarvis.db")) != "ORIGINAL-DATA\n" {
		t.Fatal("database not restored")
	}
	// calling Recover again does nothing; a fresh update then succeeds
	if rec, _, _ := Recover(f.data, f.ui); rec {
		t.Fatal("recover must be idempotent")
	}
	if _, err := f.run(t, payload); err != nil {
		t.Fatal(err)
	}
	if v := ExeVersion(filepath.Join(f.install, "Jarvis.exe")); v != "1.1.0" {
		t.Fatal("update after recovery failed")
	}
}

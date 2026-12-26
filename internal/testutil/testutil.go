// Package testutil builds a fake Windows-like folder layout in a temp dir.
package testutil

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/fsops"
	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Env is a test environment.
type Env struct {
	Root, Home, Downloads, Documents, Videos, Windows, Programs, Quarantine, Other string
	DB                                                                             *store.DB
	Guard                                                                          *safety.Guard
	Exec                                                                           *fsops.Executor
}

// New creates the environment.
func New(t *testing.T) *Env {
	t.Helper()
	r := t.TempDir()
	e := &Env{Root: r, Home: filepath.Join(r, "Users", "me")}
	e.Downloads = filepath.Join(e.Home, "Downloads")
	e.Documents = filepath.Join(e.Home, "Documents")
	e.Videos = filepath.Join(e.Home, "Videos")
	e.Windows = filepath.Join(r, "Windows")
	e.Programs = filepath.Join(r, "Program Files")
	e.Quarantine = filepath.Join(e.Home, "AppData", "Local", "Jarvis", "Quarantine")
	e.Other = filepath.Join(r, "OtherDrive")
	for _, d := range []string{e.Downloads, e.Documents, e.Videos, e.Windows, e.Programs, e.Other} {
		os.MkdirAll(d, 0o755)
	}
	db, err := store.Open(filepath.Join(r, "jarvis-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e.DB = db
	env := safety.Env{
		Sys: winx.SystemDirs{SystemRoot: e.Windows, ProgramFiles: e.Programs, UserProfile: e.Home, UsersRoot: filepath.Dir(e.Home),
			AppData: filepath.Join(e.Home, "AppData", "Roaming"), LocalAppData: filepath.Join(e.Home, "AppData", "Local")},
		Known:          config.Known{Home: e.Home, Downloads: e.Downloads, Documents: e.Documents, Videos: e.Videos},
		QuarantineDirs: []string{e.Quarantine},
	}
	e.Guard = safety.NewGuard(env, func() bool { return true })
	e.Exec = &fsops.Executor{DB: db, Guard: e.Guard}
	return e
}

// Write creates a file with content and an optional age.
func Write(t *testing.T, p, content string, age time.Duration) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if age > 0 {
		ts := time.Now().Add(-age)
		os.Chtimes(p, ts, ts)
	}
}

// Read returns file content or fails.
func Read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

// Exists reports whether p exists.
func Exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

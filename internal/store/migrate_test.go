package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ncruces/go-sqlite3/driver"
)

// makeV1 builds a database exactly as Jarvis 1.0.0 left it (schema version 1, with data).
func makeV1(t *testing.T, path string) {
	t.Helper()
	db, err := driver.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`,
		migrations[0],
		`INSERT INTO schema_migrations(version, applied_at) VALUES(1,'2026-11-15T00:00:00.000Z')`,
		`INSERT INTO settings(key,value,updated_at) VALUES('app.settings','{"theme":"dark"}','x')`,
		`INSERT INTO launcher_items(kind,name,target,created_at) VALUES('app','Premiere Pro','C:\\Adobe\\Premiere.exe','x')`,
		`INSERT INTO operations(kind,title,status,created_at) VALUES('organize','Organised Downloads','completed','x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpgradeFromV1KeepsDataAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jarvis.db")
	makeV1(t, path)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v := db.SchemaVersion(); v != LatestSchema() || v < 2 {
		t.Fatalf("schema %d, want %d", v, LatestSchema())
	}
	var name, theme string
	db.QueryRow(`SELECT name FROM launcher_items`).Scan(&name)
	db.QueryRow(`SELECT value FROM settings WHERE key='app.settings'`).Scan(&theme)
	if name != "Premiere Pro" || theme != `{"theme":"dark"}` {
		t.Fatalf("existing data changed: %q %q", name, theme)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM fin_accounts`).Scan(&n)
	backups, _ := filepath.Glob(filepath.Join(dir, PreMigrationBackups, "pre-upgrade-v1-to-v*.db"))
	if len(backups) != 1 {
		t.Fatalf("expected one pre-upgrade copy, found %v", backups)
	}
	// the copy is a working v1 database with the old data
	old, err := sql.Open("sqlite3", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var v int
	old.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v)
	old.QueryRow(`SELECT name FROM launcher_items`).Scan(&name)
	if v != 1 || name != "Premiere Pro" {
		t.Fatalf("pre-upgrade copy: v%d %q", v, name)
	}
	// opening again is a no-op (idempotent) and makes no extra copies
	db.Close()
	db2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	db2.Close()
	backups, _ = filepath.Glob(filepath.Join(dir, PreMigrationBackups, "*.db"))
	if len(backups) != 1 {
		t.Fatalf("re-open made more copies: %v", backups)
	}
}

func TestFailedMigrationLeavesDatabaseUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jarvis.db")
	makeV1(t, path)
	saved := migrations
	defer func() { migrations = saved }()
	migrations = append(append([]string{}, saved[0]), `CREATE TABLE ok_part (x INTEGER); THIS IS NOT SQL;`)
	_, err := Open(path)
	if err == nil {
		t.Fatal("expected failure")
	}
	if !isMigrationErr(err) {
		t.Fatalf("error should be ErrMigration: %v", err)
	}
	db, err := driver.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v, n int
	db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v)
	db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='ok_part'`).Scan(&n)
	if v != 1 || n != 0 {
		t.Fatalf("half-applied migration: v%d table=%d", v, n)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func isMigrationErr(err error) bool { return errors.Is(err, ErrMigration) }

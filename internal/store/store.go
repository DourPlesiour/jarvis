// Package store owns Jarvis's local SQLite database: opening, migrations,
// integrity checks, settings and the write-ahead operation journal that every
// file-changing feature uses for history and undo.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

// TimeFormat is used for every timestamp stored in the database (UTC, sortable).
const TimeFormat = "2006-01-02T15:04:05.000Z"

// Now returns the current UTC time formatted for storage.
func Now() string { return time.Now().UTC().Format(TimeFormat) }

// FormatTime formats t for storage.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeFormat) }

// ParseTime parses a stored timestamp. Invalid input returns the zero time.
func ParseTime(s string) time.Time {
	t, err := time.Parse(TimeFormat, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// DB wraps the SQL handle. A single connection is used: SQLite allows one
// writer at a time and Jarvis's queries are short, so this avoids lock errors.
type DB struct {
	*sql.DB
	Path string
	mu   sync.Mutex // serialises multi-statement transactions
}

// Open opens (creating if needed) the database at path and applies migrations.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	sqldb, err := driver.Open(path, func(c *sqlite3.Conn) error {
		return c.Exec(`PRAGMA busy_timeout=8000; PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA synchronous=NORMAL;`)
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqldb.SetMaxOpenConns(1)
	sqldb.SetConnMaxIdleTime(0)
	db := &DB{DB: sqldb, Path: path}
	if err := db.Ping(); err != nil {
		sqldb.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.migrate(); err != nil {
		sqldb.Close()
		return nil, err
	}
	return db, nil
}

// Tx runs fn inside a transaction.
func (db *DB) Tx(fn func(tx *sql.Tx) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// IntegrityCheck runs SQLite's integrity check and returns "ok" or the problems found.
func (db *DB) IntegrityCheck() (string, error) {
	rows, err := db.Query(`PRAGMA integrity_check`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var msgs []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return "", err
		}
		msgs = append(msgs, s)
	}
	return strings.Join(msgs, "; "), rows.Err()
}

// BackupTo writes a consistent copy of the live database to dst using VACUUM INTO.
func (db *DB) BackupTo(dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("backup target already exists: %s", dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	_, err := db.Exec(`VACUUM INTO ?`, dst)
	return err
}

// SchemaVersion returns the highest applied migration.
func (db *DB) SchemaVersion() int {
	var v int
	_ = db.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&v)
	return v
}

// ErrMigration marks a failure to upgrade the database schema. The database
// file itself is fine (each migration runs in a transaction and rolls back),
// so callers must not treat it as damage.
var ErrMigration = errors.New("database upgrade failed")

// LatestSchema is the schema version this build of Jarvis expects.
func LatestSchema() int { return len(migrations) }

// PreMigrationBackups is the folder name (beside the database) where a copy of
// the database is saved before any schema upgrade.
const PreMigrationBackups = "DatabaseBackups"

func (db *DB) migrate() error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	current := db.SchemaVersion()
	if current > 0 && current < len(migrations) {
		// An existing database is about to be upgraded: keep a consistent copy first.
		dst := filepath.Join(filepath.Dir(db.Path), PreMigrationBackups,
			fmt.Sprintf("pre-upgrade-v%d-to-v%d-%s.db", current, len(migrations), time.Now().Format("20060102-150405")))
		if err := db.BackupTo(dst); err != nil {
			return fmt.Errorf("%w: couldn't save a copy of the database before upgrading it (%v)", ErrMigration, err)
		}
	}
	for i, m := range migrations {
		version := i + 1
		if version <= current {
			continue
		}
		err := db.Tx(func(tx *sql.Tx) error {
			if _, err := tx.Exec(m); err != nil {
				return fmt.Errorf("%w: migration %d: %v", ErrMigration, version, err)
			}
			_, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?,?)`, version, Now())
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- settings

// GetSetting decodes the JSON value stored under key into out. It returns
// false when the key is missing.
func (db *DB) GetSetting(key string, out any) (bool, error) {
	var raw string
	err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), out)
}

// SetSetting stores v as JSON under key.
func (db *DB) SetSetting(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings(key,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, string(b), Now())
	return err
}

// ---------------------------------------------------------------- journal

// Operation is a recorded batch of file changes (or another tracked activity).
type Operation struct {
	ID         int64          `json:"id"`
	Kind       string         `json:"kind"`
	Title      string         `json:"title"`
	Status     string         `json:"status"`
	CreatedAt  string         `json:"createdAt"`
	FinishedAt string         `json:"finishedAt"`
	Total      int            `json:"total"`
	Succeeded  int            `json:"succeeded"`
	Failed     int            `json:"failed"`
	Skipped    int            `json:"skipped"`
	Bytes      int64          `json:"bytes"`
	Undoable   bool           `json:"undoable"`
	UndoneAt   string         `json:"undoneAt"`
	UndoOf     int64          `json:"undoOf"`
	Source     string         `json:"source"`
	Details    map[string]any `json:"details"`
}

// Item is a single journaled action within an operation.
type Item struct {
	ID     int64  `json:"id"`
	OpID   int64  `json:"operationId"`
	Seq    int    `json:"seq"`
	Action string `json:"action"`
	Src    string `json:"src"`
	Dst    string `json:"dst"`
	Size   int64  `json:"size"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

// Operation statuses.
const (
	OpRunning         = "running"
	OpCompleted       = "completed"
	OpPartial         = "partial"
	OpFailed          = "failed"
	OpInterrupted     = "interrupted"
	OpUndone          = "undone"
	OpPartiallyUndone = "partially_undone"
)

// Item statuses.
const (
	ItemPlanned     = "planned"
	ItemDone        = "done"
	ItemFailed      = "failed"
	ItemSkipped     = "skipped"
	ItemUndone      = "undone"
	ItemUndoFailed  = "undo_failed"
	ItemUndoSkipped = "undo_skipped"
)

// CreateOperation writes the operation header and all planned items before any
// file is touched, so an interrupted run can always be recovered or undone.
func (db *DB) CreateOperation(op *Operation, items []Item) error {
	if op.Details == nil {
		op.Details = map[string]any{}
	}
	if op.Source == "" {
		op.Source = "manual"
	}
	det, _ := json.Marshal(op.Details)
	op.CreatedAt = Now()
	op.Status = OpRunning
	op.Total = len(items)
	return db.Tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO operations(kind,title,status,created_at,total,undoable,undo_of,source,details)
			VALUES(?,?,?,?,?,?,?,?,?)`, op.Kind, op.Title, op.Status, op.CreatedAt, op.Total, boolInt(op.Undoable), nullInt(op.UndoOf), op.Source, string(det))
		if err != nil {
			return err
		}
		op.ID, _ = res.LastInsertId()
		stmt, err := tx.Prepare(`INSERT INTO operation_items(operation_id,seq,action,src,dst,size,status,updated_at) VALUES(?,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		now := Now()
		for i := range items {
			items[i].OpID = op.ID
			items[i].Seq = i
			if items[i].Status == "" {
				items[i].Status = ItemPlanned
			}
			r, err := stmt.Exec(op.ID, i, items[i].Action, items[i].Src, items[i].Dst, items[i].Size, items[i].Status, now)
			if err != nil {
				return err
			}
			items[i].ID, _ = r.LastInsertId()
		}
		return nil
	})
}

// UpdateItem records the outcome of one journaled action.
func (db *DB) UpdateItem(it *Item) error {
	_, err := db.Exec(`UPDATE operation_items SET status=?, error=?, dst=?, updated_at=? WHERE id=?`, it.Status, it.Error, it.Dst, Now(), it.ID)
	return err
}

// FinishOperation recalculates counters from the items and sets the final status.
func (db *DB) FinishOperation(opID int64, bytes int64) (*Operation, error) {
	var done, failed, skipped, total int
	rows, err := db.Query(`SELECT status, COUNT(*) FROM operation_items WHERE operation_id=? GROUP BY status`, opID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s string
		var n int
		rows.Scan(&s, &n)
		total += n
		switch s {
		case ItemDone:
			done += n
		case ItemFailed:
			failed += n
		case ItemSkipped:
			skipped += n
		}
	}
	rows.Close()
	status := OpCompleted
	switch {
	case failed > 0 && done == 0:
		status = OpFailed
	case failed > 0 || (skipped > 0 && done == 0 && total > 0):
		status = OpPartial
	}
	if total == 0 {
		status = OpCompleted
	}
	_, err = db.Exec(`UPDATE operations SET status=?, finished_at=?, succeeded=?, failed=?, skipped=?, bytes=?, total=? WHERE id=?`,
		status, Now(), done, failed, skipped, bytes, total, opID)
	if err != nil {
		return nil, err
	}
	return db.GetOperation(opID)
}

// SetOperationStatus overrides an operation's status (used by undo).
func (db *DB) SetOperationStatus(opID int64, status string, undone bool) error {
	if undone {
		_, err := db.Exec(`UPDATE operations SET status=?, undone_at=? WHERE id=?`, status, Now(), opID)
		return err
	}
	_, err := db.Exec(`UPDATE operations SET status=? WHERE id=?`, status, opID)
	return err
}

// SetOperationDetails replaces the details JSON for an operation.
func (db *DB) SetOperationDetails(opID int64, details map[string]any) error {
	b, _ := json.Marshal(details)
	_, err := db.Exec(`UPDATE operations SET details=? WHERE id=?`, string(b), opID)
	return err
}

const opCols = `id,kind,title,status,created_at,COALESCE(finished_at,''),total,succeeded,failed,skipped,bytes,undoable,COALESCE(undone_at,''),COALESCE(undo_of,0),source,details`

func scanOp(sc interface{ Scan(...any) error }) (*Operation, error) {
	var op Operation
	var undoable int
	var det string
	if err := sc.Scan(&op.ID, &op.Kind, &op.Title, &op.Status, &op.CreatedAt, &op.FinishedAt, &op.Total, &op.Succeeded,
		&op.Failed, &op.Skipped, &op.Bytes, &undoable, &op.UndoneAt, &op.UndoOf, &op.Source, &det); err != nil {
		return nil, err
	}
	op.Undoable = undoable == 1
	_ = json.Unmarshal([]byte(det), &op.Details)
	if op.Details == nil {
		op.Details = map[string]any{}
	}
	return &op, nil
}

// GetOperation loads one operation header.
func (db *DB) GetOperation(id int64) (*Operation, error) {
	return scanOp(db.QueryRow(`SELECT `+opCols+` FROM operations WHERE id=?`, id))
}

// ListOperations returns recent operations, newest first, optionally filtered by kind.
func (db *DB) ListOperations(kind string, limit int) ([]Operation, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := `SELECT ` + opCols + ` FROM operations`
	args := []any{}
	if kind != "" {
		q += ` WHERE kind=?`
		args = append(args, kind)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Operation{}
	for rows.Next() {
		op, err := scanOp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *op)
	}
	return out, rows.Err()
}

// ListItems returns the journaled items for an operation in execution order.
func (db *DB) ListItems(opID int64) ([]Item, error) {
	rows, err := db.Query(`SELECT id,operation_id,seq,action,src,dst,size,status,error FROM operation_items WHERE operation_id=? ORDER BY seq`, opID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.OpID, &it.Seq, &it.Action, &it.Src, &it.Dst, &it.Size, &it.Status, &it.Error); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// RecoverInterrupted marks operations left "running" by a crash or power loss as
// interrupted. Items that completed stay "done" so they can still be undone.
func (db *DB) RecoverInterrupted() (int, error) {
	res, err := db.Exec(`UPDATE operations SET status=?, finished_at=? WHERE status=?`, OpInterrupted, Now(), OpRunning)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		// planned items never started; mark them skipped so counters are honest
		db.Exec(`UPDATE operation_items SET status=?, error='Not started (operation was interrupted)' WHERE status=? AND operation_id IN (SELECT id FROM operations WHERE status=?)`, ItemSkipped, ItemPlanned, OpInterrupted)
		rows, _ := db.Query(`SELECT id FROM operations WHERE status=?`, OpInterrupted)
		var ids []int64
		for rows != nil && rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
		if rows != nil {
			rows.Close()
		}
		for _, id := range ids {
			var done, failed, skipped int
			db.QueryRow(`SELECT COUNT(CASE WHEN status='done' THEN 1 END), COUNT(CASE WHEN status='failed' THEN 1 END), COUNT(CASE WHEN status='skipped' THEN 1 END) FROM operation_items WHERE operation_id=?`, id).Scan(&done, &failed, &skipped)
			db.Exec(`UPDATE operations SET succeeded=?, failed=?, skipped=? WHERE id=?`, done, failed, skipped, id)
		}
	}
	return int(n), nil
}

// PurgeHistory deletes finished operations older than the retention window.
func (db *DB) PurgeHistory(days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	cutoff := FormatTime(time.Now().AddDate(0, 0, -days))
	res, err := db.Exec(`DELETE FROM operations WHERE created_at < ? AND status <> ?`, cutoff, OpRunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Ctx is a helper for a short background context.
func Ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// BoolInt converts a bool for storage.
func BoolInt(b bool) int { return boolInt(b) }

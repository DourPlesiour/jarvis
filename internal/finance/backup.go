package finance

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/store"
)

// Finance backups are ZIP files holding a finance-only SQLite database, every
// attachment and a SHA-256 manifest. They are written as *.partial and only
// renamed to *.zip after they verify, so an interrupted backup can never be
// mistaken for a good one.

// BackupManifest is stored as manifest.json.
type BackupManifest struct {
	App       string            `json:"app"`
	Kind      string            `json:"kind"` // finance
	Version   string            `json:"version"`
	Schema    int               `json:"schema"`
	CreatedAt string            `json:"createdAt"`
	Computer  string            `json:"computer"`
	Counts    map[string]int    `json:"counts"`
	Files     []BackupFileEntry `json:"files"`
	Note      string            `json:"note"`
}

// BackupFileEntry is one file in the backup.
type BackupFileEntry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// BackupRecord is a row in fin_backups.
type BackupRecord struct {
	ID           int64          `json:"id"`
	CreatedAt    string         `json:"createdAt"`
	Path         string         `json:"path"`
	Size         int64          `json:"size"`
	Auto         bool           `json:"auto"`
	Status       string         `json:"status"`
	VerifiedAt   string         `json:"verifiedAt"`
	VerifyResult string         `json:"verifyResult"`
	Summary      map[string]any `json:"summary"`
	Exists       bool           `json:"exists"`
}

// financeTables are copied by backup and restore (fin_backups is local bookkeeping).
var financeTables = []string{"fin_accounts", "fin_categories", "fin_contacts", "fin_invoices", "fin_invoice_lines", "fin_invoice_revisions", "fin_bills",
	"fin_transfers", "fin_recurring", "fin_recurring_occ", "fin_transactions", "fin_budgets", "fin_rates", "fin_attachments", "fin_audit", "fin_counters"}

// Recycle sends files to the Recycle Bin (set by the app; falls back to delete).
var Recycle func([]string) error

func (s *Service) counts(q interface {
	QueryRow(string, ...any) *sql.Row
}, prefix string) map[string]int {
	out := map[string]int{}
	for _, t := range []string{"fin_accounts", "fin_transactions", "fin_invoices", "fin_contacts", "fin_bills", "fin_recurring", "fin_budgets", "fin_attachments"} {
		var n int
		q.QueryRow(`SELECT COUNT(*) FROM ` + prefix + t).Scan(&n)
		out[strings.TrimPrefix(t, "fin_")] = n
	}
	return out
}

// exportFinanceDB writes a standalone SQLite file containing only finance data.
func (s *Service) exportFinanceDB(dst string) error {
	if err := s.DB.BackupTo(dst); err != nil {
		return err
	}
	db, err := store.Open(dst)
	if err != nil {
		os.Remove(dst)
		return err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'fin_%' AND name NOT IN ('schema_migrations','settings') AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return err
	}
	var drop []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		drop = append(drop, n)
	}
	rows.Close()
	db.Exec(`PRAGMA foreign_keys=OFF`)
	for _, t := range drop {
		if _, err := db.Exec(`DROP TABLE IF EXISTS "` + t + `"`); err != nil {
			return err
		}
	}
	db.Exec(`DELETE FROM settings WHERE key<>'finance.settings'`)
	db.Exec(`DELETE FROM fin_backups`)
	if _, err := db.Exec(`VACUUM`); err != nil {
		return err
	}
	return nil
}

func hashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// CreateBackup writes a verified finance backup into the backup folder.
func (s *Service) CreateBackup(ctx context.Context, auto bool, note string) (*BackupRecord, error) {
	st := s.Settings()
	dir := st.BackupDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("can't create the backup folder %s: %w", dir, err)
	}
	s.cleanPartials(dir)
	tmp, err := os.MkdirTemp(s.DataDir, "finance-backup-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dbFile := filepath.Join(tmp, "finance.db")
	if err := s.exportFinanceDB(dbFile); err != nil {
		return nil, fmt.Errorf("couldn't copy the finance database: %w", err)
	}
	name := "Jarvis-Finance-" + time.Now().Format("2006-01-02_150405")
	if auto {
		name += "-auto"
	}
	final := filepath.Join(dir, name+".zip")
	for i := 2; ; i++ {
		if _, err := os.Stat(final); os.IsNotExist(err) {
			break
		}
		final = filepath.Join(dir, fmt.Sprintf("%s (%d).zip", name, i))
	}
	partial := final + ".partial"
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	zw := zip.NewWriter(f)
	comp, _ := os.Hostname()
	man := BackupManifest{App: config.AppName, Kind: "finance", Version: config.Version, Schema: s.DB.SchemaVersion(), CreatedAt: store.Now(), Computer: comp,
		Counts: s.counts(s.DB, ""), Note: note}
	addFile := func(src, name string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(w, h), in)
		if err != nil {
			return err
		}
		man.Files = append(man.Files, BackupFileEntry{Name: name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))})
		return nil
	}
	fail := func(err error) (*BackupRecord, error) {
		zw.Close()
		f.Close()
		os.Remove(partial)
		return nil, err
	}
	if err := addFile(dbFile, "finance.db"); err != nil {
		return fail(err)
	}
	rows, err := s.DB.Query(`SELECT stored_name FROM fin_attachments`)
	if err == nil {
		var names []string
		for rows.Next() {
			var n string
			rows.Scan(&n)
			names = append(names, n)
		}
		rows.Close()
		for _, n := range names {
			src := filepath.Join(s.AttachmentDir(), filepath.FromSlash(n))
			if _, err := os.Stat(src); err != nil {
				continue // already cleaned up; the record keeps its hash
			}
			if err := addFile(src, "attachments/"+n); err != nil {
				return fail(err)
			}
		}
	}
	mb, _ := json.MarshalIndent(man, "", "  ")
	w, _ := zw.Create("manifest.json")
	w.Write(mb)
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(partial)
		return nil, err
	}
	f.Close()
	if _, err := VerifyBackupFile(partial, s.DataDir); err != nil {
		os.Remove(partial)
		return nil, fmt.Errorf("the backup didn't verify, so it was discarded: %w", err)
	}
	if err := os.Rename(partial, final); err != nil {
		os.Remove(partial)
		return nil, err
	}
	fi, _ := os.Stat(final)
	sum, _ := json.Marshal(map[string]any{"counts": man.Counts, "files": len(man.Files), "note": note, "schema": man.Schema, "version": man.Version})
	now := store.Now()
	res, err := s.DB.Exec(`INSERT INTO fin_backups(created_at,path,size,auto,status,verified_at,verify_result,summary) VALUES(?,?,?,?,?,?,?,?)`,
		now, final, fi.Size(), store.BoolInt(auto), "verified", now, "All files match their SHA-256 checksums", string(sum))
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	s.audit(nil, "backup", "backup", id, "Finance backup created: "+filepath.Base(final), nil, nil)
	return s.BackupRecord(id)
}

// cleanPartials removes leftovers of interrupted backups.
func (s *Service) cleanPartials(dir string) {
	m, _ := filepath.Glob(filepath.Join(dir, "*.partial"))
	for _, p := range m {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > 10*time.Minute {
			os.Remove(p)
		}
	}
}

// VerifyBackupFile checks every checksum and opens the database inside.
func VerifyBackupFile(path, tempParent string) (*BackupManifest, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("not a readable backup: %w", err)
	}
	defer zr.Close()
	var man BackupManifest
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	mf, ok := files["manifest.json"]
	if !ok {
		return nil, errors.New("manifest.json is missing — this isn't a Jarvis Finance backup")
	}
	rc, err := mf.Open()
	if err != nil {
		return nil, err
	}
	err = json.NewDecoder(rc).Decode(&man)
	rc.Close()
	if err != nil || man.Kind != "finance" {
		return nil, errors.New("this isn't a Jarvis Finance backup")
	}
	if man.Schema > store.LatestSchema() {
		return &man, fmt.Errorf("this backup was made by a newer Jarvis (%s); update Jarvis first", man.Version)
	}
	for _, e := range man.Files {
		f, ok := files[e.Name]
		if !ok {
			return &man, fmt.Errorf("%s is missing from the backup", e.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return &man, err
		}
		h := sha256.New()
		n, err := io.Copy(h, rc)
		rc.Close()
		if err != nil {
			return &man, fmt.Errorf("%s can't be read: %w", e.Name, err)
		}
		if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
			return &man, fmt.Errorf("%s is damaged (checksum mismatch)", e.Name)
		}
	}
	// open the database to be sure it is usable
	tmp, err := os.MkdirTemp(tempParent, "finance-verify-")
	if err != nil {
		return &man, err
	}
	defer os.RemoveAll(tmp)
	dbp := filepath.Join(tmp, "finance.db")
	if err := extractZipFile(files["finance.db"], dbp); err != nil {
		return &man, err
	}
	db, err := store.Open(dbp)
	if err != nil {
		return &man, fmt.Errorf("the database inside the backup can't be opened: %w", err)
	}
	defer db.Close()
	if r, err := db.IntegrityCheck(); err != nil || r != "ok" {
		return &man, fmt.Errorf("the database inside the backup failed its integrity check: %v %s", err, r)
	}
	return &man, nil
}

func extractZipFile(f *zip.File, dst string) error {
	if f == nil {
		return errors.New("finance.db is missing from the backup")
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(rc, 8<<30)); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// Backups lists finance backups, newest first.
func (s *Service) Backups() ([]BackupRecord, error) {
	rows, err := s.DB.Query(`SELECT id FROM fin_backups ORDER BY id DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := []BackupRecord{}
	for _, id := range ids {
		if r, err := s.BackupRecord(id); err == nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

// BackupRecord loads one record.
func (s *Service) BackupRecord(id int64) (*BackupRecord, error) {
	var r BackupRecord
	var auto int
	var sum string
	err := s.DB.QueryRow(`SELECT id,created_at,path,size,auto,status,COALESCE(verified_at,''),verify_result,summary FROM fin_backups WHERE id=?`, id).
		Scan(&r.ID, &r.CreatedAt, &r.Path, &r.Size, &auto, &r.Status, &r.VerifiedAt, &r.VerifyResult, &sum)
	if err != nil {
		return nil, userErr("backup not found")
	}
	r.Auto = auto == 1
	json.Unmarshal([]byte(sum), &r.Summary)
	_, e := os.Stat(r.Path)
	r.Exists = e == nil
	return &r, nil
}

// VerifyBackup re-checks a listed backup and records the result.
func (s *Service) VerifyBackup(id int64) (*BackupRecord, error) {
	r, err := s.BackupRecord(id)
	if err != nil {
		return nil, err
	}
	status, msg := "verified", "All files match their SHA-256 checksums"
	if _, err := VerifyBackupFile(r.Path, s.DataDir); err != nil {
		status, msg = "verify failed", err.Error()
	}
	s.DB.Exec(`UPDATE fin_backups SET status=?, verified_at=?, verify_result=? WHERE id=?`, status, store.Now(), msg, id)
	return s.BackupRecord(id)
}

// ForgetBackup removes a backup from the list and moves its file to the Recycle Bin.
func (s *Service) ForgetBackup(id int64, deleteFile bool) error {
	r, err := s.BackupRecord(id)
	if err != nil {
		return err
	}
	if deleteFile && r.Exists {
		if Recycle != nil {
			if err := Recycle([]string{r.Path}); err != nil {
				return err
			}
		} else if err := os.Remove(r.Path); err != nil {
			return err
		}
	}
	_, err = s.DB.Exec(`DELETE FROM fin_backups WHERE id=?`, id)
	return err
}

// RestoreBackup replaces all finance data with the contents of a backup.
// A safety backup of the current finance data is made first, and the whole
// replacement happens in one database transaction, so a failure changes nothing.
func (s *Service) RestoreBackup(ctx context.Context, path string) (map[string]any, error) {
	man, err := VerifyBackupFile(path, s.DataDir)
	if err != nil {
		return nil, err
	}
	safety, err := s.CreateBackup(ctx, true, "Automatic copy made before restoring "+filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("couldn't back up the current finance data first, so nothing was restored: %w", err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	tmp, err := os.MkdirTemp(s.DataDir, "finance-restore-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dbp := filepath.Join(tmp, "finance.db")
	if err := extractZipFile(files["finance.db"], dbp); err != nil {
		return nil, err
	}
	// The backup's database has already been opened (and, if older, upgraded)
	// by VerifyBackupFile on its own copy; open this copy too so its schema matches ours.
	if db, err := store.Open(dbp); err == nil {
		db.Close()
	} else {
		return nil, err
	}
	cur := s.Settings()
	err = func() error {
		// One dedicated connection (the database allows only one) is used for
		// the whole replacement and released before anything else runs.
		conn, err := s.DB.Conn(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
			return err
		}
		defer conn.ExecContext(context.Background(), `PRAGMA foreign_keys=ON`)
		if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS src`, dbp); err != nil {
			return err
		}
		defer conn.ExecContext(context.Background(), `DETACH DATABASE src`)
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, t := range financeTables {
			cols, err := commonColumns(tx, t)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM main.` + t); err != nil {
				return err
			}
			if len(cols) == 0 {
				continue
			}
			list := strings.Join(cols, ",")
			if _, err := tx.Exec(`INSERT INTO main.` + t + `(` + list + `) SELECT ` + list + ` FROM src.` + t); err != nil {
				return fmt.Errorf("restoring %s: %w", t, err)
			}
		}
		var raw string
		if tx.QueryRow(`SELECT value FROM src.settings WHERE key='finance.settings'`).Scan(&raw) == nil {
			var bs Settings
			if json.Unmarshal([]byte(raw), &bs) == nil {
				// keep this PC's PIN and backup folder
				bs.PINHash, bs.PINSalt, bs.RecoveryHash, bs.BackupDir = cur.PINHash, cur.PINSalt, cur.RecoveryHash, cur.BackupDir
				b, _ := json.Marshal(bs)
				tx.Exec(`INSERT INTO main.settings(key,value,updated_at) VALUES('finance.settings',?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, string(b), store.Now())
			}
		}
		rows, err := tx.Query(`PRAGMA main.foreign_key_check`)
		if err == nil {
			bad := rows.Next()
			rows.Close()
			if bad {
				return errors.New("the backup's records don't fit together (foreign key check failed)")
			}
		}
		return tx.Commit()
	}()
	if err != nil {
		return nil, fmt.Errorf("restore failed and nothing was changed: %w", err)
	}
	s.ReloadSettings()
	// attachments (never overwriting different files)
	restored := 0
	for name, f := range files {
		if !strings.HasPrefix(name, "attachments/") {
			continue
		}
		rel := strings.TrimPrefix(name, "attachments/")
		if strings.Contains(rel, "..") {
			continue
		}
		dst := filepath.Join(s.AttachmentDir(), filepath.FromSlash(rel))
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if extractZipFile(f, dst) == nil {
			restored++
		}
	}
	s.audit(nil, "restore", "backup", 0, fmt.Sprintf("Finance data restored from %s (made %s). Previous data saved as %s", filepath.Base(path), man.CreatedAt, filepath.Base(safety.Path)), nil, nil)
	return map[string]any{"restoredFrom": path, "counts": s.counts(s.DB, ""), "safetyBackup": safety.Path, "attachments": restored}, nil
}

func commonColumns(tx *sql.Tx, table string) ([]string, error) {
	get := func(schema string) (map[string]bool, []string, error) {
		rows, err := tx.Query(`PRAGMA ` + schema + `.table_info(` + table + `)`)
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		set := map[string]bool{}
		var order []string
		for rows.Next() {
			var cid, notnull, pk int
			var name, typ string
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				return nil, nil, err
			}
			set[name] = true
			order = append(order, name)
		}
		return set, order, nil
	}
	_, mainCols, err := get("main")
	if err != nil {
		return nil, err
	}
	srcSet, _, err := get("src")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range mainCols {
		if srcSet[c] {
			out = append(out, `"`+c+`"`)
		}
	}
	return out, nil
}

// ExportDatabase writes a standalone finance-only SQLite database to dst.
func (s *Service) ExportDatabase(dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return userErr("%s already exists", dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".partial"
	os.Remove(tmp)
	if err := s.exportFinanceDB(tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// LastAutoBackup returns when the newest automatic backup was made.
func (s *Service) LastAutoBackup() time.Time {
	var ts string
	s.DB.QueryRow(`SELECT COALESCE(MAX(created_at),'') FROM fin_backups WHERE auto=1`).Scan(&ts)
	return store.ParseTime(ts)
}

// pruneAutoBackups keeps the newest `keep` automatic backups.
func (s *Service) pruneAutoBackups(keep int) {
	list, _ := s.Backups()
	var autos []BackupRecord
	for _, b := range list {
		if b.Auto {
			autos = append(autos, b)
		}
	}
	sort.Slice(autos, func(i, j int) bool { return autos[i].CreatedAt > autos[j].CreatedAt })
	for i, b := range autos {
		if i >= keep {
			s.ForgetBackup(b.ID, true)
		}
	}
}

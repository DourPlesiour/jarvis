// Package backup creates, verifies and restores backups of Jarvis's own data
// (database and settings) and of folders you choose. Backups are ZIP files
// with a SHA-256 manifest so every file can be verified later. Restores
// never overwrite existing files.
package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jarvis/internal/catalog"
	"jarvis/internal/config"
	"jarvis/internal/fsops"
	"jarvis/internal/safety"
	"jarvis/internal/store"
)

// Manifest is stored inside every backup as jarvis-manifest.json.
type Manifest struct {
	App       string          `json:"app"`
	Version   string          `json:"version"`
	Kind      string          `json:"kind"` // app | files
	CreatedAt string          `json:"createdAt"`
	Computer  string          `json:"computer"`
	Sources   []string        `json:"sources"`
	Files     []ManifestEntry `json:"files"`
	Schema    int             `json:"schema"`
}

// ManifestEntry describes one file.
type ManifestEntry struct {
	Name     string `json:"name"`   // path inside the zip
	Source   string `json:"source"` // original absolute path
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Modified string `json:"modified"`
}

// Record is a row in the backups table.
type Record struct {
	ID           int64    `json:"id"`
	CreatedAt    string   `json:"createdAt"`
	Kind         string   `json:"kind"`
	Path         string   `json:"path"`
	Size         int64    `json:"size"`
	FileCount    int      `json:"fileCount"`
	Status       string   `json:"status"`
	VerifiedAt   string   `json:"verifiedAt"`
	VerifyResult string   `json:"verifyResult"`
	Sources      []string `json:"sources"`
	Notes        string   `json:"notes"`
	Exists       bool     `json:"exists"`
}

// Service is the module.
type Service struct {
	DB       *store.DB
	Guard    *safety.Guard
	Computer string
}

// Progress reports bytes processed.
type Progress func(done, total int64, msg string)

func (s *Service) insert(r *Record) error {
	src, _ := json.Marshal(r.Sources)
	res, err := s.DB.Exec(`INSERT INTO backups(created_at,kind,path,size,file_count,status,sources,notes) VALUES(?,?,?,?,?,?,?,?)`,
		r.CreatedAt, r.Kind, r.Path, r.Size, r.FileCount, r.Status, string(src), r.Notes)
	if err != nil {
		return err
	}
	r.ID, _ = res.LastInsertId()
	return nil
}

// List returns backup records, newest first.
func (s *Service) List() ([]Record, error) {
	rows, err := s.DB.Query(`SELECT id,created_at,kind,path,size,file_count,status,COALESCE(verified_at,''),verify_result,sources,notes FROM backups ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var r Record
		var src string
		rows.Scan(&r.ID, &r.CreatedAt, &r.Kind, &r.Path, &r.Size, &r.FileCount, &r.Status, &r.VerifiedAt, &r.VerifyResult, &src, &r.Notes)
		json.Unmarshal([]byte(src), &r.Sources)
		_, err := os.Stat(r.Path)
		r.Exists = err == nil
		out = append(out, r)
	}
	return out, rows.Err()
}

// Get returns one record.
func (s *Service) Get(id int64) (*Record, error) {
	all, err := s.List()
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		if r.ID == id {
			return &r, nil
		}
	}
	return nil, errors.New("backup not found")
}

func stamp() string { return time.Now().Format("2006-01-02_150405") }

type zipper struct {
	zw    *zip.Writer
	man   *Manifest
	done  int64
	total int64
	prog  Progress
}

func (z *zipper) addFile(ctx context.Context, src, name string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	hdr, _ := zip.FileInfoHeader(fi)
	hdr.Name = filepath.ToSlash(name)
	switch catalog.Category(fi.Name()) {
	case "Videos", "Audio", "Images", "Archives":
		hdr.Method = zip.Store // already compressed
	default:
		hdr.Method = zip.Deflate
	}
	w, err := z.zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
			h.Write(buf[:n])
			z.done += int64(n)
			if z.prog != nil {
				z.prog(z.done, z.total, fi.Name())
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	z.man.Files = append(z.man.Files, ManifestEntry{Name: hdr.Name, Source: src, Size: fi.Size(), SHA256: hex.EncodeToString(h.Sum(nil)), Modified: store.FormatTime(fi.ModTime())})
	return nil
}

func (z *zipper) finish() error {
	b, _ := json.MarshalIndent(z.man, "", "  ")
	w, err := z.zw.Create("jarvis-manifest.json")
	if err != nil {
		return err
	}
	w.Write(b)
	return z.zw.Close()
}

// CreateAppBackup backs up Jarvis's database and settings. The transfer
// certificate's private key is deliberately not included.
func (s *Service) CreateAppBackup(ctx context.Context, destDir string, settings config.Settings, auto bool) (*Record, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	kind := "app"
	prefix := "Jarvis-AppData-"
	if auto {
		prefix = "Jarvis-AppData-auto-"
	}
	path := fsops.UniquePath(filepath.Join(destDir, prefix+stamp()+".zip"))
	tmpDB := filepath.Join(os.TempDir(), fmt.Sprintf("jarvis-backup-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmpDB)
	if err := s.DB.BackupTo(tmpDB); err != nil {
		return nil, fmt.Errorf("couldn't snapshot the database: %w", err)
	}
	set, _ := json.MarshalIndent(settings, "", "  ")
	tmpSet := tmpDB + ".settings.json"
	os.WriteFile(tmpSet, set, 0o644)
	defer os.Remove(tmpSet)
	out, err := os.OpenFile(path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	z := &zipper{zw: zip.NewWriter(out), man: &Manifest{App: config.AppName, Version: config.Version, Kind: kind, CreatedAt: store.Now(), Computer: s.Computer, Schema: s.DB.SchemaVersion()}}
	err = z.addFile(ctx, tmpDB, "jarvis.db")
	if err == nil {
		err = z.addFile(ctx, tmpSet, "settings.json")
	}
	if err == nil {
		err = z.finish()
	}
	cerr := out.Close()
	if err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path + ".part")
		return nil, err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return nil, err
	}
	fi, _ := os.Stat(path)
	r := &Record{CreatedAt: store.Now(), Kind: kind, Path: path, Size: fi.Size(), FileCount: 2, Status: "created", Sources: []string{"Jarvis database", "Jarvis settings"}}
	if auto {
		r.Notes = "Automatic"
	}
	if err := s.insert(r); err != nil {
		return nil, err
	}
	return s.Verify(ctx, r.ID, nil)
}

// CreateFilesBackup zips the chosen files/folders. Protected Windows locations are refused.
func (s *Service) CreateFilesBackup(ctx context.Context, sources []string, destDir, name string, prog Progress) (*Record, error) {
	if len(sources) == 0 {
		return nil, errors.New("choose at least one file or folder to back up")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	for _, src := range sources {
		if s.Guard != nil {
			if v := s.Guard.Classify(src); v.Level == safety.Critical {
				return nil, fmt.Errorf("%s is a protected Windows location; Jarvis doesn't back up system files", src)
			}
		}
		if strings.HasPrefix(strings.ToLower(filepath.Clean(destDir))+string(filepath.Separator), strings.ToLower(filepath.Clean(src))+string(filepath.Separator)) {
			return nil, fmt.Errorf("the backup folder is inside %s; choose a backup location outside the folders you're backing up", src)
		}
	}
	type entry struct{ src, name string }
	var files []entry
	var total int64
	for _, src := range sources {
		fi, err := os.Stat(src)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(src)
		if !fi.IsDir() {
			files = append(files, entry{src, base})
			total += fi.Size()
			continue
		}
		filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if s.Guard != nil {
					if ok, _ := s.Guard.CanScanInto(p); !ok && p != src {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(src, p)
			files = append(files, entry{p, filepath.Join(base, rel)})
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
			return nil
		})
	}
	if free := freeOf(destDir); free > 0 && uint64(total) > free {
		return nil, fmt.Errorf("not enough free space in %s for this backup (%d MB needed)", destDir, total>>20)
	}
	if name = strings.TrimSpace(name); name == "" {
		name = "Files"
	}
	path := fsops.UniquePath(filepath.Join(destDir, "Jarvis-"+safeName(name)+"-"+stamp()+".zip"))
	out, err := os.OpenFile(path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	z := &zipper{zw: zip.NewWriter(out), total: total, prog: prog, man: &Manifest{App: config.AppName, Version: config.Version, Kind: "files", CreatedAt: store.Now(), Computer: s.Computer, Sources: sources}}
	var skipped []string
	for _, f := range files {
		if err := z.addFile(ctx, f.src, f.name); err != nil {
			if ctx.Err() != nil {
				out.Close()
				os.Remove(path + ".part")
				return nil, ctx.Err()
			}
			skipped = append(skipped, f.src+": "+err.Error())
		}
	}
	err = z.finish()
	cerr := out.Close()
	if err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path + ".part")
		return nil, err
	}
	os.Rename(path+".part", path)
	fi, _ := os.Stat(path)
	r := &Record{CreatedAt: store.Now(), Kind: "files", Path: path, Size: fi.Size(), FileCount: len(z.man.Files), Status: "created", Sources: sources, Notes: name}
	if len(skipped) > 0 {
		r.Notes += fmt.Sprintf(" — %d file(s) couldn't be read (in use or access denied)", len(skipped))
	}
	if err := s.insert(r); err != nil {
		return nil, err
	}
	return s.Verify(ctx, r.ID, prog)
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '_'
		}
		return r
	}, s)
}

func readManifest(zr *zip.Reader) (*Manifest, error) {
	for _, f := range zr.File {
		if f.Name == "jarvis-manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			var m Manifest
			if err := json.NewDecoder(rc).Decode(&m); err != nil {
				return nil, err
			}
			return &m, nil
		}
	}
	return nil, errors.New("this isn't a Jarvis backup (manifest missing)")
}

// Verify re-reads every file in the backup and checks its SHA-256 against the
// manifest (the ZIP CRC is checked too).
func (s *Service) Verify(ctx context.Context, id int64, prog Progress) (*Record, error) {
	r, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	result, verr := VerifyFile(ctx, r.Path, prog)
	status := "verified"
	if verr != nil {
		status = "verify failed"
		result = verr.Error()
	}
	s.DB.Exec(`UPDATE backups SET status=?, verified_at=?, verify_result=? WHERE id=?`, status, store.Now(), result, id)
	return s.Get(id)
}

// VerifyFile checks a backup zip on disk.
func VerifyFile(ctx context.Context, path string, prog Progress) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("can't open backup: %w", err)
	}
	defer zr.Close()
	man, err := readManifest(&zr.Reader)
	if err != nil {
		return "", err
	}
	byName := map[string]*zip.File{}
	var total int64
	for _, f := range zr.File {
		byName[f.Name] = f
	}
	for _, e := range man.Files {
		total += e.Size
	}
	var done int64
	for _, e := range man.Files {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		f := byName[e.Name]
		if f == nil {
			return "", fmt.Errorf("missing from backup: %s", e.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		h := sha256.New()
		n, err := io.Copy(h, rc)
		rc.Close()
		if err != nil {
			return "", fmt.Errorf("%s is damaged: %v", e.Name, err)
		}
		if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
			return "", fmt.Errorf("%s doesn't match its checksum", e.Name)
		}
		done += n
		if prog != nil {
			prog(done, total, "Verifying "+filepath.Base(e.Name))
		}
	}
	return fmt.Sprintf("All %d file(s) verified (SHA-256)", len(man.Files)), nil
}

// ExtractAppDB extracts the database from an app-data backup to a temp file
// and checks it, for the app layer to swap in.
func ExtractAppDB(ctx context.Context, path, tempDir string) (dbPath string, settings []byte, err error) {
	if _, err := VerifyFile(ctx, path, nil); err != nil {
		return "", nil, err
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", nil, err
	}
	defer zr.Close()
	man, err := readManifest(&zr.Reader)
	if err != nil {
		return "", nil, err
	}
	if man.Kind != "app" {
		return "", nil, errors.New("this backup contains files, not Jarvis app data")
	}
	os.MkdirAll(tempDir, 0o755)
	dbPath = filepath.Join(tempDir, fmt.Sprintf("restore-%d.db", time.Now().UnixNano()))
	for _, f := range zr.File {
		switch f.Name {
		case "jarvis.db":
			rc, _ := f.Open()
			out, err := os.Create(dbPath)
			if err != nil {
				rc.Close()
				return "", nil, err
			}
			io.Copy(out, rc)
			out.Close()
			rc.Close()
		case "settings.json":
			rc, _ := f.Open()
			settings, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	db, err := store.Open(dbPath)
	if err != nil {
		os.Remove(dbPath)
		return "", nil, fmt.Errorf("the backed-up database can't be opened: %w", err)
	}
	res, err := db.IntegrityCheck()
	db.Close()
	if err != nil || res != "ok" {
		os.Remove(dbPath)
		return "", nil, fmt.Errorf("the backed-up database failed its integrity check: %s", res)
	}
	return dbPath, settings, nil
}

// RestoreResult summarises a files restore.
type RestoreResult struct {
	Restored  int      `json:"restored"`
	Identical int      `json:"identical"`
	Renamed   int      `json:"renamed"`
	Failed    int      `json:"failed"`
	Target    string   `json:"target"`
	Messages  []string `json:"messages"`
}

// RestoreFiles restores a files backup into target (or the original locations
// when target is empty). Existing files are never overwritten: identical
// files are skipped and different ones are restored as "name (restored).ext".
func (s *Service) RestoreFiles(ctx context.Context, id int64, target string, prog Progress) (*RestoreResult, error) {
	r, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if _, err := VerifyFile(ctx, r.Path, nil); err != nil {
		return nil, fmt.Errorf("the backup failed verification, so nothing was restored: %w", err)
	}
	zr, err := zip.OpenReader(r.Path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	man, err := readManifest(&zr.Reader)
	if err != nil {
		return nil, err
	}
	if man.Kind != "files" {
		return nil, errors.New("app-data backups are restored from Settings > Data")
	}
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		byName[f.Name] = f
	}
	res := &RestoreResult{Target: target}
	var total, done int64
	for _, e := range man.Files {
		total += e.Size
	}
	op := &store.Operation{Kind: "restore", Title: "Restored backup " + filepath.Base(r.Path), Details: map[string]any{"backup": r.Path, "target": target}}
	var items []store.Item
	for _, e := range man.Files {
		dst := e.Source
		if target != "" {
			dst = filepath.Join(target, filepath.FromSlash(e.Name))
		}
		items = append(items, store.Item{Action: "restore", Src: e.Name, Dst: dst, Size: e.Size})
	}
	if err := s.DB.CreateOperation(op, items); err != nil {
		return nil, err
	}
	for i, e := range man.Files {
		if ctx.Err() != nil {
			break
		}
		it := &items[i]
		dst := it.Dst
		if s.Guard != nil {
			if d := s.Guard.Check(safety.ActWriteInto, dst, safety.Mode{Feature: "restore", AckLevel2: true, AckLevel4: true}); !d.Allowed {
				it.Status, it.Error = store.ItemSkipped, d.Message
				res.Failed++
				s.DB.UpdateItem(it)
				continue
			}
		}
		if fi, err := os.Stat(dst); err == nil && !fi.IsDir() {
			if sum, err := hashPath(dst); err == nil && sum == e.SHA256 {
				it.Status, it.Error = store.ItemSkipped, "Already identical"
				res.Identical++
				s.DB.UpdateItem(it)
				done += e.Size
				continue
			}
			ext := filepath.Ext(dst)
			alt := strings.TrimSuffix(dst, ext) + " (restored)" + ext
			if sum, err := hashPath(alt); err == nil && sum == e.SHA256 {
				it.Status, it.Error, it.Dst = store.ItemSkipped, "Already restored earlier (identical copy exists)", alt
				res.Identical++
				s.DB.UpdateItem(it)
				done += e.Size
				continue
			}
			dst = fsops.UniquePath(alt)
			it.Dst = dst
			res.Renamed++
		}
		if err := extractTo(byName[e.Name], dst, e.Modified); err != nil {
			it.Status, it.Error = store.ItemFailed, err.Error()
			res.Failed++
			res.Messages = append(res.Messages, e.Name+": "+err.Error())
		} else {
			it.Status = store.ItemDone
			res.Restored++
		}
		s.DB.UpdateItem(it)
		done += e.Size
		if prog != nil {
			prog(done, total, filepath.Base(dst))
		}
	}
	s.DB.FinishOperation(op.ID, done)
	return res, nil
}

func extractTo(f *zip.File, dst, modified string) error {
	if f == nil {
		return errors.New("missing in backup")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, rc)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return err
	}
	if t := store.ParseTime(modified); !t.IsZero() {
		os.Chtimes(dst, time.Now(), t)
	}
	return nil
}

func hashPath(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Forget removes a record (the zip file is left in place unless removeFile).
func (s *Service) Forget(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM backups WHERE id=?`, id)
	return err
}

// LastAuto returns the time of the newest automatic app backup.
func (s *Service) LastAuto() time.Time {
	var ts string
	s.DB.QueryRow(`SELECT COALESCE(MAX(created_at),'') FROM backups WHERE kind='app'`).Scan(&ts)
	return store.ParseTime(ts)
}

// AutoBackups returns automatic app backups, newest first (for pruning).
func (s *Service) AutoBackups() []Record {
	all, _ := s.List()
	var out []Record
	for _, r := range all {
		if r.Kind == "app" && r.Notes == "Automatic" {
			out = append(out, r)
		}
	}
	return out
}

func freeOf(dir string) uint64 { return winxFree(dir) }

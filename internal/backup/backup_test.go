package backup

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/testutil"
)

func TestFilesBackupVerifyRestore(t *testing.T) {
	e := testutil.New(t)
	s := &Service{DB: e.DB, Guard: e.Guard, Computer: "TEST"}
	proj := filepath.Join(e.Documents, "Project")
	testutil.Write(t, filepath.Join(proj, "script.docx"), "script v1", time.Hour)
	testutil.Write(t, filepath.Join(proj, "media", "clip.mp4"), "video-bytes", time.Hour)
	dest := filepath.Join(e.Root, "Backups")
	if _, err := s.CreateFilesBackup(context.Background(), []string{e.Windows}, dest, "x", nil); err == nil {
		t.Fatal("must refuse to back up Windows folder")
	}
	if _, err := s.CreateFilesBackup(context.Background(), []string{e.Documents}, filepath.Join(e.Documents, "B"), "x", nil); err == nil {
		t.Fatal("must refuse backup location inside the source")
	}
	r, err := s.CreateFilesBackup(context.Background(), []string{proj}, dest, "My project", nil)
	if err != nil || r.Status != "verified" || r.FileCount != 2 {
		t.Fatalf("backup: %v %+v", err, r)
	}
	// restore to original: identical files are skipped, a changed file is restored alongside
	testutil.Write(t, filepath.Join(proj, "script.docx"), "script v2 (newer)", 0)
	os.Remove(filepath.Join(proj, "media", "clip.mp4"))
	res, err := s.RestoreFiles(context.Background(), r.ID, "", nil)
	if err != nil || res.Restored != 2 || res.Renamed != 1 {
		t.Fatalf("restore: %v %+v", err, res)
	}
	if testutil.Read(t, filepath.Join(proj, "script.docx")) != "script v2 (newer)" {
		t.Fatal("restore overwrote a newer file")
	}
	if testutil.Read(t, filepath.Join(proj, "script (restored).docx")) != "script v1" || testutil.Read(t, filepath.Join(proj, "media", "clip.mp4")) != "video-bytes" {
		t.Fatal("restore content wrong")
	}
	res, _ = s.RestoreFiles(context.Background(), r.ID, "", nil)
	if res.Identical != 2 {
		t.Fatalf("second restore should find identical files: %+v", res)
	}
	// tamper with the zip -> verification fails
	tampered := filepath.Join(e.Root, "tampered.zip")
	zr, _ := zip.OpenReader(r.Path)
	out, _ := os.Create(tampered)
	zw := zip.NewWriter(out)
	for _, f := range zr.File {
		w, _ := zw.Create(f.Name)
		rc, _ := f.Open()
		b := make([]byte, f.UncompressedSize64)
		rc.Read(b)
		rc.Close()
		if filepath.Base(f.Name) == "clip.mp4" {
			b[0] ^= 1
		}
		w.Write(b)
	}
	zw.Close()
	out.Close()
	zr.Close()
	if _, err := VerifyFile(context.Background(), tampered, nil); err == nil {
		t.Fatal("tampered backup must fail verification")
	}
}

func TestAppBackupRoundTrip(t *testing.T) {
	e := testutil.New(t)
	s := &Service{DB: e.DB, Guard: e.Guard}
	e.DB.SetSetting("marker", "hello")
	r, err := s.CreateAppBackup(context.Background(), filepath.Join(e.Root, "B"), config.Settings{Theme: "dark"}, true)
	if err != nil || r.Status != "verified" {
		t.Fatalf("%v %+v", err, r)
	}
	dbPath, set, err := ExtractAppDB(context.Background(), r.Path, filepath.Join(e.Root, "tmp"))
	if err != nil || len(set) == 0 {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dbPath); err != nil || fi.Size() == 0 {
		t.Fatal("db not extracted")
	}
}

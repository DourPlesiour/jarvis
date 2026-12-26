package updater

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"time"
)

// PackFile is a file to put in an update package.
type PackFile struct {
	Name string // path inside the install folder, with forward slashes
	Path string // where it is on the build machine
	Exec bool
}

// BuildPackage creates an update package (zip with manifest.json and files/...).
func BuildPackage(m Manifest, files []PackFile) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	m.Files = nil
	if m.BuiltAt == "" {
		m.BuiltAt = time.Now().UTC().Format(time.RFC3339)
	}
	for _, f := range files {
		in, err := os.Open(f.Path)
		if err != nil {
			return nil, err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: "files/" + f.Name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			in.Close()
			return nil, err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(w, h), in)
		in.Close()
		if err != nil {
			return nil, err
		}
		m.Files = append(m.Files, FileEntry{Name: f.Name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil)), Exec: f.Exec})
	}
	mb, _ := json.MarshalIndent(m, "", "  ")
	w, err := zw.Create("manifest.json")
	if err != nil {
		return nil, err
	}
	w.Write(mb)
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

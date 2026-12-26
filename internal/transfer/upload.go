package transfer

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"jarvis/internal/fsops"
	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

const chunkSize = 8 << 20 // 8 MiB

const incomingDir = ".jarvis-incoming"

type uploadMeta struct {
	Spec      FileSpec `json:"spec"`
	ChunkSize int      `json:"chunkSize"`
	Hashes    []string `json:"hashes"`
	DestRoot  string   `json:"destRoot"`
	Created   string   `json:"created"`
}

type upload struct {
	mu       sync.Mutex
	ID       string
	spec     FileSpec
	destRoot string
	relDir   string
	name     string
	partPath string
	metaPath string
	chunks   int
	hashes   []string
	received int64
	status   string
	err      string
	f        *os.File
	active   int
	final    string
	sha      string
	start    time.Time
}

func (u *upload) progress() Progress {
	u.mu.Lock()
	defer u.mu.Unlock()
	return Progress{ID: u.ID, Name: u.name, Size: u.spec.Size, Received: u.received, Status: u.status, Kind: u.spec.Kind, Error: u.err}
}

func (u *upload) saveMeta() {
	b, _ := json.Marshal(uploadMeta{Spec: u.spec, ChunkSize: chunkSize, Hashes: u.hashes, DestRoot: u.destRoot, Created: store.Now()})
	tmp := u.metaPath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Remove(u.metaPath)
		os.Rename(tmp, u.metaPath)
	}
}

func (u *upload) expectedLen(n int) int64 {
	if n == u.chunks-1 {
		return u.spec.Size - int64(n)*chunkSize
	}
	return chunkSize
}

// SanitizeName makes a single path component safe for Windows.
func SanitizeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) || r == unicode.ReplacementChar {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	name = strings.TrimLeft(name, " ")
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	if fsops.NameProblem(name) != "" {
		name = "_" + name
	}
	if r := []rune(name); len(r) > 180 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = string(r[:180-len([]rune(ext))]) + ext
	}
	return name
}

// SanitizeRelDir turns a browser-supplied relative folder path into safe
// components; ".." and absolute paths are discarded (path traversal protection).
func SanitizeRelDir(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, `\`, "/")
	parts := strings.Split(rel, "/")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", errors.New("folder paths can't contain '..'")
		}
		if strings.Contains(p, ":") && len(out) == 0 {
			return "", errors.New("absolute paths aren't allowed")
		}
		out = append(out, SanitizeName(p))
	}
	if len(out) > 24 {
		return "", errors.New("folder structure is too deep")
	}
	return filepath.Join(out...), nil
}

func (s *Service) handleBatch(w http.ResponseWriter, r *http.Request, sess *Session) {
	var body struct {
		Files []FileSpec `json:"files"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&body); err != nil || len(body.Files) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "No files were sent."})
		return
	}
	if len(body.Files) > 5000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Send at most 5,000 files at a time."})
		return
	}
	set := s.Settings()
	max := int64(set.TransferMaxFileGB) << 30
	b := &Batch{ID: randToken(9), Files: body.Files, CreatedAt: time.Now(), Kind: "file"}
	for i, f := range b.Files {
		if f.Size < 0 || f.Size > max {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("%s is larger than the %d GB limit set in Jarvis.", f.Name, set.TransferMaxFileGB)})
			return
		}
		if f.Kind != "recording" {
			b.Files[i].Kind = "file"
		} else {
			b.Kind = "recording"
		}
		b.Total += f.Size
	}
	s.mu.Lock()
	if !set.TransferConfirm || sess.AcceptAll {
		b.Status = "accepted"
	} else {
		b.Status = "pending"
	}
	sess.batches[b.ID] = b
	s.mu.Unlock()
	if b.Status == "pending" && s.OnEvent != nil {
		what := fmt.Sprintf("%d file(s), %s", len(b.Files), human(b.Total))
		if b.Kind == "recording" {
			what = "a voice recording"
		}
		s.OnEvent("confirm", "Your phone wants to send "+what+". Open Jarvis to accept.")
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": b.ID, "status": b.Status})
}

func (s *Service) handleBatchStatus(w http.ResponseWriter, r *http.Request, sess *Session) {
	s.mu.Lock()
	b := sess.batches[r.PathValue("id")]
	st := ""
	if b != nil {
		st = b.Status
	}
	s.mu.Unlock()
	if b == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Unknown request"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": st})
}

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", n/1024)
	}
}

func recordingName(pattern, label, ext string, now time.Time) string {
	name := strings.NewReplacer("{date}", now.Format("2006-01-02"), "{time}", now.Format("15-04-05"), "{datetime}", now.Format("2006-01-02 15-04-05")).Replace(pattern)
	if l := strings.TrimSpace(label); l != "" {
		name += " - " + l
	}
	return SanitizeName(name + ext)
}

func (s *Service) handleUploadInit(w http.ResponseWriter, r *http.Request, sess *Session) {
	var body struct {
		BatchID string `json:"batchId"`
		Index   int    `json:"index"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Bad request"})
		return
	}
	s.mu.Lock()
	b := sess.batches[body.BatchID]
	if b == nil || b.Status != "accepted" || body.Index < 0 || body.Index >= len(b.Files) {
		s.mu.Unlock()
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "This transfer wasn't accepted on the PC."})
		return
	}
	spec := b.Files[body.Index]
	s.mu.Unlock()
	set := s.Settings()
	root := set.TransferDir
	name := SanitizeName(spec.Name)
	relDir := ""
	if spec.Kind == "recording" {
		root = set.RecordingsDir
		ext := strings.ToLower(filepath.Ext(spec.Name))
		if ext == "" || len(ext) > 6 {
			ext = ".webm"
		}
		name = recordingName(set.RecordingNamePattern, spec.Label, ext, time.Now())
	} else {
		var err error
		relDir, err = SanitizeRelDir(filepath.Dir(strings.ReplaceAll(spec.RelPath, `\`, "/")))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if err := s.checkDest(root); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if free := winx.FreeBytes(root); free > 0 && uint64(spec.Size)+(512<<20) > free {
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": fmt.Sprintf("Not enough free space on the PC for %s (%s needed).", spec.Name, human(spec.Size))})
		return
	}
	keySrc := fmt.Sprintf("%s|%s|%s|%d|%d|%s|%s", strings.ToLower(root), spec.RelPath, spec.Name, spec.Size, spec.LastModified, spec.Kind, spec.Label)
	if spec.Kind == "recording" {
		keySrc += "|" + sess.ID + "|" + body.BatchID
	}
	ks := sha256.Sum256([]byte(keySrc))
	key := hex.EncodeToString(ks[:12])
	s.mu.Lock()
	if u, ok := sess.uploads[key]; ok {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, s.initResponse(u))
		return
	}
	s.mu.Unlock()
	inc := filepath.Join(root, incomingDir)
	if err := os.MkdirAll(inc, 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	winx.SetHidden(inc)
	u := &upload{ID: key, spec: spec, destRoot: root, relDir: relDir, name: name, status: "uploading", start: time.Now(),
		partPath: filepath.Join(inc, key+".part"), metaPath: filepath.Join(inc, key+".json")}
	u.chunks = int((spec.Size + chunkSize - 1) / chunkSize)
	if spec.Size == 0 {
		u.chunks = 0
	}
	u.hashes = make([]string, u.chunks)
	if b, err := os.ReadFile(u.metaPath); err == nil {
		var m uploadMeta
		if json.Unmarshal(b, &m) == nil && m.ChunkSize == chunkSize && len(m.Hashes) == u.chunks && m.Spec.Size == spec.Size {
			if fi, err := os.Stat(u.partPath); err == nil && fi.Size() == spec.Size {
				u.hashes = m.Hashes
				for i, h := range u.hashes {
					if h != "" {
						u.received += u.expectedLen(i)
					}
				}
			}
		}
	}
	f, err := os.OpenFile(u.partPath, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if fi, _ := f.Stat(); fi.Size() != spec.Size {
		if err := f.Truncate(spec.Size); err != nil {
			f.Close()
			writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "Couldn't reserve space: " + err.Error()})
			return
		}
	}
	u.f = f
	u.saveMeta()
	s.mu.Lock()
	sess.uploads[key] = u
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.initResponse(u))
}

func (s *Service) initResponse(u *upload) map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	rec := []int{}
	for i, h := range u.hashes {
		if h != "" {
			rec = append(rec, i)
		}
	}
	return map[string]any{"uploadId": u.ID, "chunkSize": chunkSize, "chunks": u.chunks, "received": rec, "name": u.name, "status": u.status}
}

func (s *Service) lookup(sess *Session, id string) *upload {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sess.uploads[id]
}

func (s *Service) handleChunk(w http.ResponseWriter, r *http.Request, sess *Session) {
	u := s.lookup(sess, r.PathValue("id"))
	n, err := strconv.Atoi(r.PathValue("n"))
	if u == nil || err != nil || n < 0 || n >= u.chunks {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Unknown upload or chunk"})
		return
	}
	want := strings.ToLower(r.Header.Get("X-Chunk-SHA256"))
	if len(want) != 64 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing chunk checksum"})
		return
	}
	exp := u.expectedLen(n)
	buf := bytes.NewBuffer(make([]byte, 0, exp))
	got, err := io.Copy(buf, http.MaxBytesReader(w, r.Body, exp))
	if err != nil || got != exp {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Chunk %d was incomplete; it will be retried.", n)})
		return
	}
	sum := sha256.Sum256(buf.Bytes())
	if hex.EncodeToString(sum[:]) != want {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": fmt.Sprintf("Chunk %d failed its integrity check; it will be retried.", n)})
		return
	}
	u.mu.Lock()
	if u.status != "uploading" || u.f == nil {
		u.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]string{"error": "This upload is no longer accepting data."})
		return
	}
	if u.hashes[n] == want {
		u.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	u.active++
	f := u.f
	u.mu.Unlock()
	_, werr := f.WriteAt(buf.Bytes(), int64(n)*chunkSize)
	u.mu.Lock()
	u.active--
	if werr != nil {
		u.mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Couldn't write to disk: " + werr.Error()})
		return
	}
	if u.hashes[n] == "" {
		u.received += exp
	}
	u.hashes[n] = want
	u.saveMeta()
	u.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// ManifestOf combines chunk hashes the same way the phone does.
func ManifestOf(hashes []string) string {
	h := sha256.New()
	for _, c := range hashes {
		h.Write([]byte(c))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Service) handleComplete(w http.ResponseWriter, r *http.Request, sess *Session) {
	u := s.lookup(sess, r.PathValue("id"))
	if u == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Unknown upload"})
		return
	}
	var body struct {
		Manifest string `json:"manifest"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
	u.mu.Lock()
	if u.status == "done" {
		resp := map[string]any{"name": filepath.Base(u.final), "sha256": u.sha, "size": u.spec.Size, "status": "done"}
		u.mu.Unlock()
		writeJSON(w, http.StatusOK, resp)
		return
	}
	for i, h := range u.hashes {
		if h == "" {
			u.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]any{"error": fmt.Sprintf("Chunk %d is missing.", i)})
			return
		}
	}
	if !strings.EqualFold(ManifestOf(u.hashes), body.Manifest) {
		u.status, u.err = "failed", "Integrity check failed"
		u.mu.Unlock()
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "The file failed its integrity check. Please send it again."})
		return
	}
	u.status = "verifying"
	f := u.f
	u.f = nil
	u.mu.Unlock()
	if f != nil {
		f.Sync()
		f.Close()
	}
	sum, err := hashFile(u.partPath)
	if err != nil {
		s.failUpload(u, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	destDir := filepath.Join(u.destRoot, u.relDir)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		s.failUpload(u, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	dst := fsops.UniquePath(filepath.Join(destDir, u.name))
	if s.Guard != nil {
		if d := s.Guard.Check(safety.ActWriteInto, dst, safety.Mode{Feature: "transfer", AckLevel4: true}); !d.Allowed {
			s.failUpload(u, errors.New(d.Message))
			writeJSON(w, http.StatusForbidden, map[string]string{"error": d.Message})
			return
		}
	}
	fi, _ := os.Stat(u.partPath)
	if err := fsops.MoveNoOverwrite(u.partPath, dst, fi); err != nil {
		s.failUpload(u, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if u.spec.LastModified > 0 && u.spec.Kind != "recording" {
		t := time.UnixMilli(u.spec.LastModified)
		os.Chtimes(dst, time.Now(), t)
	}
	winx.MarkFromOtherDevice(dst)
	os.Remove(u.metaPath)
	os.Remove(filepath.Dir(u.metaPath)) // only succeeds when no other partial uploads remain
	u.mu.Lock()
	u.status, u.final, u.sha = "done", dst, sum
	u.mu.Unlock()
	res, _ := s.DB.Exec(`INSERT INTO transfers(session_id,direction,kind,file_name,rel_path,size,sha256,status,dest_path,started_at,finished_at,client_ip) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		sess.ID, "to_pc", u.spec.Kind, filepath.Base(dst), u.spec.RelPath, u.spec.Size, sum, "done", dst, store.FormatTime(u.start), store.Now(), sess.ClientIP)
	if u.spec.Kind == "recording" {
		tid, _ := res.LastInsertId()
		format := strings.TrimPrefix(strings.ToLower(filepath.Ext(dst)), ".")
		dur, rate := u.spec.DurationMs, u.spec.SampleRate
		if format == "wav" {
			if d, sr, ok := wavInfo(dst); ok {
				dur, rate = d, sr
			}
		}
		s.DB.Exec(`INSERT INTO recordings(transfer_id,file_name,path,format,size,duration_ms,sample_rate,source,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			tid, filepath.Base(dst), dst, format, u.spec.Size, dur, rate, recordingSource(u.spec), store.Now())
		if s.OnEvent != nil {
			s.OnEvent("recording", "New voice recording saved: "+filepath.Base(dst))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": filepath.Base(dst), "sha256": sum, "size": u.spec.Size, "status": "done"})
}

func recordingSource(spec FileSpec) string {
	if spec.Label == "" && spec.DurationMs == 0 {
		return "uploaded file"
	}
	return "browser recorder"
}

func (s *Service) failUpload(u *upload, err error) {
	u.mu.Lock()
	u.status, u.err = "failed", err.Error()
	u.mu.Unlock()
}

// wavInfo reads duration and sample rate from a PCM WAV header.
func wavInfo(p string) (durMs int64, rate int, ok bool) {
	f, err := os.Open(p)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(f, hdr); err != nil || string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return 0, 0, false
	}
	var byteRate uint32
	for i := 0; i < 64; i++ {
		ch := make([]byte, 8)
		if _, err := io.ReadFull(f, ch); err != nil {
			return 0, 0, false
		}
		size := binary.LittleEndian.Uint32(ch[4:8])
		switch string(ch[0:4]) {
		case "fmt ":
			b := make([]byte, size)
			if _, err := io.ReadFull(f, b); err != nil || size < 16 {
				return 0, 0, false
			}
			rate = int(binary.LittleEndian.Uint32(b[4:8]))
			byteRate = binary.LittleEndian.Uint32(b[8:12])
			if size%2 == 1 {
				f.Seek(1, io.SeekCurrent)
			}
		case "data":
			if byteRate == 0 {
				return 0, 0, false
			}
			return int64(size) * 1000 / int64(byteRate), rate, true
		default:
			f.Seek(int64(size+size%2), io.SeekCurrent)
		}
	}
	return 0, 0, false
}

// WavInfo is exported for the desktop API.
func WavInfo(p string) (int64, int, bool) { return wavInfo(p) }

// cleanupPartials removes abandoned partial uploads older than 7 days.
func cleanupPartials(root string) {
	dir := filepath.Join(root, incomingDir)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 7*24*time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// ------------------------------------------------------------- downloads

type countingWriter struct {
	http.ResponseWriter
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	return n, err
}

func (s *Service) handleDownload(w http.ResponseWriter, r *http.Request, sess *Session) {
	s.mu.Lock()
	sh := sess.shares[r.PathValue("id")]
	var c Share
	if sh != nil {
		sh.Status = "sending"
		c = *sh
	}
	s.mu.Unlock()
	if sh == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "This file is no longer shared."})
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(c.Name))
	cw := &countingWriter{ResponseWriter: w}
	start := store.Now()
	full := r.Header.Get("Range") == ""
	if c.IsDir {
		w.Header().Set("Content-Type", "application/zip")
		zipFolder(cw, c.Path)
	} else {
		f, err := os.Open(c.Path)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "The file can't be opened on the PC."})
			return
		}
		fi, _ := f.Stat()
		if c.SHA256 != "" {
			w.Header().Set("X-Content-SHA256", c.SHA256)
		}
		http.ServeContent(cw, r, c.Name, fi.ModTime(), f)
		f.Close()
	}
	status := "interrupted"
	if c.IsDir || (full && cw.n >= c.Size) {
		status = "done"
	} else if !full {
		status = "partial (resumed download)"
	}
	s.mu.Lock()
	sh.Sent += cw.n
	if status == "done" {
		sh.Status = "sent"
	}
	s.mu.Unlock()
	s.DB.Exec(`INSERT INTO transfers(session_id,direction,kind,file_name,size,sha256,status,dest_path,started_at,finished_at,client_ip) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		sess.ID, "to_phone", "file", c.Name, cw.n, c.SHA256, status, c.Path, start, store.Now(), sess.ClientIP)
}

func zipFolder(w io.Writer, root string) error {
	zw := zip.NewWriter(w)
	defer zw.Close()
	base := filepath.Base(root)
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		hdr, _ := zip.FileInfoHeader(fi)
		hdr.Name = filepath.ToSlash(filepath.Join(base, rel))
		hdr.Method = zip.Store
		zf, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		io.Copy(zf, f)
		f.Close()
		return nil
	})
}

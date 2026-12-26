package finance

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jarvis/internal/store"
)

// Attachment is a receipt or document stored with a record.
type Attachment struct {
	ID        int64  `json:"id"`
	OwnerType string `json:"ownerType"`
	OwnerID   int64  `json:"ownerId"`
	FileName  string `json:"fileName"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	CreatedAt string `json:"createdAt"`
	stored    string
}

// MaxAttachment is the largest file accepted.
const MaxAttachment = 25 << 20

var allowedMime = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "application/pdf": ".pdf"}

func safeFileName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n)
	n = strings.TrimSpace(strings.Trim(n, ". "))
	if n == "" {
		n = "attachment"
	}
	if len([]rune(n)) > 100 {
		r := []rune(n)
		n = string(r[:100])
	}
	return n
}

// AddAttachment stores a receipt image or PDF. The content is checked (not
// just the name); anything else is refused. Files are never opened by Jarvis.
func (s *Service) AddAttachment(ownerType string, ownerID int64, name string, r io.Reader) (*Attachment, error) {
	switch ownerType {
	case "transaction":
		if _, err := s.Transaction(ownerID); err != nil {
			return nil, err
		}
	case "bill":
		if _, err := s.Bill(ownerID); err != nil {
			return nil, err
		}
	case "invoice":
		if _, err := s.Invoice(ownerID); err != nil {
			return nil, err
		}
	default:
		return nil, userErr("unknown attachment owner")
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	if n == 0 {
		return nil, userErr("the file is empty")
	}
	mime := http.DetectContentType(head)
	if i := strings.Index(mime, ";"); i > 0 {
		mime = mime[:i]
	}
	ext, ok := allowedMime[mime]
	if !ok {
		return nil, userErr("only images (PNG, JPEG, GIF, WebP) and PDF files can be attached")
	}
	name = safeFileName(name)
	if !strings.EqualFold(filepath.Ext(name), ext) && !(ext == ".jpg" && strings.EqualFold(filepath.Ext(name), ".jpeg")) {
		name += ext
	}
	rnd := make([]byte, 6)
	rand.Read(rnd)
	rel := filepath.Join(time.Now().Format("2006"), time.Now().Format("01"), hex.EncodeToString(rnd)+"-"+name)
	dst := filepath.Join(s.AttachmentDir(), rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), io.MultiReader(strings.NewReader(string(head)), io.LimitReader(r, MaxAttachment+1-int64(n))))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && size > MaxAttachment {
		err = userErr("the file is larger than 25 MB")
	}
	if err != nil {
		os.Remove(dst)
		return nil, err
	}
	a := &Attachment{OwnerType: ownerType, OwnerID: ownerID, FileName: name, Mime: mime, Size: size, SHA256: hex.EncodeToString(h.Sum(nil)), CreatedAt: store.Now(), stored: filepath.ToSlash(rel)}
	res, err := s.DB.Exec(`INSERT INTO fin_attachments(owner_type,owner_id,file_name,stored_name,mime,size,sha256,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		a.OwnerType, a.OwnerID, a.FileName, a.stored, a.Mime, a.Size, a.SHA256, a.CreatedAt)
	if err != nil {
		os.Remove(dst)
		return nil, err
	}
	a.ID, _ = res.LastInsertId()
	s.audit(nil, "create", "attachment", a.ID, "Attached "+name+" to "+ownerType, nil, nil)
	return a, nil
}

// Attachments lists files of a record.
func (s *Service) Attachments(ownerType string, ownerID int64) ([]Attachment, error) {
	rows, err := s.DB.Query(`SELECT id,owner_type,owner_id,file_name,stored_name,mime,size,sha256,created_at FROM fin_attachments WHERE owner_type=? AND owner_id=? AND deleted_at IS NULL ORDER BY id`, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Attachment{}
	for rows.Next() {
		var a Attachment
		rows.Scan(&a.ID, &a.OwnerType, &a.OwnerID, &a.FileName, &a.stored, &a.Mime, &a.Size, &a.SHA256, &a.CreatedAt)
		out = append(out, a)
	}
	return out, nil
}

// AttachmentFile returns the stored path of an attachment.
func (s *Service) AttachmentFile(id int64) (*Attachment, string, error) {
	var a Attachment
	err := s.DB.QueryRow(`SELECT id,owner_type,owner_id,file_name,stored_name,mime,size,sha256,created_at FROM fin_attachments WHERE id=? AND deleted_at IS NULL`, id).
		Scan(&a.ID, &a.OwnerType, &a.OwnerID, &a.FileName, &a.stored, &a.Mime, &a.Size, &a.SHA256, &a.CreatedAt)
	if err != nil {
		return nil, "", userErr("attachment not found")
	}
	p := filepath.Join(s.AttachmentDir(), filepath.FromSlash(a.stored))
	if !strings.HasPrefix(filepath.Clean(p), filepath.Clean(s.AttachmentDir())+string(filepath.Separator)) {
		return nil, "", errors.New("invalid attachment path")
	}
	return &a, p, nil
}

// RemoveAttachment detaches a file. The file is deleted when Trash is emptied
// (it stays recoverable from backups).
func (s *Service) RemoveAttachment(id int64) error {
	a, _, err := s.AttachmentFile(id)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`UPDATE fin_attachments SET deleted_at=? WHERE id=?`, store.Now(), id)
	s.audit(nil, "delete", "attachment", id, "Removed attachment "+a.FileName, nil, nil)
	return err
}

// cleanAttachmentFiles deletes files of attachments removed more than 30 days ago.
func (s *Service) cleanAttachmentFiles() {
	cutoff := store.FormatTime(time.Now().AddDate(0, 0, -30))
	rows, err := s.DB.Query(`SELECT id, stored_name FROM fin_attachments WHERE deleted_at IS NOT NULL AND deleted_at < ?`, cutoff)
	if err != nil {
		return
	}
	type rec struct {
		id   int64
		name string
	}
	var list []rec
	for rows.Next() {
		var r rec
		rows.Scan(&r.id, &r.name)
		list = append(list, r)
	}
	rows.Close()
	for _, r := range list {
		os.Remove(filepath.Join(s.AttachmentDir(), filepath.FromSlash(r.name)))
		s.DB.Exec(`DELETE FROM fin_attachments WHERE id=?`, r.id)
	}
}

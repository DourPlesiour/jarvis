// Package transfer implements Wireless Transfer: a temporary HTTPS server on
// the local network that an Android phone reaches by scanning a QR code. No
// app, cloud or account is involved. The server only runs while a session is
// open; a one-time QR token plus a 6-digit PIN pairs the phone; sessions
// expire; uploads are chunked, resumable and verified chunk-by-chunk with
// SHA-256; incoming batches can require confirmation on the PC.
package transfer

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"jarvis/internal/config"
	"jarvis/internal/safety"
	"jarvis/internal/store"
)

//go:embed all:mobile
var mobileFS embed.FS

// Session states.
const (
	StateWaiting = "waiting" // QR shown, nobody connected yet
	StatePIN     = "pin"     // phone opened the link, waiting for PIN
	StateActive  = "active"
	StateEnded   = "ended"
)

// Interface is a selectable LAN address.
type Interface struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

// Share is a file or folder offered to the phone.
type Share struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"-"`
	Size   int64  `json:"size"`
	IsDir  bool   `json:"isDir"`
	SHA256 string `json:"sha256"`
	Sent   int64  `json:"sent"`
	Status string `json:"status"` // ready | sending | sent
}

// Batch is a group of files the phone wants to send.
type Batch struct {
	ID        string     `json:"id"`
	Files     []FileSpec `json:"files"`
	Total     int64      `json:"total"`
	Status    string     `json:"status"` // pending | accepted | rejected
	CreatedAt time.Time  `json:"createdAt"`
	Kind      string     `json:"kind"`
}

// FileSpec describes one incoming file.
type FileSpec struct {
	Name         string `json:"name"`
	RelPath      string `json:"relPath"`
	Size         int64  `json:"size"`
	LastModified int64  `json:"lastModified"`
	Kind         string `json:"kind"` // file | recording
	Label        string `json:"label"`
	DurationMs   int64  `json:"durationMs"`
	SampleRate   int    `json:"sampleRate"`
}

// Session is the single active pairing.
type Session struct {
	ID          string    `json:"id"`
	State       string    `json:"state"`
	URL         string    `json:"url"`
	PIN         string    `json:"pin"`
	CreatedAt   time.Time `json:"createdAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
	IdleExpires time.Time `json:"idleExpires"`
	ClientIP    string    `json:"clientIp"`
	Device      string    `json:"device"`
	AcceptAll   bool      `json:"acceptAll"`
	EndReason   string    `json:"endReason"`

	pairToken   string
	tokenUsed   bool
	preSecret   string
	cookieToken string
	csrf        string
	pinFails    int
	shares      map[string]*Share
	batches     map[string]*Batch
	uploads     map[string]*upload
}

// Service owns the server and the current session.
type Service struct {
	DB       *store.DB
	Guard    *safety.Guard
	Settings func() config.Settings
	CertDir  string
	Label    string
	Logf     func(format string, a ...any)
	// OnEvent notifies the desktop (e.g. tray balloon) about things needing attention.
	OnEvent func(kind, message string)
	// AllowLoopback lets tests connect from 127.0.0.1.
	AllowLoopback bool
	// ListenIP overrides the LAN address (tests).
	ListenIP string

	mu      sync.Mutex
	sess    *Session
	srv     *http.Server
	ln      net.Listener
	certs   *certStore
	history []string
}

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func randPIN() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	return fmt.Sprintf("%06d", n.Int64())
}

// Interfaces lists usable private IPv4 addresses, best first.
func Interfaces() []Interface {
	ifs, _ := net.Interfaces()
	out := []Interface{}
	for _, inf := range ifs {
		if inf.Flags&net.FlagUp == 0 || inf.Flags&net.FlagLoopback != 0 {
			continue
		}
		lname := strings.ToLower(inf.Name)
		virtual := false
		for _, v := range []string{"vethernet", "virtualbox", "vmware", "hyper-v", "wsl", "docker", "loopback", "bluetooth", "tailscale", "zerotier", "vpn", "tap", "tun"} {
			if strings.Contains(lname, v) {
				virtual = true
			}
		}
		addrs, _ := inf.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !isPrivate(ipn.IP) || ipn.IP.IsLoopback() {
				continue
			}
			name := inf.Name
			if virtual {
				name += " (virtual)"
			}
			out = append(out, Interface{Name: name, IP: ipn.IP.String()})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		vi, vj := strings.Contains(out[i].Name, "(virtual)"), strings.Contains(out[j].Name, "(virtual)")
		if vi != vj {
			return !vi
		}
		wi := strings.Contains(strings.ToLower(out[i].Name), "wi-fi") || strings.Contains(strings.ToLower(out[i].Name), "wlan")
		wj := strings.Contains(strings.ToLower(out[j].Name), "wi-fi") || strings.Contains(strings.ToLower(out[j].Name), "wlan")
		if wi != wj {
			return wi
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// StartInfo is returned to the desktop when a session starts.
type StartInfo struct {
	Session     Session     `json:"session"`
	QRPNG       string      `json:"qrPng"`
	CAQRPNG     string      `json:"caQrPng"`
	CAURL       string      `json:"caUrl"`
	Fingerprint string      `json:"fingerprint"`
	Interfaces  []Interface `json:"interfaces"`
	Port        int         `json:"port"`
}

// Start opens a new session (ending any previous one) and starts the server.
func (s *Service) Start(preferredIP string) (*StartInfo, error) {
	s.Stop("A new session was started")
	set := s.Settings()
	if err := s.checkDest(set.TransferDir); err != nil {
		return nil, err
	}
	if err := s.checkDest(set.RecordingsDir); err != nil {
		return nil, err
	}
	ifs := Interfaces()
	ip := s.ListenIP
	if ip == "" {
		ip = preferredIP
		if ip == "" {
			ip = set.TransferInterface
		}
		found := false
		for _, i := range ifs {
			if i.IP == ip {
				found = true
			}
		}
		if !found {
			if len(ifs) == 0 {
				return nil, errors.New("this computer isn't connected to a local network (Wi-Fi or Ethernet). Connect it to the same Wi-Fi as your phone and try again")
			}
			ip = ifs[0].IP
		}
	}
	if s.certs == nil {
		cs, err := loadOrCreateCA(s.CertDir, s.Label)
		if err != nil {
			return nil, fmt.Errorf("couldn't create the transfer certificate: %w", err)
		}
		s.certs = cs
	}
	leaf, err := s.certs.leaf([]net.IP{net.ParseIP(ip)})
	if err != nil {
		return nil, err
	}
	port := set.TransferPort
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		ln, err = net.Listen("tcp4", net.JoinHostPort(ip, "0"))
		if err != nil {
			return nil, fmt.Errorf("couldn't open the transfer port: %w", err)
		}
	}
	port = ln.Addr().(*net.TCPAddr).Port
	now := time.Now()
	sess := &Session{ID: randToken(9), State: StateWaiting, PIN: randPIN(), CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(set.TransferMaxMinutes) * time.Minute), IdleExpires: now.Add(10 * time.Minute),
		pairToken: randToken(24), shares: map[string]*Share{}, batches: map[string]*Batch{}, uploads: map[string]*upload{}}
	base := "https://" + net.JoinHostPort(ip, strconv.Itoa(port))
	sess.URL = base + "/p/" + sess.pairToken
	tlsLn := tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{*leaf}, MinVersion: tls.VersionTLS12})
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second,
		MaxHeaderBytes: 32 << 10, ErrorLog: log.New(discard{}, "", 0)}
	s.mu.Lock()
	s.sess, s.srv, s.ln = sess, srv, ln
	s.mu.Unlock()
	go srv.Serve(tlsLn)
	go s.watch(sess.ID)
	s.DB.Exec(`INSERT INTO transfer_sessions(id,created_at,expires_at,status) VALUES(?,?,?,?)`, sess.ID, store.FormatTime(now), store.FormatTime(sess.ExpiresAt), StateWaiting)
	png, _ := qrcode.Encode(sess.URL, qrcode.Medium, 320)
	caURL := base + "/jarvis-ca.crt"
	capng, _ := qrcode.Encode(caURL, qrcode.Medium, 220)
	go cleanupPartials(set.TransferDir)
	go cleanupPartials(set.RecordingsDir)
	return &StartInfo{Session: *sess, QRPNG: base64.StdEncoding.EncodeToString(png), CAQRPNG: base64.StdEncoding.EncodeToString(capng),
		CAURL: caURL, Fingerprint: s.certs.fingerprint(), Interfaces: ifs, Port: port}, nil
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func (s *Service) checkDest(dir string) error {
	if dir == "" {
		return errors.New("choose a destination folder in Settings")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("can't use destination folder %s: %w", dir, err)
	}
	if s.Guard != nil {
		if d := s.Guard.Check(safety.ActWriteInto, filepath.Join(dir, "_probe_"), safety.Mode{Feature: "transfer", AckLevel4: true}); !d.Allowed {
			return fmt.Errorf("destination %s isn't allowed: %s", dir, d.Message)
		}
	}
	return nil
}

func (s *Service) watch(id string) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for range t.C {
		s.mu.Lock()
		sess := s.sess
		if sess == nil || sess.ID != id || sess.State == StateEnded {
			s.mu.Unlock()
			return
		}
		now := time.Now()
		reason := ""
		busy := false
		for _, u := range sess.uploads {
			if u.active > 0 {
				busy = true
			}
		}
		switch {
		case now.After(sess.ExpiresAt) && !busy:
			reason = "The session reached its time limit"
		case now.After(sess.IdleExpires) && !busy:
			reason = "The session expired after a period of inactivity"
		}
		s.mu.Unlock()
		if reason != "" {
			s.Stop(reason)
			if s.OnEvent != nil {
				s.OnEvent("ended", reason)
			}
			return
		}
	}
}

// Stop ends the session and shuts the server down.
func (s *Service) Stop(reason string) {
	s.mu.Lock()
	sess, srv := s.sess, s.srv
	if sess != nil && (sess.State != StateEnded || srv != nil) {
		if sess.State != StateEnded {
			sess.State, sess.EndReason = StateEnded, reason
		}
		for _, u := range sess.uploads {
			u.saveMeta()
			if u.f != nil {
				u.f.Close()
				u.f = nil
			}
		}
		s.DB.Exec(`UPDATE transfer_sessions SET ended_at=?, status=?, end_reason=?, client_ip=?, user_agent=? WHERE id=?`, store.Now(), StateEnded, reason, sess.ClientIP, sess.Device, sess.ID)
	}
	s.srv, s.ln = nil, nil
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		srv.Shutdown(ctx)
		cancel()
		srv.Close()
	}
}

// Status is polled by the desktop UI.
type Status struct {
	Session *Session   `json:"session"`
	Uploads []Progress `json:"uploads"`
	Shares  []Share    `json:"shares"`
	Pending []Batch    `json:"pending"`
	Running bool       `json:"running"`
}

// Progress of one upload.
type Progress struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Received int64  `json:"received"`
	Status   string `json:"status"`
	Kind     string `json:"kind"`
	Error    string `json:"error"`
}

// GetStatus returns a snapshot for the desktop.
func (s *Service) GetStatus() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Uploads: []Progress{}, Shares: []Share{}, Pending: []Batch{}}
	if s.sess == nil {
		return st
	}
	c := *s.sess
	if c.State == StateActive || c.State == StateEnded {
		c.PIN = ""
	}
	st.Session = &c
	st.Running = s.srv != nil
	for _, u := range s.sess.uploads {
		st.Uploads = append(st.Uploads, u.progress())
	}
	sort.Slice(st.Uploads, func(i, j int) bool { return st.Uploads[i].ID < st.Uploads[j].ID })
	for _, sh := range s.sess.shares {
		st.Shares = append(st.Shares, *sh)
	}
	sort.Slice(st.Shares, func(i, j int) bool { return st.Shares[i].Name < st.Shares[j].Name })
	for _, b := range s.sess.batches {
		if b.Status == "pending" {
			st.Pending = append(st.Pending, *b)
		}
	}
	return st
}

// Decide accepts or rejects a pending batch from the desktop.
func (s *Service) Decide(batchID string, accept, acceptAll bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil || s.sess.State != StateActive {
		return errors.New("no active session")
	}
	b := s.sess.batches[batchID]
	if b == nil || b.Status != "pending" {
		return errors.New("this request is no longer pending")
	}
	if accept {
		b.Status = "accepted"
		if acceptAll {
			s.sess.AcceptAll = true
		}
	} else {
		b.Status = "rejected"
	}
	return nil
}

// AddShares offers files or folders to the phone.
func (s *Service) AddShares(paths []string) ([]Share, error) {
	s.mu.Lock()
	sess := s.sess
	s.mu.Unlock()
	if sess == nil || sess.State == StateEnded {
		return nil, errors.New("start a session first")
	}
	var added []Share
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			return added, fmt.Errorf("not found: %s", p)
		}
		if s.Guard != nil {
			if v := s.Guard.Classify(p); v.Level == safety.Critical {
				return added, fmt.Errorf("%s is a protected system location and can't be shared", p)
			}
		}
		sh := &Share{ID: randToken(9), Name: fi.Name(), Path: p, IsDir: fi.IsDir(), Size: fi.Size(), Status: "ready"}
		if fi.IsDir() {
			sh.Name += ".zip"
			sh.Size = dirBytes(p)
		}
		s.mu.Lock()
		sess.shares[sh.ID] = sh
		s.mu.Unlock()
		added = append(added, *sh)
		if !fi.IsDir() {
			go func(sh *Share) {
				if sum, err := hashFile(sh.Path); err == nil {
					s.mu.Lock()
					sh.SHA256 = sum
					s.mu.Unlock()
				}
			}(sh)
		}
	}
	return added, nil
}

// RemoveShare stops offering a file.
func (s *Service) RemoveShare(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess != nil {
		delete(s.sess.shares, id)
	}
}

func dirBytes(p string) int64 {
	var n int64
	filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// ------------------------------------------------------------------ HTTP

func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

func (s *Service) handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(mobileFS, "mobile")
	files := http.FileServer(http.FS(static))
	mux.HandleFunc("GET /p/{token}", s.handlePair)
	mux.HandleFunc("GET /jarvis-ca.crt", s.handleCA)
	mux.HandleFunc("GET /api/m/state", s.handleState)
	mux.HandleFunc("POST /api/m/pin", s.handlePIN)
	mux.HandleFunc("POST /api/m/batch", s.auth(s.handleBatch))
	mux.HandleFunc("GET /api/m/batch/{id}", s.auth(s.handleBatchStatus))
	mux.HandleFunc("POST /api/m/upload/init", s.auth(s.handleUploadInit))
	mux.HandleFunc("PUT /api/m/upload/{id}/chunk/{n}", s.auth(s.handleChunk))
	mux.HandleFunc("POST /api/m/upload/{id}/complete", s.auth(s.handleComplete))
	mux.HandleFunc("GET /api/m/shares", s.auth(s.handleShares))
	mux.HandleFunc("GET /api/m/download/{id}", s.auth(s.handleDownload))
	mux.HandleFunc("POST /api/m/disconnect", s.auth(s.handleDisconnect))
	mux.HandleFunc("GET /api/m/history", s.auth(s.handleHistory))
	mux.Handle("GET /", files)
	return s.secure(mux)
}

func (s *Service) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if ip == nil || (!isPrivate(ip)) || (ip.IsLoopback() && !s.AllowLoopback) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; style-src 'self'; script-src 'self'; worker-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "microphone=(self), camera=(), geolocation=()")
		h.Set("Cache-Control", "no-store")
		s.mu.Lock()
		ended := s.sess == nil || s.sess.State == StateEnded
		s.mu.Unlock()
		if ended && strings.HasPrefix(r.URL.Path, "/api/m/") && r.URL.Path != "/api/m/state" {
			writeJSON(w, http.StatusGone, map[string]string{"error": "The session has ended. Generate a new QR code on your computer."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func eq(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func cookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

func setCookie(w http.ResponseWriter, name, val string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: val, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

func (s *Service) handlePair(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	s.mu.Lock()
	sess := s.sess
	ok := sess != nil && sess.State == StateWaiting && !sess.tokenUsed && eq(tok, sess.pairToken) && time.Now().Before(sess.ExpiresAt)
	if ok {
		sess.tokenUsed = true
		sess.State = StatePIN
		sess.preSecret = randToken(24)
		sess.ClientIP = clientIP(r).String()
		sess.Device = describeUA(r.UserAgent())
		sess.IdleExpires = time.Now().Add(5 * time.Minute)
	}
	pre := ""
	if sess != nil {
		pre = sess.preSecret
	}
	s.mu.Unlock()
	if !ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `<!doctype html><meta name=viewport content="width=device-width,initial-scale=1"><link rel=stylesheet href=/app.css><main class=card><h1>This QR code can't be used</h1><p>Each code works once and only while the session is open. On your PC, open Jarvis &rsaquo; Wireless Transfer and click <b>Generate QR code</b> again.</p></main>`)
		return
	}
	if s.OnEvent != nil {
		s.OnEvent("pairing", "A phone opened the pairing link — enter the PIN on the phone.")
	}
	setCookie(w, "jv_pre", pre)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Service) handleCA(w http.ResponseWriter, r *http.Request) {
	if s.certs == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="Jarvis-Local-CA.crt"`)
	w.Write(s.certs.derCA())
}

func (s *Service) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sess
	if sess == nil || sess.State == StateEnded {
		reason := "The session has ended."
		if sess != nil && sess.EndReason != "" {
			reason = sess.EndReason + "."
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": StateEnded, "reason": reason})
		return
	}
	pre, sc := cookie(r, "jv_pre"), cookie(r, "jv_s")
	switch {
	case sess.State == StateActive && eq(sc, sess.cookieToken):
		writeJSON(w, http.StatusOK, map[string]any{"state": StateActive, "csrf": sess.csrf, "device": sess.Device,
			"expiresAt": sess.ExpiresAt, "maxFileBytes": int64(s.Settings().TransferMaxFileGB) << 30, "chunkSize": chunkSize,
			"wavBits": s.Settings().RecordingWavBitDepth})
	case sess.State == StatePIN && eq(pre, sess.preSecret):
		writeJSON(w, http.StatusOK, map[string]any{"state": StatePIN, "attemptsLeft": maxPINFails - sess.pinFails})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"state": "unpaired"})
	}
}

const maxPINFails = 5

func (s *Service) handlePIN(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PIN string `json:"pin"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body)
	s.mu.Lock()
	sess := s.sess
	if sess == nil || sess.State != StatePIN || !eq(cookie(r, "jv_pre"), sess.preSecret) {
		s.mu.Unlock()
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Pairing isn't open. Scan the QR code on your computer again."})
		return
	}
	if !eq(strings.TrimSpace(body.PIN), sess.PIN) {
		sess.pinFails++
		left := maxPINFails - sess.pinFails
		s.mu.Unlock()
		if left <= 0 {
			s.mu.Lock()
			sess.State, sess.EndReason = StateEnded, "Too many incorrect PIN attempts"
			s.mu.Unlock()
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Too many incorrect PINs. The session was closed for safety."})
			go func() {
				time.Sleep(200 * time.Millisecond)
				s.Stop("Too many incorrect PIN attempts")
				if s.OnEvent != nil {
					s.OnEvent("ended", "Wireless Transfer was closed after too many incorrect PIN attempts.")
				}
			}()
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": fmt.Sprintf("Incorrect PIN. %d attempt(s) left.", left)})
		return
	}
	sess.State = StateActive
	sess.cookieToken, sess.csrf = randToken(32), randToken(24)
	sess.preSecret = ""
	s.touchLocked()
	ct := sess.cookieToken
	s.DB.Exec(`UPDATE transfer_sessions SET status=?, client_ip=?, user_agent=? WHERE id=?`, StateActive, sess.ClientIP, sess.Device, sess.ID)
	s.mu.Unlock()
	setCookie(w, "jv_s", ct)
	http.SetCookie(w, &http.Cookie{Name: "jv_pre", Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true})
	if s.OnEvent != nil {
		s.OnEvent("connected", "Phone connected to Jarvis.")
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": StateActive})
}

func (s *Service) touchLocked() {
	if s.sess != nil {
		idle := time.Duration(s.Settings().TransferIdleMinutes) * time.Minute
		s.sess.IdleExpires = time.Now().Add(idle)
	}
}

// auth requires the session cookie, the CSRF header for writes and the
// original client IP.
func (s *Service) auth(h func(http.ResponseWriter, *http.Request, *Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		sess := s.sess
		ok := sess != nil && sess.State == StateActive && eq(cookie(r, "jv_s"), sess.cookieToken) && clientIP(r).String() == sess.ClientIP
		if ok && r.Method != http.MethodGet && !eq(r.Header.Get("X-Jarvis-CSRF"), sess.csrf) {
			ok = false
		}
		if ok {
			s.touchLocked()
		}
		s.mu.Unlock()
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Not paired. Scan the QR code on your computer."})
			return
		}
		h(w, r, sess)
	}
}

func (s *Service) handleDisconnect(w http.ResponseWriter, r *http.Request, sess *Session) {
	writeJSON(w, http.StatusOK, map[string]string{"state": StateEnded})
	go func() {
		time.Sleep(200 * time.Millisecond)
		s.Stop("Disconnected from the phone")
		if s.OnEvent != nil {
			s.OnEvent("ended", "The phone disconnected.")
		}
	}()
}

func (s *Service) handleShares(w http.ResponseWriter, r *http.Request, sess *Session) {
	s.mu.Lock()
	out := []Share{}
	for _, sh := range sess.shares {
		out = append(out, *sh)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) handleHistory(w http.ResponseWriter, r *http.Request, sess *Session) {
	rows, err := s.DB.Query(`SELECT file_name,size,direction,status,kind,started_at FROM transfers WHERE session_id=? ORDER BY id DESC LIMIT 100`, sess.ID)
	out := []map[string]any{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var name, dir, status, kind, at string
			var size int64
			rows.Scan(&name, &size, &dir, &status, &kind, &at)
			out = append(out, map[string]any{"name": name, "size": size, "direction": dir, "status": status, "kind": kind, "at": at})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func describeUA(ua string) string {
	l := strings.ToLower(ua)
	osName := "Phone"
	switch {
	case strings.Contains(l, "android"):
		osName = "Android"
		if i := strings.Index(l, "android "); i >= 0 {
			v := l[i+8:]
			if j := strings.IndexAny(v, ";)"); j > 0 {
				osName += " " + v[:j]
			}
		}
	case strings.Contains(l, "iphone") || strings.Contains(l, "ipad"):
		osName = "iOS"
	case strings.Contains(l, "windows"):
		osName = "Windows"
	case strings.Contains(l, "mac os"):
		osName = "macOS"
	case strings.Contains(l, "linux"):
		osName = "Linux"
	}
	browser := "browser"
	switch {
	case strings.Contains(l, "samsungbrowser"):
		browser = "Samsung Internet"
	case strings.Contains(l, "edga") || strings.Contains(l, "edg/"):
		browser = "Edge"
	case strings.Contains(l, "firefox"):
		browser = "Firefox"
	case strings.Contains(l, "chrome"):
		browser = "Chrome"
	case strings.Contains(l, "safari"):
		browser = "Safari"
	}
	return osName + " · " + browser
}

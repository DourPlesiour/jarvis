package transfer

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/testutil"
)

type phone struct {
	t    *testing.T
	c    *http.Client
	base string
	csrf string
}

func newPhone(t *testing.T, base string) *phone {
	jar, _ := cookiejar.New(nil)
	return &phone{t: t, base: base, c: &http.Client{Jar: jar, Timeout: 30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}}
}

func (p *phone) do(method, path string, body any, hdr map[string]string) (int, map[string]any) {
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, p.base+path, rd)
	if p.csrf != "" {
		req.Header.Set("X-Jarvis-CSRF", p.csrf)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := p.c.Do(req)
	if err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	if len(out) == 0 {
		out["_raw"] = string(raw)
	}
	return resp.StatusCode, out
}

func newService(t *testing.T) (*Service, *testutil.Env, *config.Settings) {
	e := testutil.New(t)
	set := config.Defaults(config.Known{Downloads: e.Downloads, Music: filepath.Join(e.Home, "Music"), Documents: e.Documents}, config.ResolvePaths(filepath.Join(e.Root, "data")))
	set.TransferDir = filepath.Join(e.Downloads, "Jarvis Transfers")
	set.RecordingsDir = filepath.Join(e.Downloads, "Voice-overs")
	set.TransferPort = 0
	set.Normalize(set)
	set.TransferPort = 47999
	s := &Service{DB: e.DB, Guard: e.Guard, Settings: func() config.Settings { return set }, CertDir: filepath.Join(e.Root, "certs"),
		Label: "TEST-PC", AllowLoopback: true, ListenIP: "127.0.0.1"}
	return s, e, &set
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func chunkHash(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func pair(t *testing.T, s *Service) (*phone, *StartInfo) {
	info, err := s.Start("")
	if err != nil {
		t.Fatal(err)
	}
	u := info.Session.URL
	base := u[:strings.Index(u, "/p/")]
	ph := newPhone(t, base)
	code, _ := ph.do("GET", u[len(base):], nil, nil)
	if code != 200 { // redirected to "/" which serves index.html
		t.Fatalf("pair link status %d", code)
	}
	if code, _ := newPhone(t, base).do("GET", u[len(base):], nil, nil); code != 403 {
		t.Fatalf("QR token must be single-use, got %d", code)
	}
	if _, st := ph.do("GET", "/api/m/state", nil, nil); st["state"] != "pin" {
		t.Fatalf("expected pin state: %v", st)
	}
	if code, _ := ph.do("POST", "/api/m/pin", map[string]string{"pin": "000000x"}, nil); code != 401 {
		t.Fatalf("wrong pin should be 401, got %d", code)
	}
	if code, r := ph.do("POST", "/api/m/pin", map[string]string{"pin": info.Session.PIN}, nil); code != 200 {
		t.Fatalf("pin: %d %v", code, r)
	}
	_, st := ph.do("GET", "/api/m/state", nil, nil)
	if st["state"] != "active" || st["csrf"] == "" {
		t.Fatalf("expected active: %v", st)
	}
	ph.csrf = st["csrf"].(string)
	return ph, info
}

func uploadFile(t *testing.T, ph *phone, batchID string, idx int, data []byte, skip map[int]bool) (string, int) {
	code, init := ph.do("POST", "/api/m/upload/init", map[string]any{"batchId": batchID, "index": idx}, nil)
	if code != 200 {
		return fmt.Sprint(init["error"]), code
	}
	id := init["uploadId"].(string)
	cs := int(init["chunkSize"].(float64))
	have := map[int]bool{}
	for _, r := range init["received"].([]any) {
		have[int(r.(float64))] = true
	}
	var hashes []string
	for i := 0; i*cs < len(data) || (len(data) == 0 && i == 0); i++ {
		end := (i + 1) * cs
		if end > len(data) {
			end = len(data)
		}
		chunk := data[i*cs : end]
		hashes = append(hashes, chunkHash(chunk))
		if have[i] || skip[i] {
			continue
		}
		if code, r := ph.do("PUT", fmt.Sprintf("/api/m/upload/%s/chunk/%d", id, i), chunk, map[string]string{"X-Chunk-SHA256": chunkHash(chunk)}); code != 204 {
			t.Fatalf("chunk %d: %d %v", i, code, r)
		}
		if len(data) == 0 {
			break
		}
	}
	if len(skip) > 0 {
		return id, 0
	}
	code, done := ph.do("POST", "/api/m/upload/"+id+"/complete", map[string]string{"manifest": ManifestOf(hashes)}, nil)
	if code != 200 {
		t.Fatalf("complete: %d %v", code, done)
	}
	return done["name"].(string), 200
}

func TestFullTransferFlow(t *testing.T) {
	s, e, set := newService(t)
	defer s.Stop("test end")
	ph, info := pair(t, s)
	if info.Fingerprint == "" || info.QRPNG == "" {
		t.Fatal("missing QR or fingerprint")
	}
	// CSRF required
	saved := ph.csrf
	ph.csrf = ""
	if code, _ := ph.do("POST", "/api/m/batch", map[string]any{"files": []FileSpec{{Name: "a.txt", Size: 1}}}, nil); code != 401 {
		t.Fatalf("missing CSRF must be rejected, got %d", code)
	}
	ph.csrf = saved
	// a different client (no cookie) can't use the API
	other := newPhone(t, ph.base)
	if code, _ := other.do("GET", "/api/m/shares", nil, nil); code != 401 {
		t.Fatalf("unauthenticated access must fail, got %d", code)
	}

	big := randBytes(20*1024*1024 + 12345) // 3 chunks
	files := []FileSpec{
		{Name: "big.bin", RelPath: "Shoot/day1/big.bin", Size: int64(len(big)), LastModified: time.Now().Add(-time.Hour).UnixMilli()},
		{Name: "evil.txt", RelPath: "../../../Windows/evil.txt", Size: 4},
		{Name: "CON", RelPath: "CON", Size: 3},
	}
	code, b := ph.do("POST", "/api/m/batch", map[string]any{"files": files}, nil)
	if code != 200 || b["status"] != "pending" {
		t.Fatalf("batch should await confirmation: %d %v", code, b)
	}
	bid := b["id"].(string)
	if code, _ := ph.do("POST", "/api/m/upload/init", map[string]any{"batchId": bid, "index": 0}, nil); code != 403 {
		t.Fatalf("uploads before PC confirmation must be refused, got %d", code)
	}
	st := s.GetStatus()
	if len(st.Pending) != 1 {
		t.Fatalf("desktop should see pending batch: %+v", st)
	}
	if err := s.Decide(bid, true, true); err != nil {
		t.Fatal(err)
	}
	// interrupted upload: send chunks 0 and 2 only
	id, _ := uploadFile(t, ph, bid, 0, big, map[int]bool{1: true})
	// corrupted chunk is rejected
	chunk1 := big[chunkSize : 2*chunkSize]
	bad := append([]byte{}, chunk1...)
	bad[10] ^= 0xFF
	if code, _ := ph.do("PUT", "/api/m/upload/"+id+"/chunk/1", bad, map[string]string{"X-Chunk-SHA256": chunkHash(chunk1)}); code != 422 {
		t.Fatalf("corrupted chunk must be rejected, got %d", code)
	}
	if code, _ := ph.do("POST", "/api/m/upload/"+id+"/complete", map[string]string{"manifest": "x"}, nil); code != 409 {
		t.Fatalf("complete with missing chunk must fail, got %d", code)
	}
	// resume: init again reports chunks 0 and 2 received; finish
	name, _ := uploadFile(t, ph, bid, 0, big, nil)
	dst := filepath.Join(set.TransferDir, "Shoot", "day1", name)
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, big) {
		t.Fatalf("received file mismatch: %v", err)
	}
	// path traversal is refused; reserved names are made safe
	if msg, code := uploadFile(t, ph, bid, 1, []byte("evil"), nil); code != 400 || !strings.Contains(msg, "..") {
		t.Fatalf("path traversal must be refused: %d %s", code, msg)
	}
	if testutil.Exists(filepath.Join(e.Root, "Windows", "evil.txt")) {
		t.Fatal("file escaped the destination folder")
	}
	n2, _ := uploadFile(t, ph, bid, 2, []byte("abc"), nil)
	if n2 != "_CON" {
		t.Fatalf("reserved name not sanitised: %q", n2)
	}
	// voice recording (WAV) goes to the recordings folder with the naming pattern
	wav := makeWAV(48000, 24, 48000*2)
	code, b2 := ph.do("POST", "/api/m/batch", map[string]any{"files": []FileSpec{{Name: "rec.wav", Size: int64(len(wav)), Kind: "recording", Label: "Intro take 2"}}}, nil)
	if code != 200 || b2["status"] != "accepted" {
		t.Fatalf("accept-all should auto-accept: %v", b2)
	}
	rn, _ := uploadFile(t, ph, b2["id"].(string), 0, wav, nil)
	if !strings.HasPrefix(rn, "Voice-over ") || !strings.HasSuffix(rn, " - Intro take 2.wav") {
		t.Fatalf("recording name: %q", rn)
	}
	var dur int64
	var rate int
	e.DB.QueryRow(`SELECT duration_ms, sample_rate FROM recordings ORDER BY id DESC LIMIT 1`).Scan(&dur, &rate)
	if dur != 2000 || rate != 48000 {
		t.Fatalf("recording metadata: %d ms @ %d", dur, rate)
	}
	// PC -> phone downloads, including a ranged (resumed) request
	share := filepath.Join(e.Documents, "for-phone.pdf")
	content := randBytes(300000)
	os.WriteFile(share, content, 0o644)
	sh, err := s.AddShares([]string{share})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddShares([]string{filepath.Join(e.Windows)}); err == nil {
		t.Fatal("sharing Windows folders must be refused")
	}
	req, _ := http.NewRequest("GET", ph.base+"/api/m/download/"+sh[0].ID, nil)
	req.Header.Set("Range", "bytes=100000-")
	resp, err := ph.c.Do(req)
	if err != nil || resp.StatusCode != 206 {
		t.Fatalf("range download: %v %v", err, resp)
	}
	part, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(part, content[100000:]) {
		t.Fatal("range content mismatch")
	}
	// end session: API is closed
	s.Stop("test")
	if _, err := ph.c.Get(ph.base + "/api/m/shares"); err == nil {
		t.Fatal("server should be shut down after the session ends")
	}
	var count int
	e.DB.QueryRow(`SELECT COUNT(*) FROM transfers`).Scan(&count)
	if count < 4 {
		t.Fatalf("transfer history not recorded: %d", count)
	}
}

func TestPINLockout(t *testing.T) {
	s, _, _ := newService(t)
	defer s.Stop("x")
	info, err := s.Start("")
	if err != nil {
		t.Fatal(err)
	}
	u := info.Session.URL
	base := u[:strings.Index(u, "/p/")]
	ph := newPhone(t, base)
	ph.do("GET", u[len(base):], nil, nil)
	for i := 0; i < maxPINFails; i++ {
		ph.do("POST", "/api/m/pin", map[string]string{"pin": "x"}, nil)
	}
	if st := s.GetStatus(); st.Session.State != StateEnded {
		t.Fatalf("session must close after %d wrong PINs: %+v", maxPINFails, st.Session)
	}
}

func TestCANameConstraints(t *testing.T) {
	dir := t.TempDir()
	cs, err := loadOrCreateCA(dir, "PC")
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cs.caCert)
	ok, _ := cs.leaf([]net.IP{net.ParseIP("192.168.1.20")})
	c, _ := x509.ParseCertificate(ok.Certificate[0])
	if _, err := c.Verify(x509.VerifyOptions{Roots: pool, DNSName: "192.168.1.20"}); err != nil {
		t.Fatalf("LAN leaf should verify: %v", err)
	}
	evil, _ := cs.leaf([]net.IP{net.ParseIP("142.250.70.14")})
	c2, _ := x509.ParseCertificate(evil.Certificate[0])
	if _, err := c2.Verify(x509.VerifyOptions{Roots: pool, DNSName: "142.250.70.14"}); err == nil {
		t.Fatal("CA must not be able to vouch for public IP addresses")
	}
	// reload keeps the same CA
	cs2, _ := loadOrCreateCA(dir, "PC")
	if cs2.fingerprint() != cs.fingerprint() {
		t.Fatal("CA should persist")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "jarvis-ca.crt"))
	if blk, _ := pem.Decode(b); blk == nil {
		t.Fatal("CA file not PEM")
	}
}

func TestSanitize(t *testing.T) {
	if _, err := SanitizeRelDir("a/../../b"); err == nil {
		t.Fatal("must refuse ..")
	}
	if _, err := SanitizeRelDir("C:/Windows"); err == nil {
		t.Fatal("must refuse drive paths")
	}
	if d, _ := SanitizeRelDir("Photos/Trip:1/  "); d != filepath.Join("Photos", "Trip_1") {
		t.Fatalf("got %q", d)
	}
	for in, want := range map[string]string{"a<b>.txt": "a_b_.txt", "report. ": "report", "aux.mp3": "_aux.mp3", "": "file"} {
		if got := SanitizeName(in); got != want {
			t.Errorf("SanitizeName(%q)=%q want %q", in, got, want)
		}
	}
}

func makeWAV(rate, bits, samples int) []byte {
	bps := bits / 8
	data := make([]byte, samples*bps)
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+len(data)))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*bps))
	binary.Write(&b, binary.LittleEndian, uint16(bps))
	binary.Write(&b, binary.LittleEndian, uint16(bits))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

package api

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"jarvis/internal/app"
	"jarvis/internal/config"
)

func TestLocalAPISecurity(t *testing.T) {
	t.Setenv("JARVIS_FAKE_HOME", t.TempDir())
	a, err := app.New(config.ResolvePaths(filepath.Join(t.TempDir(), "data")))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s := New(a)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	base := "http://" + s.Addr
	do := func(path, token, host string) (int, string) {
		req, _ := http.NewRequest("GET", base+path, nil)
		if token != "" {
			req.Header.Set("X-Jarvis-Token", token)
		}
		if host != "" {
			req.Host = host
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if c, _ := do("/api/bootstrap", "", ""); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	if c, _ := do("/api/bootstrap", strings.Repeat("0", 64), ""); c != 401 {
		t.Fatalf("wrong token: %d", c)
	}
	if c, _ := do("/api/bootstrap", s.Token, "evil.example:80"); c != 403 {
		t.Fatalf("DNS-rebinding host must be refused: %d", c)
	}
	if c, body := do("/api/bootstrap", s.Token, ""); c != 200 || !strings.Contains(body, `"app":"Jarvis"`) {
		t.Fatalf("bootstrap: %d %s", c, body)
	}
	if c, body := do("/", "", ""); c != 200 || !strings.Contains(body, "Jarvis") {
		t.Fatalf("UI not served: %d", c)
	}
	if c, _ := do("/api/history", s.Token, ""); c != 200 {
		t.Fatalf("history: %d", c)
	}
}

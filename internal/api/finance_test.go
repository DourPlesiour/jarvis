package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"jarvis/internal/app"
	"jarvis/internal/config"
)

func TestFinanceAPI(t *testing.T) {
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
	call := func(method, path string, body any) (int, map[string]any, []byte) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, "http://"+s.Addr+path, rd)
		req.Header.Set("X-Jarvis-Token", s.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var m map[string]any
		json.Unmarshal(raw, &m)
		return resp.StatusCode, m, raw
	}
	// seed a rate so conversions work offline in the test
	a.DB.Exec(`INSERT INTO fin_rates(fetched_at,source,usd_bdt,usd_aud) VALUES(strftime('%Y-%m-%dT%H:%M:%fZ','now'),'test','120','1.5')`)
	c, acc, _ := call("POST", "/api/finance/accounts", map[string]any{"env": "business", "name": "Payoneer", "currency": "USD", "opening": "100"})
	if c != 200 || acc["balance"] != "100.00" {
		t.Fatalf("account: %d %v", c, acc)
	}
	accID := acc["id"]
	tx := map[string]any{"env": "business", "kind": "expense", "title": "Canva Pro", "accountId": accID, "amount": "12.99", "currency": "USD", "date": "2026-11-01"}
	if c, _, raw := call("POST", "/api/finance/transactions", tx); c != 200 {
		t.Fatalf("expense: %d %s", c, raw)
	}
	c, dup, _ := call("POST", "/api/finance/transactions", tx)
	if c != 409 || dup["code"] != "duplicate" || dup["confirm"] != true {
		t.Fatalf("duplicate must be 409 with confirm: %d %v", c, dup)
	}
	if c, m, _ := call("POST", "/api/finance/transactions", map[string]any{"kind": "expense", "title": "x", "accountId": accID, "amount": "abc", "currency": "USD"}); c != 400 {
		t.Fatalf("bad amount must be 400: %d %v", c, m)
	}
	c, inv, raw := call("POST", "/api/finance/invoices", map[string]any{"customerName": "Initech", "currency": "USD", "lines": []map[string]any{{"description": "Editing", "qty": "2", "unitPrice": "250"}}})
	if c != 200 || inv["number"] != "INV-0001" {
		t.Fatalf("invoice: %d %s", c, raw)
	}
	invID := int(inv["id"].(float64))
	call("POST", "/api/finance/invoices/"+itoa(invID)+"/send", nil)
	c, pay, raw := call("POST", "/api/finance/invoices/"+itoa(invID)+"/payments", map[string]any{"amount": "500", "accountId": accID, "clientRef": "abc"})
	if c != 200 || pay["invoiceNumber"] != "INV-0001" {
		t.Fatalf("payment: %d %s", c, raw)
	}
	c, _, pdf := call("GET", "/api/finance/invoices/"+itoa(invID)+"/pdf", nil)
	if c != 200 || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("pdf: %d", c)
	}
	for _, f := range []string{"csv", "xlsx", "pdf"} {
		c, _, body := call("GET", "/api/finance/reports/pnl/export?env=business&format="+f, nil)
		if c != 200 || len(body) < 50 {
			t.Fatalf("export %s: %d", f, c)
		}
	}
	c, d, _ := call("GET", "/api/finance/dashboard?env=business&from=2026-01-01&to=2026-12-31&currency=USD", nil)
	if c != 200 || len(d["kpis"].([]any)) != 6 {
		t.Fatalf("dashboard: %d %v", c, d["kpis"])
	}
	// Ctrl+K search includes finance while unlocked
	_, _, sr := call("GET", "/api/search?q=initech", nil)
	if !strings.Contains(string(sr), "finance/invoices?open=") {
		t.Fatalf("global search: %s", sr)
	}
	// PIN lock blocks finance endpoints (and finance search results) until unlocked
	c, set, _ := call("POST", "/api/finance/lock/set", map[string]any{"pin": "4321"})
	if c != 200 || set["recoveryCode"] == "" {
		t.Fatalf("set pin: %d %v", c, set)
	}
	call("POST", "/api/finance/lock/lock", nil)
	if c, m, _ := call("GET", "/api/finance/accounts", nil); c != 423 || m["locked"] != true {
		t.Fatalf("locked accounts: %d", c)
	}
	if c, _, _ := call("GET", "/api/finance/invoices/"+itoa(invID)+"/pdf", nil); c != 423 {
		t.Fatalf("locked pdf: %d", c)
	}
	if _, _, sr := call("GET", "/api/search?q=initech", nil); strings.Contains(string(sr), "Initech") {
		t.Fatal("finance results leaked into search while locked")
	}
	if c, _, _ := call("POST", "/api/finance/lock/unlock", map[string]any{"pin": "1111"}); c != 400 {
		t.Fatalf("wrong pin: %d", c)
	}
	if c, _, _ := call("POST", "/api/finance/lock/unlock", map[string]any{"pin": "4321"}); c != 200 {
		t.Fatalf("unlock: %d", c)
	}
	if c, _, _ := call("GET", "/api/finance/accounts", nil); c != 200 {
		t.Fatalf("after unlock: %d", c)
	}
	// existing modules still answer
	for _, p := range []string{"/api/bootstrap", "/api/dashboard", "/api/history", "/api/launcher", "/api/backup", "/api/settings", "/api/safety"} {
		if c, _, raw := call("GET", p, nil); c != 200 {
			t.Fatalf("%s: %d %s", p, c, raw)
		}
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

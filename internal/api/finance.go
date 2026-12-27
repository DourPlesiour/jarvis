package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"jarvis/internal/finance"
	"jarvis/internal/jobs"
	"jarvis/internal/winx"
	"jarvis/internal/work"
)

// Finance routes. Every endpoint except the lock endpoints is refused with
// 423 while the optional Finance PIN lock is engaged.

type finHandler func(w http.ResponseWriter, r *http.Request) (any, error)

func (s *Server) fh(open bool, fn finHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				s.A.Log.Printf("panic in %s: %v\n%s", r.URL.Path, p, debug.Stack())
				writeJSON(w, 500, map[string]string{"error": fmt.Sprintf("Internal error: %v", p)})
			}
		}()
		f := s.A.Finance
		if f == nil {
			writeJSON(w, 503, map[string]string{"error": "Finance isn't ready yet"})
			return
		}
		if !open && !f.Unlocked() {
			writeJSON(w, 423, map[string]any{"error": "Finance is locked", "locked": true})
			return
		}
		v, err := fn(w, r)
		if err != nil {
			var dup *finance.DuplicateError
			var he *httpError
			switch {
			case errors.As(err, &dup):
				writeJSON(w, 409, map[string]any{"error": dup.Msg, "code": dup.Code, "match": dup.Match, "confirm": true})
			case finance.IsUserError(err), errors.As(err, new(*work.Error)):
				writeJSON(w, 400, map[string]string{"error": err.Error()})
			case errors.As(err, &he):
				writeJSON(w, he.code, map[string]string{"error": he.msg})
			case errors.Is(err, winx.ErrCancelled):
				writeJSON(w, 200, map[string]any{"cancelled": true})
			case errors.Is(err, winx.ErrUnsupported):
				writeJSON(w, 501, map[string]string{"error": err.Error()})
			default:
				s.A.Log.Printf("finance %s %s: %v", r.Method, r.URL.Path, err)
				writeJSON(w, 500, map[string]string{"error": err.Error()})
			}
			return
		}
		if v == errWritten {
			return
		}
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		writeJSON(w, 200, v)
	}
}

// errWritten signals that the handler already wrote the response (downloads).
var errWritten = &struct{ x int }{1}

func qs(r *http.Request, k string) string { return strings.TrimSpace(r.URL.Query().Get(k)) }
func qi(r *http.Request, k string) int64 {
	n, _ := strconv.ParseInt(qs(r, k), 10, 64)
	return n
}

func sendFile(w http.ResponseWriter, name, ctype string, body []byte, inline bool) {
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	ascii := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, disp, ascii, url.PathEscape(name)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Write(body)
}

func txFilterFrom(r *http.Request) finance.TxFilter {
	limit, _ := strconv.Atoi(qs(r, "limit"))
	off, _ := strconv.Atoi(qs(r, "offset"))
	return finance.TxFilter{Env: qs(r, "env"), Kind: qs(r, "kind"), AccountID: qi(r, "account"), CategoryID: qi(r, "category"), ContactID: qi(r, "contact"),
		InvoiceID: qi(r, "invoice"), From: qs(r, "from"), To: qs(r, "to"), Currency: qs(r, "currency"), Query: qs(r, "q"), Trash: qs(r, "trash") == "1",
		Sort: qs(r, "sort"), Desc: qs(r, "desc") == "1", Limit: limit, Offset: off}
}

func reportParamsFrom(r *http.Request) finance.ReportParams {
	return finance.ReportParams{Env: qs(r, "env"), Currency: qs(r, "currency"), From: qs(r, "from"), To: qs(r, "to"), Group: qs(r, "group")}
}

func (s *Server) financeRoutes(mux *http.ServeMux) {
	F := func(pattern string, fn finHandler) { mux.HandleFunc(pattern, s.fh(false, fn)) }
	open := func(pattern string, fn finHandler) { mux.HandleFunc(pattern, s.fh(true, fn)) }
	fin := func() *finance.Service { return s.A.Finance }
	id := idParam

	// ---- lock (always reachable)
	open("GET /api/finance/lock", func(w http.ResponseWriter, r *http.Request) (any, error) { return fin().LockStatus(), nil })
	open("POST /api/finance/lock/unlock", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ PIN string }
		decode(r, &b)
		if err := fin().Unlock(b.PIN); err != nil {
			return nil, err
		}
		return fin().LockStatus(), nil
	})
	open("POST /api/finance/lock/lock", func(w http.ResponseWriter, r *http.Request) (any, error) {
		fin().Lock()
		return fin().LockStatus(), nil
	})
	open("POST /api/finance/lock/reset", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Code, PIN string }
		decode(r, &b)
		code, err := fin().ResetPIN(b.Code, b.PIN)
		return map[string]string{"recoveryCode": code}, err
	})
	F("POST /api/finance/lock/set", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Current, PIN string }
		decode(r, &b)
		code, err := fin().SetPIN(b.Current, b.PIN)
		return map[string]string{"recoveryCode": code}, err
	})
	F("POST /api/finance/lock/remove", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ PIN string }
		decode(r, &b)
		return nil, fin().RemovePIN(b.PIN)
	})

	// ---- meta & settings
	F("GET /api/finance/meta", func(w http.ResponseWriter, r *http.Request) (any, error) {
		cats, err := fin().Categories("", "")
		if err != nil {
			return nil, err
		}
		accs, err := fin().Accounts(finance.All, "", true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"currencies": finance.CurrencyInfos, "accountTypes": finance.AccountTypes, "settings": fin().PublicSettings(),
			"lock": fin().LockStatus(), "rates": fin().RatesInfo(), "reports": finance.ReportList, "categories": cats, "accounts": accs,
			"today": fin().Today(), "nextInvoiceNumber": fin().PeekInvoiceNumber(), "outputDir": fin().OutputDir(), "attachmentDir": fin().AttachmentDir(),
			"missingConversions": fin().MissingConversions()}, nil
	})
	F("GET /api/finance/settings", func(w http.ResponseWriter, r *http.Request) (any, error) { return fin().PublicSettings(), nil })
	F("PUT /api/finance/settings", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in finance.Settings
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if _, err := fin().SaveSettings(in); err != nil {
			return nil, err
		}
		return fin().PublicSettings(), nil
	})
	F("POST /api/finance/settings/counter", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Next int64 }
		decode(r, &b)
		if err := fin().SetInvoiceCounter(b.Next); err != nil {
			return nil, err
		}
		return map[string]string{"next": fin().PeekInvoiceNumber()}, nil
	})

	// ---- rates
	F("GET /api/finance/rates", func(w http.ResponseWriter, r *http.Request) (any, error) {
		h, _ := fin().RateHistory(60)
		info := fin().RatesInfo()
		info["history"] = h
		return info, nil
	})
	F("POST /api/finance/rates/refresh", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		if _, err := fin().RefreshRates(ctx); err != nil {
			return nil, &httpError{502, err.Error() + ". Jarvis keeps using the last saved rates."}
		}
		return fin().RatesInfo(), nil
	})
	F("POST /api/finance/rates/fix", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var f finance.FX
		decode(r, &f)
		n, err := fin().FixMissingConversions(f)
		return map[string]int{"fixed": n}, err
	})

	// ---- dashboard, upcoming, search, audit
	F("GET /api/finance/dashboard", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Dashboard(qs(r, "env"), qs(r, "from"), qs(r, "to"), qs(r, "currency"))
	})
	F("GET /api/finance/upcoming", func(w http.ResponseWriter, r *http.Request) (any, error) {
		days, _ := strconv.Atoi(qs(r, "days"))
		if days <= 0 {
			days = 30
		}
		return fin().UpcomingItems(qs(r, "env"), days)
	})
	F("GET /api/finance/search", func(w http.ResponseWriter, r *http.Request) (any, error) { return fin().Search(qs(r, "q"), 60), nil })
	F("GET /api/finance/audit", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Audit(qs(r, "entity"), qi(r, "id"), int(qi(r, "limit")))
	})

	// ---- accounts
	F("GET /api/finance/accounts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Accounts(qs(r, "env"), qs(r, "asOf"), qs(r, "archived") == "1")
	})
	F("POST /api/finance/accounts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var a finance.Account
		if err := decode(r, &a); err != nil {
			return nil, err
		}
		return fin().SaveAccount(a)
	})
	F("DELETE /api/finance/accounts/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteAccount(id(r)) })

	// ---- categories
	F("GET /api/finance/categories", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Categories(qs(r, "env"), qs(r, "kind"))
	})
	F("POST /api/finance/categories", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var c finance.Category
		if err := decode(r, &c); err != nil {
			return nil, err
		}
		return fin().SaveCategory(c)
	})
	F("DELETE /api/finance/categories/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteCategory(id(r)) })

	// ---- contacts
	F("GET /api/finance/contacts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Contacts(qs(r, "env"), qs(r, "kind"), qs(r, "q"), qs(r, "archived") == "1")
	})
	F("GET /api/finance/contacts/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		c, err := fin().Contact(id(r))
		if err != nil {
			return nil, err
		}
		invs, _ := fin().Invoices(finance.InvoiceFilter{CustomerID: c.ID})
		txs, _ := fin().ListTransactions(finance.TxFilter{ContactID: c.ID, Limit: 300})
		bills := []finance.Bill{}
		if c.Kind == "vendor" {
			all, _ := fin().Bills(c.Env, "", "")
			for _, b := range all {
				if b.VendorID == c.ID {
					bills = append(bills, b)
				}
			}
		}
		return map[string]any{"contact": c, "invoices": invs, "transactions": txs.Rows, "bills": bills}, nil
	})
	F("POST /api/finance/contacts", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var c finance.Contact
		if err := decode(r, &c); err != nil {
			return nil, err
		}
		return fin().SaveContact(c)
	})
	F("DELETE /api/finance/contacts/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteContact(id(r)) })

	// ---- transactions
	F("GET /api/finance/transactions", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().ListTransactions(txFilterFrom(r))
	})
	F("GET /api/finance/transactions/export", func(w http.ResponseWriter, r *http.Request) (any, error) {
		f := txFilterFrom(r)
		format := qs(r, "format")
		var buf bytes.Buffer
		if err := fin().TransactionsExport(&buf, f, format); err != nil {
			return nil, err
		}
		ext, ct := exportType(format)
		sendFile(w, "Jarvis transactions "+fin().Today()+ext, ct, buf.Bytes(), false)
		return errWritten, nil
	})
	F("GET /api/finance/transactions/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		t, err := fin().Transaction(id(r))
		if err != nil {
			return nil, err
		}
		att, _ := fin().Attachments("transaction", t.ID)
		aud, _ := fin().Audit("transaction", t.ID, 50)
		return map[string]any{"transaction": t, "attachments": att, "audit": aud}, nil
	})
	F("POST /api/finance/transactions", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in finance.TxInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return fin().SaveTransaction(in)
	})
	F("DELETE /api/finance/transactions/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, fin().DeleteTransaction(id(r))
	})
	F("POST /api/finance/transactions/{id}/restore", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, fin().RestoreTransaction(id(r))
	})
	F("POST /api/finance/trash/purge", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Days    int
			Confirm string
		}
		decode(r, &b)
		if strings.TrimSpace(strings.ToUpper(b.Confirm)) != "DELETE" {
			return nil, bad("type DELETE to confirm")
		}
		n, err := fin().PurgeTrash(b.Days)
		return map[string]int{"purged": n}, err
	})

	// ---- transfers
	F("GET /api/finance/transfers", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Transfers(qs(r, "env"), qs(r, "from"), qs(r, "to"), int(qi(r, "limit")))
	})
	F("POST /api/finance/transfers", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in finance.TransferInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return fin().CreateTransfer(in)
	})
	F("DELETE /api/finance/transfers/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteTransfer(id(r)) })

	// ---- invoices
	F("GET /api/finance/invoices", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Invoices(finance.InvoiceFilter{Status: qs(r, "status"), CustomerID: qi(r, "customer"), Currency: qs(r, "currency"), From: qs(r, "from"), To: qs(r, "to"), Query: qs(r, "q")})
	})
	F("GET /api/finance/invoices/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		v, err := fin().Invoice(id(r))
		if err != nil {
			return nil, err
		}
		att, _ := fin().Attachments("invoice", v.ID)
		aud, _ := fin().Audit("invoice", v.ID, 100)
		return map[string]any{"invoice": v, "attachments": att, "audit": aud}, nil
	})
	F("POST /api/finance/invoices", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in finance.InvoiceInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return fin().SaveInvoice(in)
	})
	F("POST /api/finance/invoices/preview", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in finance.InvoiceInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return fin().PreviewTotals(in)
	})
	F("POST /api/finance/invoices/{id}/send", func(w http.ResponseWriter, r *http.Request) (any, error) { return fin().MarkSent(id(r)) })
	F("POST /api/finance/invoices/{id}/cancel", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Reason string }
		decode(r, &b)
		return fin().CancelInvoice(id(r), b.Reason)
	})
	F("POST /api/finance/invoices/{id}/duplicate", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().DuplicateInvoice(id(r))
	})
	F("DELETE /api/finance/invoices/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, fin().DeleteInvoice(id(r), qs(r, "payments") == "delete")
	})
	F("POST /api/finance/invoices/{id}/payments", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var p finance.PaymentInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return fin().RecordInvoicePayment(id(r), p)
	})
	F("GET /api/finance/invoices/{id}/pdf", func(w http.ResponseWriter, r *http.Request) (any, error) {
		v, err := fin().Invoice(id(r))
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := fin().InvoicePDF(&buf, v); err != nil {
			return nil, err
		}
		sendFile(w, v.Number+" - "+v.CustomerName+".pdf", "application/pdf", buf.Bytes(), qs(r, "inline") == "1")
		return errWritten, nil
	})
	F("POST /api/finance/invoices/{id}/save-pdf", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Open, Print bool }
		decode(r, &b)
		p, err := fin().SaveInvoicePDF(id(r))
		if err != nil {
			return nil, err
		}
		out := map[string]any{"path": p}
		if b.Open || b.Print {
			verb := ""
			if b.Print {
				verb = "print"
			}
			if err := openOutput(p, verb); err != nil {
				out["openError"] = err.Error()
			}
		}
		return out, nil
	})

	// ---- bills
	F("GET /api/finance/bills", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Bills(qs(r, "env"), qs(r, "status"), qs(r, "q"))
	})
	F("GET /api/finance/bills/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		b, err := fin().Bill(id(r))
		if err != nil {
			return nil, err
		}
		att, _ := fin().Attachments("bill", b.ID)
		return map[string]any{"bill": b, "attachments": att}, nil
	})
	F("POST /api/finance/bills", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b finance.Bill
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return fin().SaveBill(b)
	})
	F("POST /api/finance/bills/{id}/pay", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var p finance.PaymentInput
		if err := decode(r, &p); err != nil {
			return nil, err
		}
		return fin().PayBill(id(r), p)
	})
	F("POST /api/finance/bills/{id}/cancel", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().CancelBill(id(r)) })
	F("DELETE /api/finance/bills/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteBill(id(r)) })

	// ---- recurring & budgets
	F("GET /api/finance/recurring", func(w http.ResponseWriter, r *http.Request) (any, error) { return fin().RecurringList(qs(r, "env")) })
	F("POST /api/finance/recurring", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var rc finance.Recurring
		if err := decode(r, &rc); err != nil {
			return nil, err
		}
		return fin().SaveRecurring(rc)
	})
	F("DELETE /api/finance/recurring/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteRecurring(id(r)) })
	F("POST /api/finance/recurring/{id}/post", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Date      string
			Amount    finance.Amount
			AccountID int64
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return fin().PostOccurrence(id(r), b.Date, b.Amount, b.AccountID)
	})
	F("POST /api/finance/recurring/{id}/skip", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Date string }
		decode(r, &b)
		return nil, fin().SkipOccurrence(id(r), b.Date)
	})
	F("GET /api/finance/budgets", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Budgets(qs(r, "env"), qs(r, "ref"))
	})
	F("POST /api/finance/budgets", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b finance.Budget
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return fin().SaveBudget(b)
	})
	F("DELETE /api/finance/budgets/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, fin().DeleteBudget(id(r)) })

	// ---- reports
	F("GET /api/finance/pro", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := reportParamsFrom(r)
		return fin().Pro(p)
	})
	F("GET /api/finance/pro/check", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().BookCheck(reportParamsFrom(r))
	})
	F("GET /api/finance/reports/{rid}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().GenerateReport(r.PathValue("rid"), reportParamsFrom(r))
	})
	F("GET /api/finance/reports/{rid}/export", func(w http.ResponseWriter, r *http.Request) (any, error) {
		rep, err := fin().GenerateReport(r.PathValue("rid"), reportParamsFrom(r))
		if err != nil {
			return nil, err
		}
		format := qs(r, "format")
		var buf bytes.Buffer
		switch format {
		case "xlsx":
			err = finance.ReportXLSX(&buf, rep)
		case "pdf":
			err = fin().ReportPDF(&buf, rep)
		default:
			format = "csv"
			err = finance.ReportCSV(&buf, rep)
		}
		if err != nil {
			return nil, err
		}
		ext, ct := exportType(format)
		name := rep.Title
		if i := strings.Index(name, " ("); i > 0 {
			name = name[:i]
		}
		sendFile(w, "Jarvis "+name+" "+fin().Today()+ext, ct, buf.Bytes(), false)
		return errWritten, nil
	})

	// ---- attachments
	F("GET /api/finance/attachments", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().Attachments(qs(r, "owner"), qi(r, "id"))
	})
	F("POST /api/finance/attachments", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return fin().AddAttachment(qs(r, "owner"), qi(r, "id"), qs(r, "name"), io.LimitReader(r.Body, finance.MaxAttachment+1))
	})
	F("GET /api/finance/attachments/{id}/raw", func(w http.ResponseWriter, r *http.Request) (any, error) {
		a, p, err := fin().AttachmentFile(id(r))
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, &httpError{404, "the file is missing from " + filepath.Dir(p)}
		}
		// images may be shown inline; anything else downloads (never executed)
		sendFile(w, a.FileName, a.Mime, b, strings.HasPrefix(a.Mime, "image/") || a.Mime == "application/pdf")
		return errWritten, nil
	})
	F("DELETE /api/finance/attachments/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, fin().RemoveAttachment(id(r))
	})

	// ---- backups
	F("GET /api/finance/backups", func(w http.ResponseWriter, r *http.Request) (any, error) {
		list, err := fin().Backups()
		return map[string]any{"backups": list, "dir": fin().Settings().BackupDir, "lastAuto": fin().LastAutoBackup()}, err
	})
	F("POST /api/finance/backups", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.startJob("finance-backup", "Backing up Finance", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			rep.Message("Copying the finance database and attachments…")
			return fin().CreateBackup(ctx, false, "Manual backup")
		})
	})
	F("POST /api/finance/backups/{id}/verify", func(w http.ResponseWriter, r *http.Request) (any, error) { return fin().VerifyBackup(id(r)) })
	F("POST /api/finance/backups/{id}/restore", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Confirm string }
		decode(r, &b)
		if strings.ToUpper(strings.TrimSpace(b.Confirm)) != "RESTORE" {
			return nil, bad("type RESTORE to confirm")
		}
		rec, err := fin().BackupRecord(id(r))
		if err != nil {
			return nil, err
		}
		return s.startJob("finance-restore", "Restoring Finance data", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return fin().RestoreBackup(ctx, rec.Path)
		})
	})
	F("POST /api/finance/backups/restore-file", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path, Confirm string }
		decode(r, &b)
		if strings.ToUpper(strings.TrimSpace(b.Confirm)) != "RESTORE" {
			return nil, bad("type RESTORE to confirm")
		}
		return s.startJob("finance-restore", "Restoring Finance data", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return fin().RestoreBackup(ctx, b.Path)
		})
	})
	F("POST /api/finance/backups/verify-file", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		decode(r, &b)
		m, err := finance.VerifyBackupFile(b.Path, s.A.Paths.TempDir)
		if err != nil {
			return nil, bad("%v", err)
		}
		return m, nil
	})
	F("DELETE /api/finance/backups/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, fin().ForgetBackup(id(r), qs(r, "file") == "1")
	})
	F("POST /api/finance/export-db", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		decode(r, &b)
		p := b.Path
		if p == "" {
			var err error
			p, err = winx.SaveFile(s.owner(), "Export the Finance database", "Jarvis Finance "+fin().Today()+".db", []winx.Filter{{Name: "SQLite database", Pattern: "*.db"}})
			if errors.Is(err, winx.ErrUnsupported) {
				p = filepath.Join(fin().OutputDir(), "Exports", "Jarvis Finance "+time.Now().Format("2006-01-02_150405")+".db")
			} else if err != nil {
				return nil, err
			}
		}
		if err := fin().ExportDatabase(p); err != nil {
			return nil, err
		}
		return map[string]string{"path": p}, nil
	})
}

func exportType(format string) (string, string) {
	switch format {
	case "xlsx":
		return ".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "pdf":
		return ".pdf", "application/pdf"
	}
	return ".csv", "text/csv; charset=utf-8"
}

// openOutput opens a PDF Jarvis just generated in the PC's PDF app (where it
// can be printed). Only files inside the Finance output folder are opened.
func openOutput(p, _ string) error {
	return winx.ShellOpen(p, "", "")
}

func financeSearch(s *Server, q string) []map[string]any {
	f := s.A.Finance
	out := []map[string]any{}
	if f == nil || !f.Unlocked() {
		return out
	}
	for _, h := range f.Search(q, 15) {
		page := map[string]string{"invoice": "finance/invoices", "transaction": "finance/transactions", "contact": "finance/contacts", "bill": "finance/bills"}[h.Kind]
		out = append(out, map[string]any{"kind": h.Kind, "title": h.Title, "detail": h.Detail, "page": page + "?open=" + strconv.FormatInt(h.ID, 10), "id": h.ID})
	}
	return out
}

var _ = json.Marshal

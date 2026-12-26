package finance

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jarvis/internal/store"
)

type env struct {
	t   *testing.T
	s   *Service
	dir string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "jarvis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := New(db, dir, filepath.Join(dir, "Documents"), nil)
	fixed := time.Date(2026, 11, 20, 10, 0, 0, 0, time.Local)
	s.Now = func() time.Time { return fixed }
	return &env{t: t, s: s, dir: dir}
}

func (e *env) rates(bdt, aud string) {
	e.t.Helper()
	if _, err := e.s.DB.Exec(`INSERT INTO fin_rates(fetched_at,source,usd_bdt,usd_aud) VALUES(?,?,?,?)`, store.Now(), "test", bdt, aud); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) acc(envName, name, cur string, opening string) *Account {
	e.t.Helper()
	o, _ := ParseAmount(opening)
	a, err := e.s.SaveAccount(Account{Env: envName, Name: name, Type: "bank", Currency: cur, Opening: Amount(o), OpeningDate: "2026-01-01"})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func amt(s string) Amount { v, _ := ParseAmount(s); return Amount(v) }

// ok returns v or fails the test (by panic, which the test runner reports with a stack).
func ok[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMoneyParsingAndFormatting(t *testing.T) {
	cases := map[string]int64{"1,234.56": 123456, "10": 1000, "0.5": 50, "৳ 1,000": 100000, "$12.30": 1230, "A$5": 500, "-3.10": -310, "10.500": 1050}
	for in, want := range cases {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1.234", "abc", "1.2.3", "99999999999999"} {
		if _, err := ParseAmount(bad); err == nil {
			t.Errorf("ParseAmount(%q) should fail", bad)
		}
	}
	if FormatMoney(123456789, BDT) != "৳ 1,234,567.89" || FormatMoney(-500, USD) != "-$ 5.00" || FormatMoney(5, AUD) != "A$ 0.05" {
		t.Fatal(FormatMoney(123456789, BDT), FormatMoney(-500, USD), FormatMoney(5, AUD))
	}
	f := FX{USDBDT: "122.5", USDAUD: "1.53"}
	if v, _ := f.Convert(10000, USD, BDT); v != 1225000 {
		t.Fatal("USD→BDT", v)
	}
	if v, _ := f.Convert(1225000, BDT, USD); v != 10000 {
		t.Fatal("BDT→USD", v)
	}
	if v, _ := f.Convert(10000, AUD, BDT); v != 800654 { // 100 AUD = 100/1.53*122.5 = 8006.535…
		t.Fatal("AUD→BDT", v)
	}
	// round half away from zero
	if MulRound(5, newRat(1, 2)) != 3 || MulRound(-5, newRat(1, 2)) != -3 {
		t.Fatal("rounding")
	}
}

func TestInvoiceTotalsPaymentsAndDuplicates(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	bank := e.acc(Business, "Business USD", USD, "0")
	inv := ok(e.s.SaveInvoice(InvoiceInput{CustomerName: "Acme Pty Ltd", CustomerEmail: "ap@acme.example", SaveCustomer: true, Currency: USD,
		IssueDate: "2026-11-01", DueDate: "2026-11-15", TaxLabel: "VAT", TaxRate: "10", DiscountType: "percent", DiscountValue: "5",
		Lines: []LineInput{{Description: "Video editing", Qty: "3", UnitPrice: amt("150"), Discount: "10"}, {Description: "Captions (SRT)", Qty: "1.5", UnitPrice: amt("40")}, {}}}))
	// lines: 3×150=450 −10% = 405; 1.5×40 = 60 → subtotal 510, line disc 45, after 465; −5% = 23.25 → 441.75; VAT 10% = 44.175 → 44.18; total 485.93
	tt := inv.Totals
	if tt.Subtotal != amt("510") || tt.LineDiscount != amt("45") || tt.Discount != amt("23.25") || tt.Tax != amt("44.18") || tt.Total != amt("485.93") {
		t.Fatalf("totals wrong: %+v", tt)
	}
	if inv.Number != "INV-0001" || inv.Status != "draft" || len(inv.Lines) != 2 || inv.CustomerID == 0 {
		t.Fatalf("invoice: %s %s lines=%d cust=%d", inv.Number, inv.Status, len(inv.Lines), inv.CustomerID)
	}
	if _, err := e.s.RecordInvoicePayment(inv.ID, PaymentInput{Date: "2026-11-05", Amount: amt("100"), AccountID: bank.ID}); err == nil {
		t.Fatal("payment on a draft must be refused")
	}
	inv = ok(e.s.MarkSent(inv.ID))
	if inv.Status != "overdue" { // due 15 Nov, "today" is 20 Nov
		t.Fatalf("expected overdue, got %s", inv.Status)
	}
	// PDF
	var pdf bytes.Buffer
	if err := e.s.InvoicePDF(&pdf, inv); err != nil || !bytes.HasPrefix(pdf.Bytes(), []byte("%PDF")) || pdf.Len() < 5000 {
		t.Fatalf("invoice pdf: %v (%d bytes)", err, pdf.Len())
	}
	// partial payment, idempotent by clientRef
	p1 := ok(e.s.RecordInvoicePayment(inv.ID, PaymentInput{Date: "2026-11-10", Amount: amt("200"), AccountID: bank.ID, ClientRef: "pay-1"}))
	p1again := ok(e.s.RecordInvoicePayment(inv.ID, PaymentInput{Date: "2026-11-10", Amount: amt("200"), AccountID: bank.ID, ClientRef: "pay-1"}))
	if p1.ID != p1again.ID {
		t.Fatal("same clientRef must not create a second payment")
	}
	inv = ok(e.s.Invoice(inv.ID))
	if inv.Paid != amt("200") || inv.Outstanding != amt("285.93") || len(inv.Payments) != 1 {
		t.Fatalf("after partial: paid %d out %d payments %d", inv.Paid, inv.Outstanding, len(inv.Payments))
	}
	if p1.Kind != "income" || p1.InvoiceID != inv.ID || p1.ContactID != inv.CustomerID || p1.CategoryName != "Service Income" {
		t.Fatalf("payment transaction: %+v", p1)
	}
	// overpayment refused
	if _, err := e.s.RecordInvoicePayment(inv.ID, PaymentInput{Date: "2026-11-12", Amount: amt("300"), AccountID: bank.ID}); err == nil || !strings.Contains(err.Error(), "outstanding") {
		t.Fatalf("overpayment must be refused: %v", err)
	}
	// wrong currency refused
	if _, err := e.s.SaveTransaction(TxInput{Kind: "income", Title: "x", AccountID: bank.ID, Amount: amt("1"), Currency: BDT, InvoiceID: inv.ID}); err == nil {
		t.Fatal("payment in another currency than the invoice must be refused")
	}
	// manual income that looks like the invoice payment → warning
	_, err := e.s.SaveTransaction(TxInput{Env: Business, Kind: "income", Title: "Acme transfer", Date: "2026-11-18", AccountID: bank.ID, Amount: amt("285.93"), Currency: USD, ContactID: inv.CustomerID})
	var dup *DuplicateError
	if !errors.As(err, &dup) || dup.Code != "invoice_payment" {
		t.Fatalf("expected invoice_payment warning, got %v", err)
	}
	// full payment
	ok(e.s.RecordInvoicePayment(inv.ID, PaymentInput{Date: "2026-11-18", Amount: amt("285.93"), AccountID: bank.ID}))
	inv = ok(e.s.Invoice(inv.ID))
	if inv.Status != "paid" || inv.Outstanding != 0 {
		t.Fatalf("expected paid: %s %d", inv.Status, inv.Outstanding)
	}
	// income totals count each payment once; invoice itself is not income
	list := ok(e.s.ListTransactions(TxFilter{Env: Business, Kind: "income"}))
	if list.Total != 2 || list.Sums["income"] != int64(amt("485.93")) {
		t.Fatalf("income: %d entries, sum %d", list.Total, list.Sums["income"])
	}
	acc := ok(e.s.Account(bank.ID))
	if acc.Balance != amt("485.93") {
		t.Fatalf("balance %d", acc.Balance)
	}
	// deleting a payment reopens the invoice; restoring brings it back
	if err := e.s.DeleteTransaction(p1.ID); err != nil {
		t.Fatal(err)
	}
	inv = ok(e.s.Invoice(inv.ID))
	if inv.Status == "paid" || inv.Outstanding != amt("200") {
		t.Fatalf("after deleting payment: %s %d", inv.Status, inv.Outstanding)
	}
	if err := e.s.RestoreTransaction(p1.ID); err != nil {
		t.Fatal(err)
	}
	// an issued invoice can't change silently: reason required, revision kept
	in := InvoiceInput{ID: inv.ID, CustomerID: inv.CustomerID, CustomerName: inv.CustomerName, Currency: USD, IssueDate: inv.IssueDate, DueDate: inv.DueDate,
		Lines: []LineInput{{Description: "Video editing", Qty: "1", UnitPrice: amt("100")}}}
	if _, err := e.s.SaveInvoice(in); err == nil {
		t.Fatal("editing an issued invoice without a reason must fail")
	}
	in.RevisionReason = "client asked"
	if _, err := e.s.SaveInvoice(in); err == nil || !strings.Contains(err.Error(), "already been paid") {
		t.Fatalf("total below paid must fail: %v", err)
	}
	in.Lines[0].UnitPrice = amt("600")
	inv2 := ok(e.s.SaveInvoice(in))
	if inv2.Revision != 1 || len(inv2.Revisions) != 1 || !strings.Contains(inv2.Revisions[0].Snapshot, "485.93") {
		t.Fatalf("revision not kept: rev %d, %d revisions", inv2.Revision, len(inv2.Revisions))
	}
	// cancel refused with payments; numbering never duplicates
	if _, err := e.s.CancelInvoice(inv.ID, "x"); err == nil {
		t.Fatal("cancel with payments must fail")
	}
	d := ok(e.s.DuplicateInvoice(inv.ID))
	if d.Number != "INV-0002" || d.Status != "draft" || d.IssueDate != "2026-11-20" || d.DueDate != "2026-12-04" {
		t.Fatalf("duplicate: %s %s %s %s", d.Number, d.Status, d.IssueDate, d.DueDate)
	}
	if _, err := e.s.SaveInvoice(InvoiceInput{Number: "INV-0002", CustomerName: "B", Currency: USD, Lines: []LineInput{{Description: "x", UnitPrice: amt("1")}}}); err == nil {
		t.Fatal("duplicate number must be refused")
	}
	if err := e.s.DeleteInvoice(d.ID, false); err != nil {
		t.Fatal(err)
	}
	if n := ok(e.s.SaveInvoice(InvoiceInput{CustomerName: "C", Currency: USD, Lines: []LineInput{{Description: "x", UnitPrice: amt("1")}}})); n.Number != "INV-0003" {
		t.Fatalf("numbers must not be reused after deleting a draft: %s", n.Number)
	}
}

func TestTransfersBalancesSeparationAndFrozenRates(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	usd := e.acc(Business, "Payoneer", USD, "1000")
	bdtBiz := e.acc(Business, "City Bank", BDT, "0")
	cash := e.acc(Personal, "Cash", BDT, "5000")
	ok(e.s.SaveTransaction(TxInput{Kind: "income", Title: "Salary", Date: "2026-11-02", AccountID: cash.ID, Amount: amt("50000"), Currency: BDT}))
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Groceries", Date: "2026-11-03", AccountID: cash.ID, Amount: amt("2500"), Currency: BDT,
		CategoryID: e.s.categoryByName(Personal, "expense", "Food")}))
	// USD expense paid from a BDT account: original USD, account debited in BDT
	sw := ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Adobe CC", Date: "2026-11-04", AccountID: bdtBiz.ID, Amount: amt("20"), Currency: USD, AccountAmount: amt("2460")}))
	if sw.AccountAmount != amt("2460") || *sw.Converted[USD] != int64(amt("20")) || *sw.Converted[BDT] != int64(amt("2400")) {
		t.Fatalf("cross-currency expense: acc %d conv %v", sw.AccountAmount, sw.Converted)
	}
	// cross-currency transfer with fee: 500 USD → 59,000 BDT, fee 3 USD
	tr := ok(e.s.CreateTransfer(TransferInput{Date: "2026-11-05", FromAccountID: usd.ID, ToAccountID: bdtBiz.ID, FromAmount: amt("500"), ToAmount: amt("59000"), Fee: amt("3"), ClientRef: "tr-1"}))
	if tr.Rate != "118" {
		t.Fatalf("rate %s", tr.Rate)
	}
	if tr2 := ok(e.s.CreateTransfer(TransferInput{Date: "2026-11-05", FromAccountID: usd.ID, ToAccountID: bdtBiz.ID, FromAmount: amt("500"), ToAmount: amt("59000"), ClientRef: "tr-1"})); tr2.ID != tr.ID {
		t.Fatal("transfer clientRef must be idempotent")
	}
	// cross-ledger transfer (owner's drawing): business BDT → personal cash
	ok(e.s.CreateTransfer(TransferInput{Date: "2026-11-06", FromAccountID: bdtBiz.ID, ToAccountID: cash.ID, FromAmount: amt("10000")}))
	bal := func(id int64) Amount { return ok(e.s.Account(id)).Balance }
	if bal(usd.ID) != amt("497") { // 1000 − 500 − 3 fee
		t.Fatalf("usd %d", bal(usd.ID))
	}
	if bal(bdtBiz.ID) != amt("46540") { // −2460 + 59000 − 10000
		t.Fatalf("bdt biz %d", bal(bdtBiz.ID))
	}
	if bal(cash.ID) != amt("62500") { // 5000 + 50000 − 2500 + 10000
		t.Fatalf("cash %d", bal(cash.ID))
	}
	// transfers are never income or expense; fee is an expense; ledgers separate
	pnl := func(envName, cur string) (inc, exp int64) {
		_, inc = e.s.sumByCategory(envName, "income", "2026-01-01", "2026-12-31", cur)
		_, exp = e.s.sumByCategory(envName, "expense", "2026-01-01", "2026-12-31", cur)
		return
	}
	pi, pe := pnl(Personal, BDT)
	if pi != int64(amt("50000")) || pe != int64(amt("2500")) {
		t.Fatalf("personal P&L %d / %d", pi, pe)
	}
	bi, be := pnl(Business, USD)
	if bi != 0 || be != int64(amt("23")) { // Adobe 20 + fee 3
		t.Fatalf("business P&L %d / %d", bi, be)
	}
	ai, ae := pnl(All, BDT)
	if ai != int64(amt("50000")) || ae != int64(amt("2500"))+int64(amt("2400"))+int64(amt("360")) {
		t.Fatalf("consolidated %d / %d", ai, ae)
	}
	// frozen rates: new live rates and a manual override must not change history
	before := ok(e.s.GenerateReport("pnl", ReportParams{Env: Business, Currency: BDT, From: "2026-01-01", To: "2026-12-31"}))
	e.rates("130", "1.7")
	st := e.s.Settings()
	st.ManualRates, st.ManualUSDBDT, st.ManualUSDAUD = true, "140", "1.6"
	ok(e.s.SaveSettings(st))
	if f := e.s.CurrentFX(); f.Source != "manual" || f.USDBDT != "140" {
		t.Fatalf("manual override not used: %+v", f)
	}
	after := ok(e.s.GenerateReport("pnl", ReportParams{Env: Business, Currency: BDT, From: "2026-01-01", To: "2026-12-31"}))
	if fmt.Sprint(before.Rows) != fmt.Sprint(after.Rows) {
		t.Fatalf("historical figures changed after a rate change:\n%v\n%v", before.Rows, after.Rows)
	}
	// editing an entry keeps its original rates
	sw2 := ok(e.s.SaveTransaction(TxInput{ID: sw.ID, Kind: "expense", Title: "Adobe CC (annual)", Date: "2026-11-04", AccountID: bdtBiz.ID, Amount: amt("20"), Currency: USD, AccountAmount: amt("2460")}))
	if sw2.FX.USDBDT != "120" || *sw2.Converted[BDT] != int64(amt("2400")) {
		t.Fatalf("edit re-rated the entry: %+v", sw2.FX)
	}
	// currency exposure: realised FX on the transfer = 59000 − 500×120 = −1000 BDT
	if v := e.s.FXDifferences(ReportParams{Env: All, Currency: BDT, From: "2026-01-01", To: "2026-12-31"}).Transfers; v != -int64(amt("1000")) {
		t.Fatalf("realised transfer FX %d", v)
	}
	// account currency can't change with transactions; archived accounts refuse entries
	a := *ok(e.s.Account(usd.ID))
	a.Currency = AUD
	if _, err := e.s.SaveAccount(a); err == nil {
		t.Fatal("currency change must be refused")
	}
	if err := e.s.DeleteAccount(usd.ID); err == nil {
		t.Fatal("deleting an account with transactions must be refused")
	}
	// a business entry may be paid from a personal account (since 5.0): it
	// counts as business only and leaves the personal totals alone
	_, spentBefore := e.s.sumByCategory(Personal, "expense", "2026-01-01", "2026-12-31", BDT)
	x := ok(e.s.SaveTransaction(TxInput{Env: Business, Kind: "expense", Title: "x", AccountID: cash.ID, Amount: amt("1"), Currency: BDT}))
	if _, spentAfter := e.s.sumByCategory(Personal, "expense", "2026-01-01", "2026-12-31", BDT); x.Env != Business || spentAfter != spentBefore {
		t.Fatal("the ledgers must stay separate")
	}
	if _, err := e.s.DB.Exec(`DELETE FROM fin_transactions WHERE id=?`, x.ID); err != nil {
		t.Fatal(err)
	}
	// deleting a transfer removes both legs and the fee together
	if err := e.s.DeleteTransfer(tr.ID); err != nil {
		t.Fatal(err)
	}
	if bal(usd.ID) != amt("1000") {
		t.Fatalf("after deleting transfer: %d", bal(usd.ID))
	}
	trash := ok(e.s.ListTransactions(TxFilter{Trash: true}))
	if trash.Total != 3 {
		t.Fatalf("trash should hold 2 legs + fee, has %d", trash.Total)
	}
	if err := e.s.RestoreTransaction(trash.Rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if bal(usd.ID) != amt("497") {
		t.Fatalf("after restore: %d", bal(usd.ID))
	}
}

func TestDuplicatesValidationAndOffline(t *testing.T) {
	e := newEnv(t)
	cash := e.acc(Personal, "Cash", BDT, "0")
	usd := e.acc(Personal, "Wise USD", USD, "0")
	// no exchange rate yet (offline first run): same-currency entries still work
	tx := ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Lunch", AccountID: cash.ID, Amount: amt("350"), Currency: BDT}))
	if tx.Converted[USD] != nil || tx.FX.Source != "none" || *tx.Converted[BDT] != int64(amt("350")) {
		t.Fatalf("offline entry: %+v %v", tx.FX, tx.Converted)
	}
	// a foreign amount needs the account amount when there's no rate
	if _, err := e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Netflix", AccountID: cash.ID, Amount: amt("10"), Currency: USD}); err == nil {
		t.Fatal("expected a request for the account amount")
	}
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Netflix", AccountID: cash.ID, Amount: amt("10"), Currency: USD, AccountAmount: amt("1230")}))
	// exact duplicate needs confirmation
	_, err := e.s.SaveTransaction(TxInput{Kind: "expense", Title: "lunch", AccountID: cash.ID, Amount: amt("350"), Currency: BDT, Date: tx.Date})
	var dup *DuplicateError
	if !errors.As(err, &dup) || dup.Code != "duplicate" {
		t.Fatalf("expected duplicate warning, got %v", err)
	}
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "lunch", AccountID: cash.ID, Amount: amt("350"), Currency: BDT, Date: tx.Date, Force: true}))
	// invalid inputs
	for _, in := range []TxInput{
		{Kind: "expense", Title: "x", AccountID: cash.ID, Amount: 0, Currency: BDT},
		{Kind: "expense", Title: "x", AccountID: cash.ID, Amount: -5, Currency: BDT},
		{Kind: "expense", Title: "", AccountID: cash.ID, Amount: 5, Currency: BDT},
		{Kind: "expense", Title: "x", AccountID: 999, Amount: 5, Currency: BDT},
		{Kind: "expense", Title: "x", AccountID: cash.ID, Amount: 5, Currency: "EUR"},
		{Kind: "expense", Title: "x", AccountID: cash.ID, Amount: 5, Currency: BDT, Date: "2026-13-01"},
		{Kind: "refund", Title: "x", AccountID: cash.ID, Amount: 5, Currency: BDT},
		{Kind: "expense", Title: "x", AccountID: cash.ID, Amount: 5, Currency: BDT, CategoryID: e.s.categoryByName(Business, "expense", "Marketing")},
	} {
		if _, err := e.s.SaveTransaction(in); err == nil || !IsUserError(err) {
			t.Errorf("expected validation error for %+v, got %v", in, err)
		}
	}
	// later, fill missing conversions explicitly
	n := ok(e.s.FixMissingConversions(FX{USDBDT: "123", USDAUD: "1.55"}))
	if n != 3 || e.s.MissingConversions() != 0 {
		t.Fatalf("fixed %d, still missing %d", n, e.s.MissingConversions())
	}
	if _, err := e.s.FixMissingConversions(FX{USDBDT: "1.2", USDAUD: "1.55"}); err == nil {
		t.Fatal("absurd rate must be refused")
	}
	_ = usd
}

func TestRatesProvidersAndOffline(t *testing.T) {
	e := newEnv(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.Contains(r.URL.Path, "down") {
			w.WriteHeader(503)
			return
		}
		if strings.Contains(r.URL.Path, "bad") {
			io.WriteString(w, `{"result":"success","rates":{"BDT":1.2,"AUD":1.5}}`)
			return
		}
		io.WriteString(w, `{"date":"2026-11-20","usd":{"bdt":122.4567,"aud":1.5321}}`)
	}))
	defer srv.Close()
	saved := Providers
	defer func() { Providers = saved }()
	Providers = []RateProvider{{Name: "down", URL: srv.URL + "/down", parse: saved[0].parse}, {Name: "bad", URL: srv.URL + "/bad", parse: saved[0].parse}, {Name: "ok", URL: srv.URL + "/ok", parse: parseCurrencyAPI}}
	rec := ok(e.s.RefreshRates(context.Background()))
	if rec.Source != "ok" || rec.USDBDT != "122.4567" || rec.USDAUD != "1.5321" || calls != 3 {
		t.Fatalf("rates: %+v calls %d", rec, calls)
	}
	if f := e.s.CurrentFX(); f.Source != "live" || f.USDBDT != "122.4567" {
		t.Fatalf("current %+v", f)
	}
	// offline: everything fails, cached rates keep working
	Providers = []RateProvider{{Name: "down", URL: srv.URL + "/down", parse: saved[0].parse}}
	if _, err := e.s.RefreshRates(context.Background()); err == nil {
		t.Fatal("expected failure")
	}
	if f := e.s.CurrentFX(); f.USDBDT != "122.4567" {
		t.Fatal("cache lost after failed refresh")
	}
	if e.s.RatesDue() {
		t.Fatal("should wait after a failed attempt")
	}
	// old cache is labelled 'cached'
	e.s.DB.Exec(`UPDATE fin_rates SET fetched_at=?`, store.FormatTime(time.Now().Add(-48*time.Hour)))
	if f := e.s.CurrentFX(); f.Source != "cached" {
		t.Fatalf("expected cached, got %s", f.Source)
	}
}

func TestRecurringNeverDuplicates(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	cash := e.acc(Personal, "Bank", BDT, "0")
	r := ok(e.s.SaveRecurring(Recurring{Env: Personal, Kind: "expense", Title: "Rent", Amount: amt("15000"), Currency: BDT, AccountID: cash.ID,
		Freq: "monthly", Every: 1, StartDate: "2026-08-31", Mode: "auto"}))
	// created "today" (20 Nov 2026 in the test clock, but CreatedAt is real now) — force creation in the past
	e.s.DB.Exec(`UPDATE fin_recurring SET created_at=? WHERE id=?`, store.FormatTime(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)), r.ID)
	occ := occurrences(r, "2026-08-31", "2027-03-01", 10)
	if strings.Join(occ, ",") != "2026-08-31,2026-09-30,2026-10-31,2026-11-30,2026-12-31,2027-01-31,2027-02-28" {
		t.Fatalf("month-end clamping: %v", occ)
	}
	n1 := e.s.RunAutoRecurring()
	n2 := e.s.RunAutoRecurring() // e.g. Jarvis restarted / ran twice
	if len(n1) != 3 || len(n2) != 0 {
		t.Fatalf("auto recorded %d then %d (want 3 then 0)", len(n1), len(n2))
	}
	list := ok(e.s.ListTransactions(TxFilter{Env: Personal}))
	if list.Total != 3 {
		t.Fatalf("%d transactions", list.Total)
	}
	// deleting one must not make it come back
	noErr(t, e.s.DeleteTransaction(list.Rows[0].ID))
	if n := e.s.RunAutoRecurring(); len(n) != 0 {
		t.Fatalf("deleted occurrence was re-created: %v", n)
	}
	// reminder mode only lists; posting is idempotent per date
	rem := ok(e.s.SaveRecurring(Recurring{Env: Personal, Kind: "expense", Title: "Internet", Amount: amt("1200"), Currency: BDT, AccountID: cash.ID, Freq: "weekly", StartDate: "2026-11-20"}))
	up := ok(e.s.UpcomingItems(Personal, 14))
	cnt := 0
	for _, u := range up {
		if u.ID == rem.ID && u.Type == "recurring" {
			cnt++
		}
	}
	if cnt != 3 { // 20, 27 Nov, 4 Dec
		t.Fatalf("upcoming internet occurrences %d: %+v", cnt, up)
	}
	a := ok(e.s.PostOccurrence(rem.ID, "2026-11-20", 0, 0))
	b := ok(e.s.PostOccurrence(rem.ID, "2026-11-20", 0, 0))
	if a.ID != b.ID {
		t.Fatal("posting the same occurrence twice created two transactions")
	}
	if err := e.s.SkipOccurrence(rem.ID, "2026-11-27"); err != nil {
		t.Fatal(err)
	}
	if got := ok(e.s.RecurringItem(rem.ID)); got.NextDate != "2026-12-04" {
		t.Fatalf("next date %s", got.NextDate)
	}
}

func TestBudgets(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	cash := e.acc(Personal, "Cash", BDT, "0")
	food := e.s.categoryByName(Personal, "expense", "Food")
	b := ok(e.s.SaveBudget(Budget{Env: Personal, CategoryID: food, Period: "monthly", Amount: amt("10000"), Currency: BDT, WarnPct: 80}))
	if b.State != "ok" || b.Spent != 0 {
		t.Fatal(b)
	}
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Groceries", Date: "2026-11-05", AccountID: cash.ID, Amount: amt("8500"), Currency: BDT, CategoryID: food}))
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Old", Date: "2026-10-05", AccountID: cash.ID, Amount: amt("9999"), Currency: BDT, CategoryID: food}))
	bs := ok(e.s.Budgets(Personal, "2026-11-20"))
	if bs[0].Spent != amt("8500") || bs[0].State != "warn" || bs[0].Percent != 85 {
		t.Fatalf("warn: %+v", bs[0])
	}
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Dinner", Date: "2026-11-19", AccountID: cash.ID, Amount: amt("2000"), Currency: BDT, CategoryID: food}))
	bs = ok(e.s.Budgets(Personal, "2026-11-20"))
	if bs[0].State != "over" || bs[0].Remaining != -amt("500") {
		t.Fatalf("over: %+v", bs[0])
	}
}

func TestReportsAndExports(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	biz := e.acc(Business, "Payoneer", USD, "100")
	per := e.acc(Personal, "bKash", BDT, "1000")
	ok(e.s.SaveTransaction(TxInput{Kind: "income", Title: "Client A", Date: "2026-11-02", AccountID: biz.ID, Amount: amt("800"), Currency: USD, CategoryID: e.s.categoryByName(Business, "income", "Service Income")}))
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Canva", Date: "2026-11-03", AccountID: biz.ID, Amount: amt("15"), Currency: USD}))
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Rickshaw", Date: "2026-11-03", AccountID: per.ID, Amount: amt("120"), Currency: BDT, CategoryID: e.s.categoryByName(Personal, "expense", "Transport")}))
	inv := ok(e.s.SaveInvoice(InvoiceInput{CustomerName: "Globex", Currency: AUD, IssueDate: "2026-09-01", DueDate: "2026-09-30", Lines: []LineInput{{Description: "Edit", UnitPrice: amt("300")}}}))
	ok(e.s.MarkSent(inv.ID))
	ok(e.s.SaveBill(Bill{Env: Business, Title: "Freelancer", Amount: amt("50"), Currency: USD, DueDate: "2026-11-25"}))
	for _, ri := range ReportList {
		for _, envName := range []string{Personal, Business, All} {
			r, err := e.s.GenerateReport(ri.ID, ReportParams{Env: envName, From: "2026-11-01", To: "2026-11-30"})
			if err != nil {
				t.Fatalf("%s/%s: %v", ri.ID, envName, err)
			}
			if r.Title == "" || len(r.Columns) == 0 {
				t.Fatalf("%s: empty report", ri.ID)
			}
			var csvb, xb, pb bytes.Buffer
			if err := ReportCSV(&csvb, r); err != nil {
				t.Fatal(err)
			}
			if err := ReportXLSX(&xb, r); err != nil {
				t.Fatal(err)
			}
			if _, err := zip.NewReader(bytes.NewReader(xb.Bytes()), int64(xb.Len())); err != nil {
				t.Fatalf("%s xlsx not a zip: %v", ri.ID, err)
			}
			if err := e.s.ReportPDF(&pb, r); err != nil || !bytes.HasPrefix(pb.Bytes(), []byte("%PDF")) {
				t.Fatalf("%s pdf: %v", ri.ID, err)
			}
		}
	}
	pnl := ok(e.s.GenerateReport("pnl", ReportParams{Env: Business, Currency: USD, From: "2026-11-01", To: "2026-11-30"}))
	last := pnl.Rows[len(pnl.Rows)-1]
	if last["amount"] != int64(amt("785")) {
		t.Fatalf("net result %v", last)
	}
	out := ok(e.s.GenerateReport("outstanding", ReportParams{Env: Business}))
	if len(out.Rows) != 2 || out.Rows[0]["days"] != 51 {
		t.Fatalf("outstanding: %v", out.Rows)
	}
	d := ok(e.s.Dashboard(Business, "2026-11-01", "2026-11-30", USD))
	kpis := d["kpis"].([]KPI)
	if kpis[0].Value != int64(amt("800")) || kpis[1].Value != int64(amt("15")) || kpis[3].Value != int64(amt("885")) || kpis[4].Value != int64(amt("200")) || kpis[5].Value != int64(amt("50")) {
		t.Fatalf("kpis: %+v", kpis)
	}
	var txcsv bytes.Buffer
	if err := e.s.TransactionsExport(&txcsv, TxFilter{Env: All}, "csv"); err != nil || !strings.Contains(txcsv.String(), "Rickshaw") {
		t.Fatalf("tx export: %v", err)
	}
	if hits := e.s.Search("globex", 10); len(hits) == 0 || hits[0].Kind != "invoice" {
		t.Fatalf("search: %+v", hits)
	}
	if hits := e.s.Search("800", 10); len(hits) == 0 {
		t.Fatal("amount search found nothing")
	}
}

func TestBackupRestoreAndCorruption(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	cash := e.acc(Personal, "Cash", BDT, "100")
	t1 := ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "Before backup", AccountID: cash.ID, Amount: amt("10"), Currency: BDT}))
	att := ok(e.s.AddAttachment("transaction", t1.ID, "receipt.png", bytes.NewReader(append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 100)...))))
	if _, err := e.s.AddAttachment("transaction", t1.ID, "evil.exe", strings.NewReader("MZ\x90\x00 this is a program")); err == nil {
		t.Fatal("executables must not be attachable")
	}
	b := ok(e.s.CreateBackup(context.Background(), false, "test"))
	if b.Status != "verified" || !strings.HasSuffix(b.Path, ".zip") {
		t.Fatalf("backup: %+v", b)
	}
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(b.Path), "*.partial")); len(m) != 0 {
		t.Fatal("partial file left behind")
	}
	// change data after the backup
	ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: "After backup", AccountID: cash.ID, Amount: amt("20"), Currency: BDT}))
	noErr(t, e.s.DeleteTransaction(t1.ID))
	_, p, _ := e.s.AttachmentFile(att.ID)
	os.Remove(p)
	res := ok(e.s.RestoreBackup(context.Background(), b.Path))
	list := ok(e.s.ListTransactions(TxFilter{Env: Personal}))
	if list.Total != 1 || list.Rows[0].Title != "Before backup" {
		t.Fatalf("after restore: %+v", list.Rows)
	}
	if _, err := os.Stat(p); err != nil || res["attachments"] != 1 {
		t.Fatalf("attachment not restored: %v %v", err, res)
	}
	if s, ok := res["safetyBackup"].(string); !ok || s == "" {
		t.Fatal("no safety backup before restore")
	}
	if bal := ok(e.s.Account(cash.ID)).Balance; bal != amt("90") {
		t.Fatalf("balance %d", bal)
	}
	// a damaged backup is detected
	raw, _ := os.ReadFile(b.Path)
	idx := bytes.Index(raw, []byte("finance.db"))
	raw[idx+200] ^= 0xFF
	bad := filepath.Join(e.dir, "damaged.zip")
	os.WriteFile(bad, raw, 0o644)
	if _, err := VerifyBackupFile(bad, e.dir); err == nil {
		t.Fatal("damaged backup passed verification")
	}
	if _, err := e.s.RestoreBackup(context.Background(), bad); err == nil {
		t.Fatal("restoring a damaged backup must fail")
	}
	if list := ok(e.s.ListTransactions(TxFilter{Env: Personal})); list.Total != 1 {
		t.Fatal("failed restore changed data")
	}
	// interrupted backup leftovers are cleaned up and never listed
	partial := filepath.Join(filepath.Dir(b.Path), "Jarvis-Finance-old.zip.partial")
	os.WriteFile(partial, []byte("half"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(partial, old, old)
	ok(e.s.CreateBackup(context.Background(), true, ""))
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatal("interrupted backup not cleaned up")
	}
	// standalone export opens and contains only finance data
	dst := filepath.Join(e.dir, "export", "finance.db")
	noErr(t, e.s.ExportDatabase(dst))
	xdb, err := store.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer xdb.Close()
	var n int
	xdb.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='operations'`).Scan(&n)
	if n != 0 {
		t.Fatal("export contains non-finance tables")
	}
	xdb.QueryRow(`SELECT COUNT(*) FROM fin_transactions`).Scan(&n)
	if n != 1 {
		t.Fatalf("export has %d transactions", n)
	}
}

func TestPINLock(t *testing.T) {
	e := newEnv(t)
	if !e.s.Unlocked() {
		t.Fatal("no PIN → unlocked")
	}
	code := ok(e.s.SetPIN("", "2468"))
	if len(code) != 19 {
		t.Fatal("recovery code", code)
	}
	if _, err := e.s.SetPIN("", "12a4"); err == nil {
		t.Fatal("digits only / current PIN required")
	}
	e.s.Lock()
	if e.s.Unlocked() {
		t.Fatal("should be locked")
	}
	for i := 0; i < 5; i++ {
		if e.s.Unlock("0000") == nil {
			t.Fatal("wrong PIN accepted")
		}
	}
	if err := e.s.Unlock("2468"); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("expected throttling, got %v", err)
	}
	e.s.lock.blockedUntil = time.Time{}
	if err := e.s.Unlock("2468"); err != nil || !e.s.Unlocked() {
		t.Fatal("correct PIN refused", err)
	}
	if pub := e.s.PublicSettings(); pub["pinHash"] != nil || pub["pinSet"] != true {
		t.Fatal("hash leaked in public settings")
	}
	if _, err := e.s.ResetPIN(strings.ToLower(code), "1357"); err != nil {
		t.Fatal(err)
	}
	e.s.Lock()
	if e.s.Unlock("1357") != nil {
		t.Fatal("new PIN refused")
	}
	// settings saves never drop the PIN
	ok(e.s.SaveSettings(e.s.Settings()))
	if !e.s.LockStatus()["pinSet"].(bool) {
		t.Fatal("PIN lost on settings save")
	}
}

func TestSettingsValidation(t *testing.T) {
	e := newEnv(t)
	st := e.s.Settings()
	st.Logo = "data:image/svg+xml;base64,PHN2Zz4="
	if _, err := e.s.SaveSettings(st); err == nil {
		t.Fatal("svg logo must be refused")
	}
	st = e.s.Settings()
	st.ManualRates, st.ManualUSDBDT, st.ManualUSDAUD = true, "abc", "1.5"
	if _, err := e.s.SaveSettings(st); err == nil {
		t.Fatal("bad manual rate must be refused")
	}
	st = e.s.Settings()
	st.ReportingCurrency = map[string]string{Personal: AUD, Business: "EUR"}
	got := ok(e.s.SaveSettings(st))
	if got.ReportingCurrency[Personal] != AUD || got.ReportingCurrency[Business] != USD {
		t.Fatalf("reporting currencies: %v", got.ReportingCurrency)
	}
}

package finance

import (
	"math"
	"testing"
)

func TestProfitLayersAndRatios(t *testing.T) {
	e := newEnv(t) // today is 2026-11-20
	e.rates("120", "1.5")
	bank := e.acc(Business, "Bank", USD, "1000")
	cat := map[string]int64{}
	for _, c := range ok(e.s.Categories(Business, "")) {
		cat[c.Kind+c.Name] = c.ID
	}
	add := func(kind, c, date, a string) {
		ok(e.s.SaveTransaction(TxInput{Kind: kind, Title: c, Date: date, AccountID: bank.ID, Amount: amt(a), Currency: USD, CategoryID: cat[kind+c], Force: true}))
	}
	add("income", "Service Income", "2026-11-02", "1000")
	add("expense", "Outsourcing", "2026-11-03", "200")
	add("expense", "Transaction Fees", "2026-11-04", "50")
	add("expense", "Marketing", "2026-11-05", "100")
	add("expense", "Rent", "2026-11-06", "325")
	add("expense", "Rent", "2026-10-06", "300") // the only cost of the last 3 full months
	p := ReportParams{Env: Business, From: "2026-11-01", To: "2026-11-20", Currency: USD}
	d := ok(e.s.Pro(p))
	want := Layers{Revenue: 100000, Goods: 20000, CM1: 80000, Variable: 5000, CM2: 75000, Marketing: 10000, CM3: 65000, Fixed: 32500, Operating: 32500}
	if d.Now != want {
		t.Fatalf("%+v", d.Now)
	}
	got := map[string]*float64{}
	for _, r := range d.Ratios {
		got[r.Key] = r.Value
	}
	near := func(k string, v float64) {
		t.Helper()
		if got[k] == nil || math.Abs(*got[k]-v) > 0.01 {
			t.Fatalf("%s: %v, want %v", k, got[k], v)
		}
	}
	near("margin", 32.5)
	near("breakeven", 50000) // 325 / 65%
	near("roas", 10)
	near("roi", 32500.0/67500*100)
	near("runway", 10.25) // 1025 in cash, losing 100 a month
	if got["dso"] != nil {
		t.Fatal("no invoices: no days-to-get-paid")
	}
	if len(d.Months) != 12 || d.Months[11]["operating"].(int64) != 32500 {
		t.Fatalf("%+v", d.Months)
	}

	// the owner decides that rent belongs to the goods
	st := e.s.Settings()
	st.CostTypes = map[string]string{fmtID(cat["expenseRent"]): CostGoods, "999": "nonsense"}
	st = ok(e.s.SaveSettings(st))
	if len(st.CostTypes) != 1 {
		t.Fatal("unknown cost types must be dropped")
	}
	if d = ok(e.s.Pro(p)); d.Now.Goods != 52500 || d.Now.Fixed != 0 || d.Now.Operating != 32500 {
		t.Fatalf("%+v", d.Now)
	}
	for _, id := range []string{"contribution", "check"} {
		if r := ok(e.s.GenerateReport(id, p)); len(r.Rows) == 0 || len(r.Warnings) > 0 {
			t.Fatalf("%s: %+v", id, r)
		}
	}
	// a period without anything in it must not divide by zero
	empty := ok(e.s.Pro(ReportParams{Env: Personal, From: "2020-01-01", To: "2020-01-31", Currency: BDT}))
	for _, r := range empty.Ratios {
		if r.Value != nil {
			t.Fatalf("%s should be empty: %v", r.Key, *r.Value)
		}
	}
}

func fmtID(v int64) string { return FormatPlain(v * 100)[:len(FormatPlain(v*100))-3] }

func TestBookCheck(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	bank := e.acc(Business, "Bank", USD, "10")
	food := ok(e.s.Categories(Business, "expense"))[0].ID
	add := func(title, date, a string, c int64) {
		ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: title, Date: date, AccountID: bank.ID, Amount: amt(a), Currency: USD, CategoryID: c, Force: true}))
	}
	add("Taxi", "2026-11-10", "9", food)
	add("Taxi ", "2026-11-10", "9", food)
	add("Camera", "2026-11-11", "900", food)
	add("Bread", "2026-11-12", "2", 0)
	for _, n := range []string{"INV-0001", "INV-0002", "INV-0006"} {
		if _, err := e.s.DB.Exec(`INSERT INTO fin_invoices(number,status,customer_name,issue_date,due_date,currency,created_at,updated_at) VALUES(?,'draft','A','2026-11-01','2026-12-01','USD','','')`, n); err != nil {
			t.Fatal(err)
		}
	}
	r := ok(e.s.BookCheck(ReportParams{Env: Business, From: "2026-11-01", To: "2026-11-30", Currency: USD}))
	n := map[string]Check{}
	for _, c := range r.Checks {
		n[c.ID] = c
	}
	if r.Entries != 4 || n["double"].Count != 2 || n["category"].Count != 1 || n["receipt"].Count != 1 || n["minus"].Count != 1 || n["future"].Count != 0 {
		t.Fatalf("%+v", r)
	}
	if g := n["gaps"]; g.Count != 1 || g.Rows[0].Title != "INV-0003 to INV-0005" {
		t.Fatalf("%+v", g)
	}
	if r.Checks[0].Count == 0 {
		t.Fatal("checks with findings come first")
	}
}

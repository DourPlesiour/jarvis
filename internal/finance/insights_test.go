package finance

import (
	"fmt"
	"testing"
)

func TestForecastAndInsights(t *testing.T) {
	e := newEnv(t) // today is 2026-11-20
	e.rates("120", "1.5")
	bank := e.acc(Business, "Bank", USD, "1000")
	add := func(title, date, a string, force bool) {
		ok(e.s.SaveTransaction(TxInput{Kind: "expense", Title: title, Date: date, AccountID: bank.ID, Amount: amt(a), Currency: USD, Force: force}))
	}
	for i := 1; i <= 8; i++ {
		add(fmt.Sprintf("Groceries %c", 'a'+i), fmt.Sprintf("2026-10-%02d", i*3), "20", true)
	}
	add("Studio light", "2026-11-10", "300", true)
	for _, m := range []string{"08", "09", "10"} {
		add("Cloud plan", "2026-"+m+"-12", "10", true)
	}
	add("Cloud plan", "2026-11-12", "13", true)
	add("Taxi", "2026-11-15", "9", true)
	add("Taxi", "2026-11-15", "9", true)
	list := ok(e.s.Insights(Business, USD))
	kinds := map[string]string{}
	for _, i := range list {
		kinds[i.Kind] = i.Title
	}
	if kinds["unusual"] != "Higher than usual: Studio light" || kinds["price"] != "Cloud plan went up 30%" || kinds["duplicate"] != "Entered twice? Taxi" || kinds["subscription"] == "" {
		t.Fatalf("%+v", list)
	}
	ok(e.s.SaveInvoice(InvoiceInput{CustomerName: "Acme", Currency: USD, IssueDate: "2026-11-01", DueDate: "2026-12-01", Lines: []LineInput{{Description: "Work", UnitPrice: amt("500")}}}))
	f := ok(e.s.Forecast(Business, USD, 90))
	if f.Start != int64(ok(e.s.Accounts(Business, "", false))[0].Balance) || len(f.Points) != 91 || f.DailySpend <= 0 || f.DailySpend > 1500 {
		t.Fatalf("%+v", f)
	}
	if len(f.Events) != 0 {
		t.Fatal("a draft invoice isn't expected money")
	}
	sg := ok(e.s.Suggest("expense", "cloud plan", "", ""))
	if !sg.Known || sg.AccountID != bank.ID {
		t.Fatalf("%+v", sg)
	}
	total, n, err := e.s.SumMatching(Business, "expense", "groceries", "2026-10-01", "2026-10-31", USD)
	if err != nil || n != 8 || total != 16000 {
		t.Fatal(total, n, err)
	}
	e.s.Offline = func() bool { return true }
	if _, err := e.s.RefreshRates(t.Context()); err == nil || e.s.RatesDue() {
		t.Fatal("offline mode must block the download")
	}
}

package finance

import (
	"strings"
	"testing"
)

func TestCardFees(t *testing.T) {
	for _, c := range []struct {
		tax  Tax
		want int64
	}{
		{Tax{BP: 290, Fixed: 30}, 320},
		{Tax{BP: 290, Fixed: 30, GrossUp: true}, 330},
		{Tax{BP: 1500, GrossUp: true}, 1765},
		{Tax{Fixed: 30}, 30},
		{Tax{}, 0},
	} {
		if got := c.tax.Amount(10000); got != c.want {
			t.Errorf("%+v: %d, want %d", c.tax, got, c.want)
		}
	}
	if (Tax{Fixed: 30}).Amount(0) != 0 {
		t.Error("no fee on an empty invoice")
	}

	e := newEnv(t)
	e.rates("120", "1.5")
	acc := e.acc(Business, "Payoneer", USD, "0")
	in := InvoiceInput{CustomerName: "Acme", Currency: USD, TaxLabel: "Card fee", TaxRate: "2.9", TaxFixed: "0.30", TaxMode: TaxGateway, TaxGrossUp: true,
		Lines: []LineInput{{Description: "Edit", UnitPrice: amt("100")}}}
	v := ok(e.s.SaveInvoice(in))
	if v.Totals.Total != 10330 || v.Totals.Receivable != 10000 || v.TaxDescription != "Card fee (2.9% + $ 0.30)" {
		t.Fatalf("totals: %+v %q", v.Totals, v.TaxDescription)
	}
	ok(e.s.MarkSent(v.ID))
	if _, err := e.s.RecordInvoicePayment(v.ID, PaymentInput{Amount: amt("100.01"), AccountID: acc.ID}); err == nil {
		t.Fatal("the gateway keeps the fee, so more than 100 can't arrive")
	}
	ok(e.s.RecordInvoicePayment(v.ID, PaymentInput{Amount: amt("50"), AccountID: acc.ID}))
	v = ok(e.s.Invoice(v.ID))
	if v.Outstanding != 5000 || v.ClientPaid != 5165 || v.ClientPaid+v.ClientBalance != 10330 {
		t.Fatalf("partial: %d %d %d", v.Outstanding, v.ClientPaid, v.ClientBalance)
	}
	ok(e.s.RecordInvoicePayment(v.ID, PaymentInput{Amount: amt("50"), AccountID: acc.ID}))
	v = ok(e.s.Invoice(v.ID))
	if v.Status != "paid" || v.ClientPaid != 10330 || v.ClientBalance != 0 {
		t.Fatalf("paid: %s %d %d", v.Status, v.ClientPaid, v.ClientBalance)
	}
	d := ok(e.s.DuplicateInvoice(v.ID))
	if d.TaxMode != TaxGateway || !d.TaxGrossUp || d.Totals.Total != 10330 {
		t.Fatalf("duplicate lost the fee: %+v", d.Totals)
	}
	for msg, bad := range map[string]func(*InvoiceInput){
		"negative":    func(i *InvoiceInput) { i.TaxFixed = "-1" },
		"on itself":   func(i *InvoiceInput) { i.TaxRate = "50" },
		"unknown tax": func(i *InvoiceInput) { i.TaxMode = "odd" },
	} {
		x := in
		bad(&x)
		if _, err := e.s.PreviewTotals(x); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v", msg, err)
		}
	}
}

func TestDeleteInvoiceKeepsOrTrashesPayments(t *testing.T) {
	for _, trash := range []bool{false, true} {
		e := newEnv(t)
		e.rates("120", "1.5")
		acc := e.acc(Business, "Bank", USD, "0")
		v := ok(e.s.SaveInvoice(InvoiceInput{CustomerName: "Acme", Currency: USD, Lines: []LineInput{{Description: "x", UnitPrice: amt("100")}}}))
		ok(e.s.MarkSent(v.ID))
		ok(e.s.RecordInvoicePayment(v.ID, PaymentInput{Amount: amt("40"), AccountID: acc.ID}))
		ok(e.s.RecordInvoicePayment(v.ID, PaymentInput{Amount: amt("60"), AccountID: acc.ID}))
		first := ok(e.s.Invoice(v.ID)).Payments[0]
		if err := e.s.DeleteTransaction(first.ID); err != nil { // already in Trash: must not block the delete
			t.Fatal(err)
		}
		if err := e.s.DeleteInvoice(v.ID, trash); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.Invoice(v.ID); err == nil {
			t.Fatal("still there")
		}
		n := len(ok(e.s.ListTransactions(TxFilter{Env: Business, Limit: 50})).Rows)
		if want := map[bool]int{false: 1, true: 0}[trash]; n != want {
			t.Fatalf("trash=%v: %d payments left, want %d", trash, n, want)
		}
	}
}

func TestTransferMethodsAndExchangeDifferences(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	usd := e.acc(Business, "Payo", USD, "1000")
	bdt := e.acc(Business, "Bank", BDT, "0")
	tr := ok(e.s.CreateTransfer(TransferInput{FromAccountID: usd.ID, ToAccountID: bdt.ID, FromAmount: amt("100"), ToAmount: amt("11700"), Method: "withdrawal", Platform: "Payoneer"}))
	if tr.MethodLabel != "Withdrawal" || tr.MarketRate != "120" || *tr.FXDiff != Amount(-30000) {
		t.Fatalf("%+v", tr)
	}
	if _, err := e.s.CreateTransfer(TransferInput{FromAccountID: usd.ID, ToAccountID: bdt.ID, FromAmount: amt("1"), ToAmount: amt("120"), Method: "bogus"}); err == nil {
		t.Fatal("unknown method accepted")
	}
	// a $10 payment that arrived as 1,150 BDT lost 50 BDT to the rate
	ok(e.s.SaveTransaction(TxInput{Env: Business, Kind: "income", Title: "Gig", AccountID: bdt.ID, Amount: amt("10"), Currency: USD, AccountAmount: amt("1150")}))
	fx := e.s.FXDifferences(ReportParams{Env: Business, Currency: BDT, From: "1970-01-01", To: "2999-12-31"})
	if len(fx.Events) != 2 || fx.Transfers != -30000 || fx.Payments != -5000 || fx.Total != -35000 {
		t.Fatalf("%+v", fx)
	}
	if !strings.HasPrefix(ok(e.s.ListTransactions(TxFilter{Env: Business, Kind: "transfer", Limit: 5})).Rows[0].Title, "Withdrawal ") {
		t.Fatal("ledger title")
	}
}

package finance

import "testing"

func owed(s *Service) string {
	out := ""
	for _, o := range s.Between() {
		out += o.From + ">" + o.To + " " + FormatMoney(int64(o.Amount), o.Currency) + ";"
	}
	return out
}

func TestPayFromTheOtherLedger(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	s := e.s
	mine := e.acc(Personal, "My bank", BDT, "10000")
	biz := e.acc(Business, "Company", BDT, "50000")
	wise := e.acc(Business, "Wise", USD, "500")

	// a business tool paid with the personal card
	tool := ok(s.SaveTransaction(TxInput{Env: Business, Kind: "expense", Title: "Adobe", AccountID: mine.ID, Amount: amt("1000"), Currency: BDT, CategoryID: s.categoryByName(Business, "expense", "Software and Tools")}))
	if tool.Env != Business || tool.AccountEnv != Personal {
		t.Fatalf("%+v", tool)
	}
	if a := ok(s.Account(mine.ID)); a.Balance != amt("9000") {
		t.Fatal("the money left the personal account", a.Balance)
	}
	if _, x := s.sumByCategory(Personal, "expense", "2026-01-01", "2026-12-31", BDT); x != 0 {
		t.Fatal("must not count as personal")
	}
	if _, x := s.sumByCategory(Business, "expense", "2026-01-01", "2026-12-31", BDT); x != 100000 {
		t.Fatal("must count as business", x)
	}
	if got := owed(s); got != "business>personal "+FormatMoney(100000, BDT)+";" {
		t.Fatal(got)
	}
	// personal income arriving in the business account adds to it
	ok(s.SaveTransaction(TxInput{Env: Personal, Kind: "income", Title: "Gift", AccountID: biz.ID, Amount: amt("500"), Currency: BDT}))
	// groceries on the company card reduce it
	ok(s.SaveTransaction(TxInput{Env: Personal, Kind: "expense", Title: "Food", AccountID: biz.ID, Amount: amt("300"), Currency: BDT}))
	if got := owed(s); got != "business>personal "+FormatMoney(120000, BDT)+";" {
		t.Fatal(got)
	}
	// ordinary transfers between ledgers are not repayments
	ok(s.CreateTransfer(TransferInput{FromAccountID: biz.ID, ToAccountID: mine.ID, FromAmount: amt("50")}))
	if got := owed(s); got != "business>personal "+FormatMoney(120000, BDT)+";" {
		t.Fatal(got)
	}
	// part in taka, the rest from a dollar account
	ok(s.CreateTransfer(TransferInput{Method: "settle", Platform: BDT, FromAccountID: biz.ID, ToAccountID: mine.ID, FromAmount: amt("600")}))
	tr := ok(s.CreateTransfer(TransferInput{Method: "settle", Platform: BDT, FromAccountID: wise.ID, ToAccountID: mine.ID, FromAmount: amt("5"), ToAmount: amt("600")}))
	if got := owed(s); got != "" {
		t.Fatal("settled, but", got)
	}
	noErr(t, s.DeleteTransfer(tr.ID))
	if got := owed(s); got != "business>personal "+FormatMoney(60000, BDT)+";" {
		t.Fatal(got)
	}
	if _, err := s.CreateTransfer(TransferInput{Method: "settle", Platform: BDT, FromAccountID: biz.ID, ToAccountID: wise.ID, FromAmount: amt("5"), ToAmount: amt("5")}); err == nil {
		t.Fatal("settling inside one ledger")
	}
	// a category still has to belong to the ledger the entry counts in
	if _, err := s.SaveTransaction(TxInput{Env: Personal, Kind: "expense", Title: "x", AccountID: biz.ID, Amount: amt("1"), Currency: BDT, CategoryID: s.categoryByName(Business, "expense", "Marketing")}); err == nil {
		t.Fatal("wrong category accepted")
	}
}

func TestMoveBetweenLedgers(t *testing.T) {
	e := newEnv(t)
	s := e.s
	biz := e.acc(Business, "Company", BDT, "0")
	a := ok(s.SaveTransaction(TxInput{Env: Business, Kind: "expense", Title: "Netflix", AccountID: biz.ID, Amount: amt("500"), Currency: BDT, CategoryID: s.categoryByName(Business, "expense", "Software and Tools")}))
	b := ok(s.SaveTransaction(TxInput{Env: Business, Kind: "expense", Title: "Ads", AccountID: biz.ID, Amount: amt("70"), Currency: BDT, CategoryID: s.categoryByName(Business, "expense", "Marketing")}))
	bill := ok(s.SaveBill(Bill{Env: Business, Title: "Rent", Amount: amt("100"), Currency: BDT}))
	pay := ok(s.SaveTransaction(TxInput{Env: Business, Kind: "expense", Title: "Rent", AccountID: biz.ID, Amount: amt("100"), Currency: BDT, BillID: bill.ID}))
	r := ok(s.MoveTransactions([]int64{a.ID, b.ID, pay.ID}, Personal, 0))
	if r.Moved != 2 || r.Uncategorised != 1 || len(r.Skipped) != 1 {
		t.Fatalf("%+v", r)
	}
	if x := ok(s.Transaction(a.ID)); x.Env != Personal || x.CategoryName != "Subscriptions" || x.AccountID != biz.ID {
		t.Fatalf("%+v", x)
	}
	if got := owed(s); got != "personal>business "+FormatMoney(57000, BDT)+";" {
		t.Fatal(got)
	}
	if r := ok(s.MoveTransactions([]int64{a.ID}, Business, 0)); r.Moved != 1 || ok(s.Transaction(a.ID)).CategoryName != "Software and Tools" {
		t.Fatal("moving back")
	}
}

func TestSplitAndJoin(t *testing.T) {
	e := newEnv(t)
	e.rates("120", "1.5")
	s := e.s
	mine := e.acc(Personal, "My bank", BDT, "0")
	// 10.01 USD left as 1201.21 BDT: uneven on purpose
	x := ok(s.SaveTransaction(TxInput{Env: Personal, Kind: "expense", Title: "Internet", AccountID: mine.ID, Amount: amt("10.01"), Currency: USD, AccountAmount: amt("1201.21"), CategoryID: s.categoryByName(Personal, "expense", "Utilities")}))
	before := ok(s.Account(mine.ID)).Balance
	own := ok(s.SplitTransaction(SplitInput{ID: x.ID, Amount: amt("3.34")}))
	l := ok(s.ListTransactions(TxFilter{Env: Business}))
	if len(l.Rows) != 1 || own.SplitID == 0 {
		t.Fatal("no business share")
	}
	biz := l.Rows[0]
	if own.Amount+biz.Amount != x.Amount || own.AccountAmount+biz.AccountAmount != x.AccountAmount || biz.CategoryName != "Internet and Communication" {
		t.Fatalf("%+v %+v", own, biz)
	}
	if ok(s.Account(mine.ID)).Balance != before {
		t.Fatal("splitting must not change balances")
	}
	if _, err := s.SplitTransaction(SplitInput{ID: x.ID, Amount: amt("1")}); err == nil {
		t.Fatal("split twice")
	}
	back := ok(s.JoinSplit(biz.ID))
	if back.ID != x.ID || back.Amount != x.Amount || back.AccountAmount != x.AccountAmount || back.SplitID != 0 {
		t.Fatalf("%+v", back)
	}
	if got := owed(s); got != "" {
		t.Fatal(got)
	}
	for _, v := range []string{"0", "10.01", "20"} {
		if _, err := s.SplitTransaction(SplitInput{ID: x.ID, Amount: amt(v)}); err == nil {
			t.Fatal("accepted share", v)
		}
	}
}

func TestSplitInvoicePaymentStaysPaid(t *testing.T) {
	e := newEnv(t)
	s := e.s
	mine := e.acc(Personal, "My bank", BDT, "0")
	inv := ok(s.MarkSent(ok(s.SaveInvoice(InvoiceInput{CustomerName: "Acme", Currency: BDT, Lines: []LineInput{{Description: "x", UnitPrice: amt("1000")}}})).ID)).ID
	p := ok(s.SaveTransaction(TxInput{Env: Business, Kind: "income", Title: "Paid", AccountID: mine.ID, Amount: amt("1000"), Currency: BDT, InvoiceID: inv}))
	ok(s.SplitTransaction(SplitInput{ID: p.ID, Amount: amt("400")}))
	if v := ok(s.Invoice(inv)); v.Status != "paid" {
		t.Fatal(v.Status)
	}
}

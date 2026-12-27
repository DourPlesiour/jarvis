package finance

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"jarvis/internal/store"
)

// Column describes a report column.
type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"` // text | money | int | pct | date | rate
}

// Row is one report row. Money cells hold minor units (int64). The special
// key "_style" is "head", "sub", "total" or "note"; "_cur" overrides the
// report currency for that row's money cells.
type Row map[string]any

// Report is a generated report, ready to show or export.
type Report struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Subtitle  string   `json:"subtitle"`
	Env       string   `json:"env"`
	Currency  string   `json:"currency"`
	From      string   `json:"from"`
	To        string   `json:"to"`
	Basis     string   `json:"basis"`
	Columns   []Column `json:"columns"`
	Rows      []Row    `json:"rows"`
	Notes     []string `json:"notes"`
	Warnings  []string `json:"warnings"`
	Generated string   `json:"generated"`
}

// ReportParams selects what a report covers.
type ReportParams struct {
	Env      string `json:"env"`
	Currency string `json:"currency"`
	From     string `json:"from"`
	To       string `json:"to"`
	Group    string `json:"group"` // income/expense: category | contact | month | list
}

// ReportInfo lists the available reports.
type ReportInfo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
	Range bool   `json:"range"`
}

// ReportList is shown on the Reports page.
var ReportList = []ReportInfo{
	{"pnl", "Income Statement (Profit & Loss, cash basis)", "Income and expenses by category for a period, and the net result.", true},
	{"income", "Income Report", "Every income entry, grouped by category, customer or month.", true},
	{"expense", "Expense Report", "Every expense, grouped by category, vendor or month.", true},
	{"cashflow", "Cash Flow Report", "Per account: opening balance, money in, money out, transfers and closing balance.", true},
	{"balances", "Account Balance Report", "Every account's balance on a date, in its own currency and converted.", false},
	{"monthly", "Monthly Financial Summary", "One month at a glance: totals, top categories, invoices and budgets.", false},
	{"annual", "Annual Financial Summary", "Month-by-month income, expenses and net result for a year, compared with the year before.", false},
	{"receivables", "Customer Receivables", "What each customer has been billed, has paid and still owes, with ageing.", false},
	{"outstanding", "Outstanding Invoices", "Every unpaid invoice with its due date and days overdue.", false},
	{"exposure", "Currency Exposure Summary", "Money held and owed in each currency, valued today, plus realised and unrealised exchange differences.", false},
	{"budget", "Budget Performance", "Budget, spending and what's left for each budget in a month.", false},
}

const cashBasisNote = "Cash basis: income is counted when it is received and expenses when they are paid. Unpaid invoices and bills are not included here (see Customer Receivables and Outstanding Invoices). Transfers between your own accounts are never income or expenses. This is a cash-flow result, not formal accrual-basis profit."

func (s *Service) normParams(p *ReportParams) error {
	if p.Env == "" {
		p.Env = Business
	}
	if p.Env != All && !ValidEnv(p.Env) {
		return userErr("choose Personal, Business or Consolidated")
	}
	if !ValidCurrency(p.Currency) {
		p.Currency = s.ReportingCurrency(p.Env)
	}
	now := s.Now()
	if p.From == "" {
		p.From = now.Format("2006-01") + "-01"
	}
	if p.To == "" {
		p.To = now.Format(DateFmt)
	}
	if _, err := ParseDate(p.From); err != nil {
		return err
	}
	if _, err := ParseDate(p.To); err != nil {
		return err
	}
	if p.To < p.From {
		return userErr("the end date is before the start date")
	}
	return nil
}

func envLabel(env string) string {
	switch env {
	case Personal:
		return "Personal"
	case Business:
		return "Business"
	}
	return "Consolidated (Personal + Business)"
}

func (s *Service) newReport(id string, p ReportParams) *Report {
	r := &Report{ID: id, Env: p.Env, Currency: p.Currency, From: p.From, To: p.To, Rows: []Row{}, Notes: []string{}, Warnings: []string{},
		Generated: s.Now().Format("2006-01-02 15:04")}
	for _, ri := range ReportList {
		if ri.ID == id {
			r.Title = ri.Title
		}
	}
	return r
}

func envWhere(env, alias string) (string, []any) {
	if env == All || env == "" {
		return "", nil
	}
	return " AND " + alias + "env=?", []any{env}
}

// unconvertedWarning notes entries recorded without exchange rates.
func (s *Service) unconvertedWarning(r *Report, env, cur, from, to string) {
	w, args := envWhere(env, "")
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM fin_transactions WHERE deleted_at IS NULL AND kind<>'transfer' AND `+amtCol(cur)+` IS NULL AND date>=? AND date<=?`+w,
		append([]any{from, to}, args...)...).Scan(&n)
	if n > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%d entr%s recorded while no exchange rate was available can't be shown in %s and are left out. Fix this in Finance › Settings › Exchange rates.", n, map[bool]string{true: "y was", false: "ies were"}[n == 1], cur))
	}
}

type catSum struct {
	ID    int64
	Name  string
	Total int64
	Count int
}

func (s *Service) sumByCategory(env, kind, from, to, cur string) ([]catSum, int64) {
	w, args := envWhere(env, "t.")
	rows, err := s.DB.Query(`SELECT COALESCE(t.category_id,0), COALESCE(c.name,'Uncategorised'), COALESCE(SUM(t.`+amtCol(cur)+`),0), COUNT(*)
		FROM fin_transactions t LEFT JOIN fin_categories c ON c.id=t.category_id
		WHERE t.deleted_at IS NULL AND t.kind=? AND t.date>=? AND t.date<=?`+w+` GROUP BY 1,2 ORDER BY 3 DESC`, append([]any{kind, from, to}, args...)...)
	if err != nil {
		return nil, 0
	}
	defer rows.Close()
	var out []catSum
	var total int64
	for rows.Next() {
		var c catSum
		rows.Scan(&c.ID, &c.Name, &c.Total, &c.Count)
		out = append(out, c)
		total += c.Total
	}
	return out, total
}

// GenerateReport builds a report by id.
func (s *Service) GenerateReport(id string, p ReportParams) (*Report, error) {
	if err := s.normParams(&p); err != nil {
		return nil, err
	}
	switch id {
	case "pnl":
		return s.reportPnL(p), nil
	case "income", "expense":
		return s.reportEntries(id, p), nil
	case "cashflow":
		return s.reportCashflow(p), nil
	case "balances":
		return s.reportBalances(p), nil
	case "monthly":
		return s.reportMonthly(p), nil
	case "annual":
		return s.reportAnnual(p), nil
	case "receivables":
		return s.reportReceivables(p), nil
	case "outstanding":
		return s.reportOutstanding(p), nil
	case "exposure":
		return s.reportExposure(p), nil
	case "budget":
		return s.reportBudget(p), nil
	case "contribution":
		return s.reportContribution(p), nil
	case "check":
		return s.reportCheck(p), nil
	}
	return nil, userErr("unknown report")
}

func periodLabel(from, to string) string {
	f, _ := time.Parse(DateFmt, from)
	t, _ := time.Parse(DateFmt, to)
	return f.Format("2 Jan 2006") + " – " + t.Format("2 Jan 2006")
}

func (s *Service) reportPnL(p ReportParams) *Report {
	r := s.newReport("pnl", p)
	r.Subtitle = envLabel(p.Env) + " · " + periodLabel(p.From, p.To) + " · amounts in " + p.Currency
	r.Basis = cashBasisNote
	r.Columns = []Column{{"label", "", "text"}, {"count", "Entries", "int"}, {"amount", "Amount", "money"}, {"share", "Share", "pct"}}
	inc, incTotal := s.sumByCategory(p.Env, "income", p.From, p.To, p.Currency)
	exp, expTotal := s.sumByCategory(p.Env, "expense", p.From, p.To, p.Currency)
	r.Rows = append(r.Rows, Row{"_style": "head", "label": "Income"})
	for _, c := range inc {
		r.Rows = append(r.Rows, Row{"label": c.Name, "count": c.Count, "amount": c.Total, "share": pctOf(c.Total, incTotal)})
	}
	r.Rows = append(r.Rows, Row{"_style": "sub", "label": "Total income", "amount": incTotal})
	r.Rows = append(r.Rows, Row{"_style": "head", "label": "Expenses"})
	for _, c := range exp {
		r.Rows = append(r.Rows, Row{"label": c.Name, "count": c.Count, "amount": c.Total, "share": pctOf(c.Total, expTotal)})
	}
	r.Rows = append(r.Rows, Row{"_style": "sub", "label": "Total expenses", "amount": expTotal})
	r.Rows = append(r.Rows, Row{"_style": "total", "label": "Net result (income − expenses)", "amount": incTotal - expTotal})
	if incTotal > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("Net margin: %.1f%% of income.", float64(incTotal-expTotal)*100/float64(incTotal)))
	}
	if fx := s.FXDifferences(p); len(fx.Events) > 0 {
		r.Rows = append(r.Rows, Row{"_style": "head", "label": "Exchange rate differences (realised)"},
			Row{"label": "Currency conversions — transfers, withdrawals, P2P", "amount": fx.Transfers},
			Row{"label": "Payments received or paid at a different rate (e.g. Payoneer)", "amount": fx.Payments},
			Row{"_style": "sub", "label": "Total exchange difference", "amount": fx.Total},
			Row{"_style": "total", "label": "Net result after exchange differences", "amount": incTotal - expTotal + fx.Total})
		r.Notes = append(r.Notes, "Exchange differences compare what actually arrived in your account with the market rate on the day (for example Payoneer paying 120 BDT per USD when the market rate was 124). A negative figure is money lost to the rate.")
	}
	r.Notes = append(r.Notes, "Foreign-currency entries use the exchange rates frozen when each entry was recorded.")
	s.unconvertedWarning(r, p.Env, p.Currency, p.From, p.To)
	return r
}

func pctOf(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}

func (s *Service) reportEntries(kind string, p ReportParams) *Report {
	r := s.newReport(kind, p)
	r.Subtitle = envLabel(p.Env) + " · " + periodLabel(p.From, p.To) + " · converted to " + p.Currency + " at each entry's own rate"
	r.Basis = cashBasisNote
	who := "Customer"
	if kind == "expense" {
		who = "Vendor / recipient"
	}
	list, _ := s.ListTransactions(TxFilter{Env: p.Env, Kind: kind, From: p.From, To: p.To, Sort: "date", Limit: 5000})
	rows := list.Rows
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Date < rows[j].Date })
	group := p.Group
	if group == "" {
		group = "category"
	}
	keyOf := func(t Transaction) string {
		switch group {
		case "contact":
			if t.ContactName == "" {
				return "(none)"
			}
			return t.ContactName
		case "month":
			return t.Date[:7]
		case "list":
			return ""
		}
		if t.CategoryName == "" {
			return "Uncategorised"
		}
		return t.CategoryName
	}
	r.Columns = []Column{{"date", "Date", "date"}, {"title", "Description", "text"}, {"category", "Category", "text"}, {"contact", who, "text"},
		{"account", "Account", "text"}, {"original", "Original amount", "text"}, {"amount", "Amount (" + p.Currency + ")", "money"}}
	groups := map[string][]Transaction{}
	order := []string{}
	for _, t := range rows {
		k := keyOf(t)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], t)
	}
	if group == "category" || group == "contact" {
		sort.Strings(order)
	}
	var grand int64
	for _, k := range order {
		if k != "" {
			r.Rows = append(r.Rows, Row{"_style": "head", "date": k})
		}
		var sub int64
		for _, t := range groups[k] {
			v := t.Converted[p.Currency]
			row := Row{"date": t.Date, "title": t.Title, "category": t.CategoryName, "contact": t.ContactName, "account": t.AccountName,
				"original": FormatMoney(int64(t.Amount), t.Currency)}
			if v != nil {
				row["amount"] = *v
				sub += *v
			} else {
				row["amount"] = nil
			}
			r.Rows = append(r.Rows, row)
		}
		if k != "" {
			r.Rows = append(r.Rows, Row{"_style": "sub", "date": "Subtotal " + k, "amount": sub})
		}
		grand += sub
	}
	r.Rows = append(r.Rows, Row{"_style": "total", "date": "Total " + kind, "amount": grand})
	r.Notes = append(r.Notes, fmt.Sprintf("%d entr%s.", len(rows), map[bool]string{true: "y", false: "ies"}[len(rows) == 1]))
	if kind == "income" {
		r.Notes = append(r.Notes, "Invoice payments appear once, as the income they produced; issuing an invoice is not income.")
	}
	s.unconvertedWarning(r, p.Env, p.Currency, p.From, p.To)
	return r
}

func (s *Service) reportCashflow(p ReportParams) *Report {
	r := s.newReport("cashflow", p)
	r.Subtitle = envLabel(p.Env) + " · " + periodLabel(p.From, p.To) + " · each account in its own currency"
	r.Basis = "Money actually moving in and out of each account. Transfers between your accounts are shown separately and are not income or expenses."
	r.Columns = []Column{{"account", "Account", "text"}, {"currency", "Cur.", "text"}, {"opening", "Opening", "money"}, {"in", "Income in", "money"},
		{"out", "Expenses out", "money"}, {"tin", "Transfers in", "money"}, {"tout", "Transfers out", "money"}, {"closing", "Closing", "money"}, {"net", "Change", "money"}}
	accs, _ := s.Accounts(p.Env, "", true)
	dayBefore := mustDate(p.From).AddDate(0, 0, -1).Format(DateFmt)
	type tot struct{ open, in, out, tin, tout, close int64 }
	perCur := map[string]*tot{}
	for _, a := range accs {
		var open int64
		s.DB.QueryRow(`SELECT opening_minor + COALESCE((SELECT SUM(CASE WHEN flow='in' THEN account_amount_minor ELSE -account_amount_minor END) FROM fin_transactions WHERE account_id=? AND deleted_at IS NULL AND date<=?),0) FROM fin_accounts WHERE id=?`,
			a.ID, dayBefore, a.ID).Scan(&open)
		if a.OpeningDate > dayBefore {
			// the opening balance counts only from its own date
			open -= int64(a.Opening)
		}
		var in, out, tin, tout int64
		s.DB.QueryRow(`SELECT COALESCE(SUM(CASE WHEN kind<>'transfer' AND flow='in' THEN account_amount_minor END),0),
			COALESCE(SUM(CASE WHEN kind<>'transfer' AND flow='out' THEN account_amount_minor END),0),
			COALESCE(SUM(CASE WHEN kind='transfer' AND flow='in' THEN account_amount_minor END),0),
			COALESCE(SUM(CASE WHEN kind='transfer' AND flow='out' THEN account_amount_minor END),0)
			FROM fin_transactions WHERE account_id=? AND deleted_at IS NULL AND date>=? AND date<=?`, a.ID, p.From, p.To).Scan(&in, &out, &tin, &tout)
		openAdj := int64(0)
		if a.OpeningDate >= p.From && a.OpeningDate <= p.To {
			openAdj = int64(a.Opening)
		}
		closing := open + openAdj + in - out + tin - tout
		if a.Archived && open == 0 && in == 0 && out == 0 && tin == 0 && tout == 0 && closing == 0 {
			continue
		}
		name := a.Name
		if p.Env == All {
			name += " (" + a.Env + ")"
		}
		if openAdj != 0 {
			name += " — opened " + a.OpeningDate
		}
		r.Rows = append(r.Rows, Row{"account": name, "currency": a.Currency, "_cur": a.Currency, "opening": open + openAdj, "in": in, "out": out, "tin": tin, "tout": tout, "closing": closing, "net": closing - open - openAdj})
		t := perCur[a.Currency]
		if t == nil {
			t = &tot{}
			perCur[a.Currency] = t
		}
		t.open += open + openAdj
		t.in += in
		t.out += out
		t.tin += tin
		t.tout += tout
		t.close += closing
	}
	for _, c := range Currencies {
		if t := perCur[c]; t != nil {
			r.Rows = append(r.Rows, Row{"_style": "total", "_cur": c, "account": "Total " + c + " accounts", "currency": c, "opening": t.open, "in": t.in, "out": t.out, "tin": t.tin, "tout": t.tout, "closing": t.close, "net": t.close - t.open})
		}
	}
	r.Notes = append(r.Notes, "Fees charged on transfers are expenses and appear under 'Expenses out'.")
	return r
}

func mustDate(d string) time.Time {
	t, _ := time.Parse(DateFmt, d)
	return t
}

func (s *Service) reportBalances(p ReportParams) *Report {
	r := s.newReport("balances", p)
	asOf := p.To
	r.From = ""
	fx := s.CurrentFX()
	r.Subtitle = envLabel(p.Env) + " · balances on " + mustDate(asOf).Format("2 Jan 2006")
	r.Basis = fmt.Sprintf("Balances are in each account's own currency. The %s column converts them at today's rate (1 USD = %s BDT = %s AUD, %s %s) for comparison only; it is a valuation, not a recorded amount.",
		p.Currency, fx.USDBDT, fx.USDAUD, fx.Source, shortTime(fx.AsOf))
	r.Columns = []Column{{"account", "Account", "text"}, {"type", "Type", "text"}, {"env", "Ledger", "text"}, {"currency", "Cur.", "text"}, {"balance", "Balance", "money"}, {"converted", "In " + p.Currency + " (today's rate)", "money"}}
	accs, _ := s.Accounts(p.Env, asOf, true)
	var total int64
	missing := false
	for _, a := range accs {
		if a.Archived && a.Balance == 0 {
			continue
		}
		row := Row{"account": a.Name, "type": a.Type, "env": a.Env, "currency": a.Currency, "balance": int64(a.Balance), "_cur": a.Currency}
		if v, err := fx.Convert(int64(a.Balance), a.Currency, p.Currency); err == nil && (fx.Valid() || a.Currency == p.Currency) {
			row["converted"] = Cell{v, p.Currency}
			total += v
		} else {
			missing = true
		}
		r.Rows = append(r.Rows, row)
	}
	r.Rows = append(r.Rows, Row{"_style": "total", "account": "Total (" + p.Currency + ", today's rate)", "converted": Cell{total, p.Currency}})
	if missing {
		r.Warnings = append(r.Warnings, "No exchange rate is available yet, so some balances couldn't be converted.")
	}
	if fx.Source == "cached" {
		r.Warnings = append(r.Warnings, "Converted using cached rates from "+shortTime(fx.AsOf)+" (offline or not refreshed recently).")
	}
	return r
}

// Cell carries a money value in a currency other than the row's.
type Cell struct {
	V   int64  `json:"v"`
	Cur string `json:"cur"`
}

func shortTime(ts string) string {
	t := store.ParseTime(ts)
	if t.IsZero() {
		return ts
	}
	return t.Local().Format("2 Jan 2006 15:04")
}

func (s *Service) reportMonthly(p ReportParams) *Report {
	month := p.From[:7]
	p.From = month + "-01"
	p.To = mustDate(p.From).AddDate(0, 1, -1).Format(DateFmt)
	r := s.newReport("monthly", p)
	r.Subtitle = envLabel(p.Env) + " · " + mustDate(p.From).Format("January 2006") + " · " + p.Currency
	r.Basis = cashBasisNote
	r.Columns = []Column{{"label", "", "text"}, {"amount", "Amount", "money"}, {"extra", "", "text"}}
	inc, incT := s.sumByCategory(p.Env, "income", p.From, p.To, p.Currency)
	exp, expT := s.sumByCategory(p.Env, "expense", p.From, p.To, p.Currency)
	prevFrom := mustDate(p.From).AddDate(0, -1, 0).Format(DateFmt)
	prevTo := mustDate(p.From).AddDate(0, 0, -1).Format(DateFmt)
	_, pInc := s.sumByCategory(p.Env, "income", prevFrom, prevTo, p.Currency)
	_, pExp := s.sumByCategory(p.Env, "expense", prevFrom, prevTo, p.Currency)
	chg := func(a, b int64) string {
		if b == 0 {
			return ""
		}
		return fmt.Sprintf("%+.0f%% vs previous month", float64(a-b)*100/float64(b))
	}
	r.Rows = append(r.Rows, Row{"_style": "head", "label": "Totals"},
		Row{"label": "Income", "amount": incT, "extra": chg(incT, pInc)},
		Row{"label": "Expenses", "amount": expT, "extra": chg(expT, pExp)},
		Row{"_style": "total", "label": "Net result", "amount": incT - expT, "extra": chg(incT-expT, pInc-pExp)})
	top := func(title string, list []catSum) {
		r.Rows = append(r.Rows, Row{"_style": "head", "label": title})
		for i, c := range list {
			if i >= 8 {
				break
			}
			r.Rows = append(r.Rows, Row{"label": c.Name, "amount": c.Total, "extra": fmt.Sprintf("%d entr%s", c.Count, map[bool]string{true: "y", false: "ies"}[c.Count == 1])})
		}
		if len(list) == 0 {
			r.Rows = append(r.Rows, Row{"label": "None", "extra": ""})
		}
	}
	top("Top income categories", inc)
	top("Top expense categories", exp)
	if p.Env != Personal {
		var issued, issuedN int64
		invs, _ := s.Invoices(InvoiceFilter{From: p.From, To: p.To, Limit: 5000})
		fxNow := s.CurrentFX()
		for _, v := range invs {
			if v.StoredStatus == "draft" || v.StoredStatus == "cancelled" {
				continue
			}
			issuedN++
			if c, err := fxNow.Convert(int64(v.Totals.Total), v.Currency, p.Currency); err == nil {
				issued += c
			}
		}
		var collected int64
		w, args := envWhere(Business, "")
		s.DB.QueryRow(`SELECT COALESCE(SUM(`+amtCol(p.Currency)+`),0) FROM fin_transactions WHERE deleted_at IS NULL AND invoice_id IS NOT NULL AND date>=? AND date<=?`+w,
			append([]any{p.From, p.To}, args...)...).Scan(&collected)
		r.Rows = append(r.Rows, Row{"_style": "head", "label": "Invoices"},
			Row{"label": fmt.Sprintf("Issued this month (%d)", issuedN), "amount": issued, "extra": "valued at today's rate"},
			Row{"label": "Payments collected this month", "amount": collected, "extra": "included in income"})
	}
	buds, _ := s.Budgets(p.Env, p.From)
	if len(buds) > 0 {
		r.Rows = append(r.Rows, Row{"_style": "head", "label": "Budgets"})
		for _, b := range buds {
			if !b.Active || b.Period != "monthly" {
				continue
			}
			name := b.CategoryName
			if name == "" {
				name = "All expenses"
			}
			r.Rows = append(r.Rows, Row{"label": name + " (" + b.Currency + ")", "amount": Cell{int64(b.Spent), b.Currency}, "extra": fmt.Sprintf("%d%% of %s", b.Percent, FormatMoney(int64(b.Amount), b.Currency))})
		}
	}
	s.unconvertedWarning(r, p.Env, p.Currency, p.From, p.To)
	return r
}

func (s *Service) reportAnnual(p ReportParams) *Report {
	year := p.From[:4]
	if p.Group != "" && len(p.Group) == 4 {
		year = p.Group
	}
	p.From, p.To = year+"-01-01", year+"-12-31"
	r := s.newReport("annual", p)
	r.Subtitle = envLabel(p.Env) + " · " + year + " · " + p.Currency
	r.Basis = cashBasisNote
	r.Columns = []Column{{"month", "Month", "text"}, {"income", "Income", "money"}, {"expense", "Expenses", "money"}, {"net", "Net", "money"}, {"cumulative", "Cumulative net", "money"}, {"prevNet", "Net last year", "money"}}
	w, args := envWhere(p.Env, "")
	monthSums := func(y string) map[string][2]int64 {
		out := map[string][2]int64{}
		rows, err := s.DB.Query(`SELECT substr(date,1,7), COALESCE(SUM(CASE WHEN kind='income' THEN `+amtCol(p.Currency)+` END),0), COALESCE(SUM(CASE WHEN kind='expense' THEN `+amtCol(p.Currency)+` END),0)
			FROM fin_transactions WHERE deleted_at IS NULL AND kind<>'transfer' AND date>=? AND date<=?`+w+` GROUP BY 1`, append([]any{y + "-01-01", y + "-12-31"}, args...)...)
		if err != nil {
			return out
		}
		defer rows.Close()
		for rows.Next() {
			var m string
			var i, e int64
			rows.Scan(&m, &i, &e)
			out[m[5:]] = [2]int64{i, e}
		}
		return out
	}
	cur := monthSums(year)
	py := fmt.Sprintf("%04d", atoiSafe(year)-1)
	prev := monthSums(py)
	var ti, te, cum, tp int64
	for m := 1; m <= 12; m++ {
		k := fmt.Sprintf("%02d", m)
		v := cur[k]
		pv := prev[k]
		cum += v[0] - v[1]
		ti += v[0]
		te += v[1]
		tp += pv[0] - pv[1]
		r.Rows = append(r.Rows, Row{"month": time.Month(m).String(), "income": v[0], "expense": v[1], "net": v[0] - v[1], "cumulative": cum, "prevNet": pv[0] - pv[1]})
	}
	r.Rows = append(r.Rows, Row{"_style": "total", "month": "Year " + year, "income": ti, "expense": te, "net": ti - te, "cumulative": cum, "prevNet": tp})
	if tp != 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("Net result %+.0f%% compared with %s.", float64((ti-te)-tp)*100/abs64f(tp), py))
	}
	s.unconvertedWarning(r, p.Env, p.Currency, p.From, p.To)
	return r
}

func abs64f(v int64) float64 {
	if v < 0 {
		return float64(-v)
	}
	return float64(v)
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func (s *Service) reportReceivables(p ReportParams) *Report {
	r := s.newReport("receivables", p)
	r.Env = Business
	r.From = ""
	asOf := s.Today()
	r.Subtitle = "Business · as of " + mustDate(asOf).Format("2 Jan 2006") + " · in each invoice's currency"
	r.Basis = "Receivables are issued invoices not yet fully paid. They are money owed to you, not cash in your accounts."
	r.Columns = []Column{{"customer", "Customer", "text"}, {"currency", "Cur.", "text"}, {"invoices", "Invoices", "int"}, {"billed", "Billed", "money"}, {"paid", "Paid", "money"},
		{"outstanding", "Outstanding", "money"}, {"current", "Not yet due", "money"}, {"d30", "1–30 days", "money"}, {"d60", "31–60", "money"}, {"d90", "61–90", "money"}, {"d90p", "90+", "money"}}
	invs, _ := s.Invoices(InvoiceFilter{Limit: 5000})
	type key struct{ cust, cur string }
	type agg struct {
		n                                           int
		billed, paid, out, cur, a30, a60, a90, a90p int64
	}
	m := map[key]*agg{}
	var keys []key
	tot := map[string]*agg{}
	for _, v := range invs {
		if v.StoredStatus == "draft" || v.StoredStatus == "cancelled" {
			continue
		}
		name := v.CustomerName
		if v.CustomerCompany != "" {
			name += " (" + v.CustomerCompany + ")"
		}
		k := key{name, v.Currency}
		a := m[k]
		if a == nil {
			a = &agg{}
			m[k] = a
			keys = append(keys, k)
		}
		t := tot[v.Currency]
		if t == nil {
			t = &agg{}
			tot[v.Currency] = t
		}
		for _, x := range []*agg{a, t} {
			x.n++
			x.billed += int64(v.Totals.Total)
			x.paid += int64(v.Paid)
			x.out += int64(v.Outstanding)
			if v.Outstanding > 0 {
				d := daysBetween(v.DueDate, asOf)
				switch {
				case d <= 0:
					x.cur += int64(v.Outstanding)
				case d <= 30:
					x.a30 += int64(v.Outstanding)
				case d <= 60:
					x.a60 += int64(v.Outstanding)
				case d <= 90:
					x.a90 += int64(v.Outstanding)
				default:
					x.a90p += int64(v.Outstanding)
				}
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]].out != m[keys[j]].out {
			return m[keys[i]].out > m[keys[j]].out
		}
		return keys[i].cust < keys[j].cust
	})
	for _, k := range keys {
		a := m[k]
		r.Rows = append(r.Rows, Row{"customer": k.cust, "currency": k.cur, "_cur": k.cur, "invoices": a.n, "billed": a.billed, "paid": a.paid, "outstanding": a.out,
			"current": a.cur, "d30": a.a30, "d60": a.a60, "d90": a.a90, "d90p": a.a90p})
	}
	for _, c := range Currencies {
		if a := tot[c]; a != nil {
			r.Rows = append(r.Rows, Row{"_style": "total", "_cur": c, "customer": "Total " + c, "currency": c, "invoices": a.n, "billed": a.billed, "paid": a.paid, "outstanding": a.out,
				"current": a.cur, "d30": a.a30, "d60": a.a60, "d90": a.a90, "d90p": a.a90p})
		}
	}
	if len(keys) == 0 {
		r.Notes = append(r.Notes, "No issued invoices yet.")
	}
	return r
}

func (s *Service) reportOutstanding(p ReportParams) *Report {
	r := s.newReport("outstanding", p)
	r.Env = Business
	r.From = ""
	r.Subtitle = "Business · as of " + mustDate(s.Today()).Format("2 Jan 2006")
	r.Basis = "Issued invoices with money still owed, oldest due date first."
	r.Columns = []Column{{"number", "Invoice", "text"}, {"customer", "Customer", "text"}, {"issue", "Issued", "date"}, {"due", "Due", "date"}, {"status", "Status", "text"},
		{"days", "Days overdue", "int"}, {"currency", "Cur.", "text"}, {"total", "Total", "money"}, {"paid", "Paid", "money"}, {"outstanding", "Outstanding", "money"}}
	invs, _ := s.Invoices(InvoiceFilter{Status: "open", Limit: 5000})
	sort.Slice(invs, func(i, j int) bool { return invs[i].DueDate < invs[j].DueDate })
	tot := map[string]int64{}
	for _, v := range invs {
		r.Rows = append(r.Rows, Row{"number": v.Number, "customer": v.CustomerName, "issue": v.IssueDate, "due": v.DueDate, "status": statusLabel(v.Status),
			"days": v.DaysOverdue, "currency": v.Currency, "_cur": v.Currency, "total": int64(v.Totals.Total), "paid": int64(v.Paid), "outstanding": int64(v.Outstanding)})
		tot[v.Currency] += int64(v.Outstanding)
	}
	for _, c := range Currencies {
		if v, ok := tot[c]; ok {
			r.Rows = append(r.Rows, Row{"_style": "total", "_cur": c, "number": "Total " + c, "currency": c, "outstanding": v})
		}
	}
	if len(invs) == 0 {
		r.Notes = append(r.Notes, "Nothing outstanding — every issued invoice is paid.")
	}
	return r
}

func statusLabel(s string) string {
	return map[string]string{"draft": "Draft", "sent": "Sent", "partial": "Partially paid", "paid": "Paid", "overdue": "Overdue", "cancelled": "Cancelled", "open": "Unpaid"}[s]
}

// exposure computes, per currency, what is held and owed and its value.
func (s *Service) reportExposure(p ReportParams) *Report {
	r := s.newReport("exposure", p)
	r.From = ""
	fx := s.CurrentFX()
	r.Subtitle = envLabel(p.Env) + " · as of " + mustDate(s.Today()).Format("2 Jan 2006") + " · valued in " + p.Currency
	r.Basis = "Net position = cash in accounts + money owed to you − money you owe, in each currency. 'Value today' uses current rates; 'Value when recorded' uses the rates frozen with each entry. The difference is the unrealised exchange gain or loss — it becomes real only when the money is converted. Realised differences are listed separately below."
	r.Columns = []Column{{"currency", "Currency", "text"}, {"cash", "Cash in accounts", "money"}, {"recv", "Receivables", "money"}, {"pay", "Payables", "money"},
		{"net", "Net position", "money"}, {"today", "Value today (" + p.Currency + ")", "money"}, {"hist", "Value when recorded", "money"}, {"unreal", "Unrealised difference", "money"}}
	cash := map[string]int64{}
	hist := map[string]int64{}
	histOK := map[string]bool{BDT: true, USD: true, AUD: true}
	accs, _ := s.Accounts(p.Env, "", true)
	for _, a := range accs {
		cash[a.Currency] += int64(a.Balance)
		// historical cost: opening at the account's creation rates + each movement at its own rates
		afx := a.FX
		if v, err := afx.Convert(int64(a.Opening), a.Currency, p.Currency); err == nil && (afx.Valid() || a.Currency == p.Currency) {
			hist[a.Currency] += v
		} else if a.Opening != 0 {
			histOK[a.Currency] = false
		}
		rows, err := s.DB.Query(`SELECT flow, account_amount_minor, fx_usd_bdt, fx_usd_aud FROM fin_transactions WHERE account_id=? AND deleted_at IS NULL`, a.ID)
		if err != nil {
			continue
		}
		for rows.Next() {
			var flow string
			var amt int64
			var f FX
			rows.Scan(&flow, &amt, &f.USDBDT, &f.USDAUD)
			v, err := f.Convert(amt, a.Currency, p.Currency)
			if err != nil || (!f.Valid() && a.Currency != p.Currency) {
				histOK[a.Currency] = false
				continue
			}
			if flow == "out" {
				v = -v
			}
			hist[a.Currency] += v
		}
		rows.Close()
	}
	recv := s.receivables(p.Env)
	pay := s.payables(p.Env)
	// receivables/payables at the rates of their issue
	if p.Env != Personal {
		invs, _ := s.Invoices(InvoiceFilter{Status: "open", Limit: 5000})
		for _, v := range invs {
			if c, err := v.FX.Convert(int64(v.Outstanding), v.Currency, p.Currency); err == nil && (v.FX.Valid() || v.Currency == p.Currency) {
				hist[v.Currency] += c
			} else {
				histOK[v.Currency] = false
			}
		}
	}
	bills, _ := s.Bills(p.Env, "unpaid", "")
	for _, b := range bills {
		var f FX
		s.DB.QueryRow(`SELECT fx_usd_bdt, fx_usd_aud FROM fin_bills WHERE id=?`, b.ID).Scan(&f.USDBDT, &f.USDAUD)
		if c, err := f.Convert(int64(b.Outstanding), b.Currency, p.Currency); err == nil && (f.Valid() || b.Currency == p.Currency) {
			hist[b.Currency] -= c
		} else {
			histOK[b.Currency] = false
		}
	}
	var tToday, tHist int64
	for _, c := range Currencies {
		net := cash[c] + recv[c] - pay[c]
		if cash[c] == 0 && recv[c] == 0 && pay[c] == 0 {
			continue
		}
		row := Row{"currency": c, "_cur": c, "cash": cash[c], "recv": recv[c], "pay": pay[c], "net": net}
		if v, err := fx.Convert(net, c, p.Currency); err == nil && (fx.Valid() || c == p.Currency) {
			row["today"] = Cell{v, p.Currency}
			tToday += v
			if histOK[c] {
				row["hist"] = Cell{hist[c], p.Currency}
				row["unreal"] = Cell{v - hist[c], p.Currency}
				tHist += hist[c]
			}
		}
		r.Rows = append(r.Rows, row)
	}
	r.Rows = append(r.Rows, Row{"_style": "total", "currency": "Total", "today": Cell{tToday, p.Currency}, "hist": Cell{tHist, p.Currency}, "unreal": Cell{tToday - tHist, p.Currency}})
	// realised differences
	rfx := s.FXDifferences(ReportParams{Env: p.Env, Currency: p.Currency, From: "1970-01-01", To: s.Today()})
	inv := s.realisedInvoiceFX(p.Currency)
	r.Rows = append(r.Rows, Row{"_style": "head", "currency": "Realised exchange differences (all time)"},
		Row{"currency": "Currency transfers, withdrawals and P2P", "_style": "note", "unreal": Cell{rfx.Transfers, p.Currency}},
		Row{"currency": "Payments received/paid at a different rate", "_style": "note", "unreal": Cell{rfx.Payments, p.Currency}},
		Row{"currency": "Foreign-currency invoice payments", "_style": "note", "unreal": Cell{inv, p.Currency}})
	r.Notes = append(r.Notes,
		"Currency transfers: the value received minus the value sent, each at its own frozen rate (includes any provider margin).",
		"Payments at a different rate: what actually arrived in (or left) the account versus the market rate on the day — for example Payoneer's rate versus the live rate.",
		"Invoice payments: each payment valued at the rate on the day it was received minus the same amount at the rate when the invoice was issued.")
	if fx.Source == "cached" || fx.Source == "none" {
		r.Warnings = append(r.Warnings, "Today's values use cached rates from "+shortTime(fx.AsOf)+". Refresh rates when you're online.")
	}
	for _, c := range Currencies {
		if !histOK[c] {
			r.Warnings = append(r.Warnings, "Some "+c+" entries have no frozen rate, so their 'value when recorded' is incomplete.")
		}
	}
	return r
}

// realisedInvoiceFX compares each foreign invoice payment's value on the day it
// was received with its value at the invoice's issue rates.
func (s *Service) realisedInvoiceFX(cur string) int64 {
	rows, err := s.DB.Query(`SELECT t.amount_minor, t.currency, t.fx_usd_bdt, t.fx_usd_aud, i.fx_usd_bdt, i.fx_usd_aud FROM fin_transactions t JOIN fin_invoices i ON i.id=t.invoice_id
		WHERE t.deleted_at IS NULL AND t.currency<>?`, cur)
	if err != nil {
		return 0
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var amt int64
		var c string
		var pf, inf FX
		rows.Scan(&amt, &c, &pf.USDBDT, &pf.USDAUD, &inf.USDBDT, &inf.USDAUD)
		if !pf.Valid() || !inf.Valid() {
			continue
		}
		a, e1 := pf.Convert(amt, c, cur)
		b, e2 := inf.Convert(amt, c, cur)
		if e1 == nil && e2 == nil {
			total += a - b
		}
	}
	return total
}

func (s *Service) reportBudget(p ReportParams) *Report {
	r := s.newReport("budget", p)
	r.Subtitle = envLabel(p.Env) + " · " + mustDate(p.From).Format("January 2006") + " (monthly budgets) and active custom budgets"
	r.Basis = "Spending is converted to each budget's currency at the rates frozen with each expense."
	r.Columns = []Column{{"budget", "Budget", "text"}, {"period", "Period", "text"}, {"currency", "Cur.", "text"}, {"amount", "Budget", "money"}, {"spent", "Spent", "money"},
		{"remaining", "Remaining", "money"}, {"pct", "Used", "pct"}, {"state", "Status", "text"}}
	buds, _ := s.Budgets(p.Env, p.From)
	for _, b := range buds {
		if !b.Active {
			continue
		}
		name := b.CategoryName
		if name == "" {
			name = "All expenses"
		}
		if b.Name != "" {
			name = b.Name + " — " + name
		}
		if p.Env == All {
			name += " (" + b.Env + ")"
		}
		state := map[string]string{"ok": "On track", "warn": "Close to limit", "over": "Over budget"}[b.State]
		r.Rows = append(r.Rows, Row{"budget": name, "period": b.PeriodFrom + " – " + b.PeriodTo, "currency": b.Currency, "_cur": b.Currency, "amount": int64(b.Amount),
			"spent": int64(b.Spent), "remaining": int64(b.Remaining), "pct": float64(b.Percent), "state": state})
		if b.Unconverted > 0 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s: %d expense(s) without exchange rates aren't counted.", name, b.Unconverted))
		}
	}
	if len(r.Rows) == 0 {
		r.Notes = append(r.Notes, "No active budgets. Create one in Finance › Budgets.")
	}
	return r
}

// ---------------------------------------------------------------- dashboard

// KPI is a headline figure with comparison and method.
type KPI struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Value    int64  `json:"value"`
	Prev     *int64 `json:"prev,omitempty"`
	Currency string `json:"currency"`
	Good     string `json:"good"` // up | down (which direction is good)
	Method   string `json:"method"`
	Link     string `json:"link"`
	Note     string `json:"note,omitempty"`
}

// Dashboard builds the finance dashboard for a period.
func (s *Service) Dashboard(env, from, to, cur string) (map[string]any, error) {
	p := ReportParams{Env: env, From: from, To: to, Currency: cur}
	if err := s.normParams(&p); err != nil {
		return nil, err
	}
	env, from, to, cur = p.Env, p.From, p.To, p.Currency
	fx := s.CurrentFX()
	days := daysBetween(from, to) + 1
	pTo := mustDate(from).AddDate(0, 0, -1).Format(DateFmt)
	pFrom := mustDate(from).AddDate(0, 0, -days).Format(DateFmt)
	_, inc := s.sumByCategory(env, "income", from, to, cur)
	expCats, exp := s.sumByCategory(env, "expense", from, to, cur)
	_, pinc := s.sumByCategory(env, "income", pFrom, pTo, cur)
	_, pexp := s.sumByCategory(env, "expense", pFrom, pTo, cur)
	pnet := pinc - pexp

	conv := func(m map[string]int64) (int64, bool) {
		var t int64
		ok := true
		for c, v := range m {
			x, err := fx.Convert(v, c, cur)
			if err != nil || (!fx.Valid() && c != cur) {
				ok = false
				continue
			}
			t += x
		}
		return t, ok
	}
	accs, _ := s.Accounts(env, "", false)
	bal := map[string]int64{}
	for _, a := range accs {
		bal[a.Currency] += int64(a.Balance)
	}
	balT, balOK := conv(bal)
	recv := s.receivables(env)
	recvT, recvOK := conv(recv)
	pay := s.payables(env)
	payT, payOK := conv(pay)

	rateNote := ""
	if fx.Source == "cached" {
		rateNote = "Converted with cached rates from " + shortTime(fx.AsOf)
	} else if fx.Source == "none" {
		rateNote = "No exchange rates yet — foreign amounts aren't converted"
	} else if fx.Source == "manual" {
		rateNote = "Converted with your manual rates"
	}
	frozen := "Sum of entries in the period, each converted to " + cur + " at the rate frozen when it was recorded."
	kpis := []KPI{
		{Key: "income", Label: "Income", Value: inc, Prev: &pinc, Currency: cur, Good: "up", Method: "Money received in the period (cash basis). " + frozen, Link: "transactions?kind=income"},
		{Key: "expense", Label: "Expenses", Value: exp, Prev: &pexp, Currency: cur, Good: "down", Method: "Money paid out in the period, including fees. Transfers are excluded. " + frozen, Link: "transactions?kind=expense"},
		{Key: "net", Label: "Net cash flow", Value: inc - exp, Prev: &pnet, Currency: cur, Good: "up", Method: "Income minus expenses for the period. Cash basis — not accrual profit.", Link: "reports?id=pnl"},
		{Key: "balance", Label: "Cash in accounts", Value: balT, Currency: cur, Good: "up", Method: "Current balance of every active account, converted at today's rate.", Link: "accounts", Note: rateNote},
	}
	if env != Personal {
		kpis = append(kpis, KPI{Key: "receivables", Label: "Owed to you", Value: recvT, Currency: cur, Good: "down", Method: "Unpaid balance of issued invoices, converted at today's rate. Not cash yet.", Link: "invoices?status=open", Note: rateNote})
	}
	kpis = append(kpis, KPI{Key: "payables", Label: "You owe", Value: payT, Currency: cur, Good: "down", Method: "Unpaid bills, converted at today's rate.", Link: "bills", Note: rateNote})
	if !balOK || !recvOK || !payOK {
		for i := range kpis {
			if kpis[i].Note == "" && (kpis[i].Key == "balance" || kpis[i].Key == "receivables" || kpis[i].Key == "payables") {
				kpis[i].Note = "Some foreign amounts couldn't be converted (no rate)"
			}
		}
	}

	// 12-month trend ending at `to`
	trendFrom := mustDate(to[:7]+"-01").AddDate(0, -11, 0).Format(DateFmt)
	w, args := envWhere(env, "")
	trend := []map[string]any{}
	tm := map[string][2]int64{}
	rows, err := s.DB.Query(`SELECT substr(date,1,7), COALESCE(SUM(CASE WHEN kind='income' THEN `+amtCol(cur)+` END),0), COALESCE(SUM(CASE WHEN kind='expense' THEN `+amtCol(cur)+` END),0)
		FROM fin_transactions WHERE deleted_at IS NULL AND kind<>'transfer' AND date>=? AND date<=?`+w+` GROUP BY 1`, append([]any{trendFrom, to}, args...)...)
	if err == nil {
		for rows.Next() {
			var m string
			var i, e int64
			rows.Scan(&m, &i, &e)
			tm[m] = [2]int64{i, e}
		}
		rows.Close()
	}
	for i := 0; i < 12; i++ {
		m := mustDate(trendFrom).AddDate(0, i, 0).Format("2006-01")
		trend = append(trend, map[string]any{"month": m, "income": tm[m][0], "expense": tm[m][1]})
	}
	cats := []map[string]any{}
	var other int64
	for i, c := range expCats {
		if i < 7 {
			cats = append(cats, map[string]any{"id": c.ID, "name": c.Name, "amount": c.Total})
		} else {
			other += c.Total
		}
	}
	if other > 0 {
		cats = append(cats, map[string]any{"id": 0, "name": "Other categories", "amount": other})
	}
	recent, _ := s.ListTransactions(TxFilter{Env: env, Limit: 8})
	upcoming, _ := s.UpcomingItems(env, 30)
	if len(upcoming) > 12 {
		upcoming = upcoming[:12]
	}
	overdue := []Invoice{}
	if env != Personal {
		overdue, _ = s.Invoices(InvoiceFilter{Status: "overdue", Limit: 10})
	}
	budgets, _ := s.Budgets(env, to)
	alerts := []Budget{}
	for _, b := range budgets {
		if b.Active && b.State != "ok" {
			alerts = append(alerts, b)
		}
	}
	balances := []map[string]any{}
	for _, a := range accs {
		row := map[string]any{"id": a.ID, "name": a.Name, "env": a.Env, "type": a.Type, "currency": a.Currency, "balance": int64(a.Balance)}
		if v, err := fx.Convert(int64(a.Balance), a.Currency, cur); err == nil && (fx.Valid() || a.Currency == cur) {
			row["converted"] = v
		}
		balances = append(balances, row)
	}
	return map[string]any{
		"env": env, "from": from, "to": to, "prevFrom": pFrom, "prevTo": pTo, "currency": cur,
		"kpis": kpis, "trend": trend, "expenseByCategory": cats, "recent": recent.Rows, "upcoming": upcoming, "overdue": overdue,
		"budgetAlerts": alerts, "balances": balances, "rates": fx, "ratesStale": fx.Source == "cached" || fx.Source == "none",
		"unconverted": recent.Unconvert + 0, "missingConversions": s.MissingConversions(),
		"between": s.Between(), "receivablesByCurrency": recv, "payablesByCurrency": pay, "fx": s.FXDifferences(p).recent(6),
	}, nil
}

// ---------------------------------------------------------------- search

// SearchHit is a finance search result.
type SearchHit struct {
	Kind   string `json:"kind"` // transaction | invoice | contact | bill
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Env    string `json:"env"`
	Date   string `json:"date,omitempty"`
}

// Search looks through transactions, invoices, bills and contacts.
func (s *Service) Search(q string, limit int) []SearchHit {
	q = strings.TrimSpace(q)
	out := []SearchHit{}
	if len(q) < 2 {
		return out
	}
	if limit <= 0 {
		limit = 40
	}
	invs, _ := s.Invoices(InvoiceFilter{Query: q, Limit: 15})
	for _, v := range invs {
		out = append(out, SearchHit{"invoice", v.ID, v.Number + " — " + v.CustomerName, statusLabel(v.Status) + " · " + FormatMoney(int64(v.Totals.Total), v.Currency) + " · due " + v.DueDate, Business, v.IssueDate})
	}
	cs, _ := s.Contacts("", "", q, false)
	for i, c := range cs {
		if i >= 10 {
			break
		}
		out = append(out, SearchHit{"contact", c.ID, c.Name, strings.TrimSpace(c.Kind + " · " + c.Company + " " + c.Email), c.Env, ""})
	}
	bills, _ := s.Bills("", "", q)
	for i, b := range bills {
		if i >= 10 {
			break
		}
		out = append(out, SearchHit{"bill", b.ID, b.Title, b.VendorName + " · " + FormatMoney(int64(b.Amount), b.Currency) + " · due " + b.DueDate, b.Env, b.IssueDate})
	}
	txs, _ := s.ListTransactions(TxFilter{Query: q, Limit: limit})
	for _, t := range txs.Rows {
		sign := "+"
		if t.Flow == "out" {
			sign = "−"
		}
		out = append(out, SearchHit{"transaction", t.ID, t.Title, t.Date + " · " + sign + FormatMoney(int64(t.Amount), t.Currency) + " · " + t.AccountName + strings.TrimSuffix(" · "+t.CategoryName, " · "), t.Env, t.Date})
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

var _ = sql.ErrNoRows

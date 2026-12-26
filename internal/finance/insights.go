package finance

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Everything here is arithmetic on your own ledger, done on this PC.

// CashEvent is money expected in or out on a date.
type CashEvent struct {
	Date     string `json:"date"`
	Title    string `json:"title"`
	Type     string `json:"type"` // recurring | bill | invoice
	Amount   int64  `json:"amount"`
	Late     bool   `json:"late"`
	Currency string `json:"-"`
}

// CashPoint is a projected balance.
type CashPoint struct {
	Date     string `json:"date"`
	Known    int64  `json:"known"`    // only scheduled money
	Expected int64  `json:"expected"` // scheduled money minus your usual everyday spending
}

// CashForecast projects cash in accounts.
type CashForecast struct {
	Currency   string      `json:"currency"`
	Start      int64       `json:"start"`
	Points     []CashPoint `json:"points"`
	Events     []CashEvent `json:"events"`
	DailySpend int64       `json:"dailySpend"` // everyday spending not covered by schedules
	Lowest     int64       `json:"lowest"`
	LowestOn   string      `json:"lowestOn"`
	NegativeOn string      `json:"negativeOn,omitempty"`
	End        int64       `json:"end"`
	Notes      []string    `json:"notes"`
}

// Forecast projects cash for the next days: today's balances plus unpaid
// invoices, bills and recurring items, minus typical everyday spending.
func (s *Service) Forecast(env, cur string, days int) (*CashForecast, error) {
	if cur == "" {
		cur = s.ReportingCurrency(env)
	}
	if !ValidCurrency(cur) {
		return nil, userErr("choose a currency")
	}
	if days < 7 || days > 366 {
		days = 90
	}
	fx := s.CurrentFX()
	f := &CashForecast{Currency: cur, Points: []CashPoint{}, Events: []CashEvent{}, Notes: []string{}}
	skipped := 0
	conv := func(v int64, c string) (int64, bool) {
		if c == cur {
			return v, true
		}
		if !fx.Valid() {
			skipped++
			return 0, false
		}
		x, err := fx.Convert(v, c, cur)
		return x, err == nil
	}
	accs, err := s.Accounts(env, "", false)
	if err != nil {
		return nil, err
	}
	for _, a := range accs {
		if v, ok := conv(int64(a.Balance), a.Currency); ok {
			f.Start += v
		}
	}
	now := s.Now()
	today := s.Today()
	items, err := s.upcoming(env, days, 400)
	if err != nil {
		return nil, err
	}
	byDay := map[string]int64{}
	for _, it := range items {
		v, ok := conv(int64(it.Amount), it.Currency)
		if !ok {
			continue
		}
		if it.Kind == "expense" {
			v = -v
		}
		d := it.Date
		if it.Overdue {
			// overdue bills are assumed paid now, late clients in two weeks
			d = today
			if it.Type == "invoice" {
				d = now.AddDate(0, 0, 14).Format(DateFmt)
			}
		}
		byDay[d] += v
		f.Events = append(f.Events, CashEvent{Date: d, Title: it.Title, Type: it.Type, Amount: v, Late: it.Overdue})
	}
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].Date < f.Events[j].Date })
	f.DailySpend = s.everydaySpend(env, cur)
	bal, exp := f.Start, f.Start
	f.Lowest, f.LowestOn = f.Start, today
	for i := 0; i <= days; i++ {
		d := now.AddDate(0, 0, i).Format(DateFmt)
		bal += byDay[d]
		exp += byDay[d]
		if i > 0 {
			exp -= f.DailySpend
		}
		f.Points = append(f.Points, CashPoint{d, bal, exp})
		if exp < f.Lowest {
			f.Lowest, f.LowestOn = exp, d
		}
		if exp < 0 && f.NegativeOn == "" && f.Start >= 0 {
			f.NegativeOn = d
		}
	}
	f.End = exp
	if skipped > 0 {
		f.Notes = append(f.Notes, "Some foreign amounts were left out because there is no exchange rate yet.")
	}
	if f.DailySpend > 0 {
		f.Notes = append(f.Notes, "Everyday spending is estimated at "+FormatMoney(f.DailySpend, cur)+" a day from your last 90 days (bills and recurring items are counted separately).")
	}
	return f, nil
}

// everydaySpend is the average daily expense of the last 90 days that isn't a
// bill or recurring item. Single very large purchases are capped so that one
// new camera doesn't repeat itself in the forecast.
func (s *Service) everydaySpend(env, cur string) int64 {
	w, args := envWhere(env, "")
	from := s.Now().AddDate(0, 0, -90).Format(DateFmt)
	rows, err := s.DB.Query(`SELECT COALESCE(`+amtCol(cur)+`,0), date FROM fin_transactions WHERE deleted_at IS NULL AND kind='expense' AND bill_id IS NULL AND recurring_id IS NULL
		AND date>=? AND date<=?`+w, append([]any{from, s.Today()}, args...)...)
	if err != nil {
		return 0
	}
	defer rows.Close()
	var v []float64
	first := s.Today()
	for rows.Next() {
		var a int64
		var d string
		rows.Scan(&a, &d)
		v = append(v, float64(a))
		if d < first {
			first = d
		}
	}
	days := daysBetween(first, s.Today()) + 1
	if len(v) < 5 || days < 14 {
		return 0 // too little to call it a habit
	}
	limit := math.Inf(1)
	if med, mad := medianMAD(v); mad > 0 {
		limit = med + 8*mad
	}
	var sum float64
	for _, x := range v {
		sum += math.Min(x, limit)
	}
	return int64(math.Round(sum / float64(days)))
}

// medianMAD returns the median and the scaled median absolute deviation.
func medianMAD(v []float64) (med, mad float64) {
	if len(v) == 0 {
		return 0, 0
	}
	m := func(x []float64) float64 {
		x = append([]float64{}, x...)
		sort.Float64s(x)
		if n := len(x); n%2 == 0 {
			return (x[n/2-1] + x[n/2]) / 2
		}
		return x[len(x)/2]
	}
	med = m(v)
	dev := make([]float64, len(v))
	for i, x := range v {
		dev[i] = math.Abs(x - med)
	}
	return med, 1.4826 * m(dev)
}

// Insight is something worth a look in your money.
type Insight struct {
	Kind   string `json:"kind"` // unusual | price | duplicate | subscription | client | runway
	Level  string `json:"level"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	TxID   int64  `json:"txId,omitempty"`
	Date   string `json:"date,omitempty"`
	Page   string `json:"page,omitempty"`
}

type obs struct {
	id          int64
	date, title string
	cat         string
	amount      int64 // in cur, frozen rate
	orig        int64
	origCur     string
	recurring   bool
}

func normTitle(t string) string {
	var b strings.Builder
	for _, w := range strings.Fields(strings.ToLower(t)) {
		if strings.ContainsAny(w, "0123456789") {
			continue // invoice numbers, dates
		}
		b.WriteString(w + " ")
	}
	return strings.TrimSpace(b.String())
}

// Insights finds unusual expenses, price rises, likely duplicates, unlisted
// subscriptions, slow-paying clients and client concentration.
func (s *Service) Insights(env, cur string) ([]Insight, error) {
	if cur == "" {
		cur = s.ReportingCurrency(env)
	}
	if !ValidCurrency(cur) {
		return nil, userErr("choose a currency")
	}
	out := []Insight{}
	now, today := s.Now(), s.Today()
	w, args := envWhere(env, "t.")
	rows, err := s.DB.Query(`SELECT t.id,t.date,t.title,COALESCE(c.name,'Uncategorised'),COALESCE(t.`+amtCol(cur)+`,0),t.amount_minor,t.currency,t.recurring_id IS NOT NULL
		FROM fin_transactions t LEFT JOIN fin_categories c ON c.id=t.category_id
		WHERE t.deleted_at IS NULL AND t.kind='expense' AND t.date>=? AND t.date<=?`+w+` ORDER BY t.date, t.id`,
		append([]any{now.AddDate(-1, 0, 0).Format(DateFmt), today}, args...)...)
	if err != nil {
		return nil, err
	}
	var all []obs
	for rows.Next() {
		var o obs
		rows.Scan(&o.id, &o.date, &o.title, &o.cat, &o.amount, &o.orig, &o.origCur, &o.recurring)
		all = append(all, o)
	}
	rows.Close()
	recent := now.AddDate(0, 0, -45).Format(DateFmt)

	byCat, byTitle := map[string][]obs{}, map[string][]obs{}
	for _, o := range all {
		byCat[o.cat] = append(byCat[o.cat], o)
		if k := normTitle(o.title); k != "" {
			byTitle[k+"|"+o.origCur] = append(byTitle[k+"|"+o.origCur], o)
		}
	}
	flagged := map[int64]bool{}

	// likely duplicates: same title and amount within two days
	for _, list := range byTitle {
		for i := 1; i < len(list); i++ {
			a, b := list[i-1], list[i]
			if b.date >= recent && a.orig == b.orig && daysBetween(a.date, b.date) <= 2 && a.title == b.title {
				flagged[b.id] = true
				out = append(out, Insight{Kind: "duplicate", Level: "warning", TxID: b.id, Date: b.date, Page: "transactions",
					Title: "Entered twice? " + b.title, Detail: fmt.Sprintf("%s on %s and again on %s.", FormatMoney(b.orig, b.origCur), a.date, b.date)})
			}
		}
	}

	// unusual for its category
	for cat, list := range byCat {
		for i, o := range list {
			if o.date < recent || flagged[o.id] || o.amount <= 0 {
				continue
			}
			var before []float64
			for _, p := range list[:i] {
				before = append(before, float64(p.amount))
			}
			if len(before) < 6 {
				continue
			}
			med, mad := medianMAD(before)
			x := float64(o.amount)
			if med > 0 && x > med*2.5 && x > med+4*math.Max(mad, med*0.15) {
				flagged[o.id] = true
				out = append(out, Insight{Kind: "unusual", Level: "info", TxID: o.id, Date: o.date, Page: "transactions",
					Title:  "Higher than usual: " + o.title,
					Detail: fmt.Sprintf("%s — %.1f× your typical %s expense (%s).", FormatMoney(o.amount, cur), x/med, cat, FormatMoney(int64(med), cur))})
			}
		}
	}

	// repeating payments: price rises, and subscriptions not on a schedule
	known := map[string]bool{}
	if recs, err := s.RecurringList(env); err == nil {
		for _, r := range recs {
			known[normTitle(r.Title)] = true
		}
	}
	for key, list := range byTitle {
		gaps := 0
		for i := 1; i < len(list); i++ {
			if g := daysBetween(list[i-1].date, list[i].date); g >= 26 && g <= 35 {
				gaps++
			}
		}
		if len(list) < 3 || gaps < 2 || gaps < (len(list)-1)*2/3 {
			continue
		}
		last, prev := list[len(list)-1], list[len(list)-2]
		if last.date >= recent && prev.orig > 0 && last.orig*100 >= prev.orig*105 && !flagged[last.id] {
			out = append(out, Insight{Kind: "price", Level: "warning", TxID: last.id, Date: last.date, Page: "transactions",
				Title:  fmt.Sprintf("%s went up %d%%", last.title, (last.orig-prev.orig)*100/prev.orig),
				Detail: fmt.Sprintf("%s → %s a month.", FormatMoney(prev.orig, prev.origCur), FormatMoney(last.orig, last.origCur))})
		}
		name := strings.SplitN(key, "|", 2)[0]
		if !known[name] && !last.recurring && daysBetween(last.date, today) <= 40 {
			out = append(out, Insight{Kind: "subscription", Level: "info", TxID: last.id, Date: last.date, Page: "planning",
				Title:  "Looks like a subscription: " + last.title,
				Detail: fmt.Sprintf("About %s every month (%d payments so far). Add it to Recurring so forecasts include it.", FormatMoney(last.orig, last.origCur), len(list))})
		}
	}

	if env != Personal {
		out = append(out, s.clientInsights(cur)...)
	}
	rank := map[string]int{"bad": 0, "warning": 1, "info": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := rank[out[i].Level], rank[out[j].Level]; a != b {
			return a < b
		}
		if out[i].Date != out[j].Date {
			return out[i].Date > out[j].Date
		}
		return out[i].Title < out[j].Title
	})
	if len(out) > 12 {
		out = out[:12]
	}
	return out, nil
}

func (s *Service) clientInsights(cur string) []Insight {
	var out []Insight
	// how late clients usually pay: last payment date vs due date
	rows, err := s.DB.Query(`SELECT i.customer_name, i.due_date, MAX(t.date) FROM fin_invoices i JOIN fin_transactions t ON t.invoice_id=i.id AND t.deleted_at IS NULL
		WHERE i.status='sent' GROUP BY i.id`)
	if err == nil {
		late := map[string][]float64{}
		for rows.Next() {
			var c, due, paid string
			rows.Scan(&c, &due, &paid)
			late[c] = append(late[c], float64(daysBetween(due, paid)))
		}
		rows.Close()
		for c, v := range late {
			if med, _ := medianMAD(v); len(v) >= 3 && med >= 7 {
				out = append(out, Insight{Kind: "client", Level: "info", Page: "invoices", Title: c + " usually pays late",
					Detail: fmt.Sprintf("Typically %.0f days after the due date, over %d invoices. A shorter due date or a deposit would help.", med, len(v))})
			}
		}
	}
	// one client carrying most of the income
	rows, err = s.DB.Query(`SELECT COALESCE(p.name,''), SUM(COALESCE(t.`+amtCol(cur)+`,0)) FROM fin_transactions t LEFT JOIN fin_contacts p ON p.id=t.contact_id
		WHERE t.deleted_at IS NULL AND t.kind='income' AND t.env='business' AND t.date>=? GROUP BY 1`, s.Now().AddDate(0, -6, 0).Format(DateFmt))
	if err == nil {
		var total, top int64
		name, n := "", 0
		for rows.Next() {
			var c string
			var v int64
			rows.Scan(&c, &v)
			total += v
			n++
			if c != "" && v > top {
				top, name = v, c
			}
		}
		rows.Close()
		if n >= 2 && total > 0 && top*100/total >= 60 {
			out = append(out, Insight{Kind: "client", Level: "info", Page: "reports", Title: fmt.Sprintf("%d%% of income comes from %s", top*100/total, name),
				Detail: "Based on the last 6 months. Losing one client would hit hard — worth widening the base."})
		}
	}
	return out
}

// SumMatching totals income or expenses in a period, optionally only entries
// whose title, category, customer or method contains term.
func (s *Service) SumMatching(env, kind, term, from, to, cur string) (total int64, count int, err error) {
	w, args := envWhere(env, "t.")
	q := `SELECT COALESCE(SUM(t.` + amtCol(cur) + `),0), COUNT(*) FROM fin_transactions t LEFT JOIN fin_categories c ON c.id=t.category_id LEFT JOIN fin_contacts p ON p.id=t.contact_id
		WHERE t.deleted_at IS NULL AND t.kind=? AND t.date>=? AND t.date<=?` + w
	args = append([]any{kind, from, to}, args...)
	if term != "" {
		q += ` AND (instr(lower(t.title),?)>0 OR instr(lower(COALESCE(c.name,'')),?)>0 OR instr(lower(COALESCE(p.name,'')),?)>0 OR instr(lower(t.payment_method),?)>0 OR instr(lower(t.project),?)>0)`
		l := strings.ToLower(term)
		args = append(args, l, l, l, l, l)
	}
	err = s.DB.QueryRow(q, args...).Scan(&total, &count)
	return
}

// Suggestion is what a new entry probably needs, judged from similar ones.
type Suggestion struct {
	AccountID     int64  `json:"accountId"`
	AccountName   string `json:"accountName"`
	Currency      string `json:"currency"`
	Env           string `json:"env"`
	CategoryID    int64  `json:"categoryId"`
	CategoryName  string `json:"categoryName"`
	PaymentMethod string `json:"paymentMethod"`
	Known         bool   `json:"known"` // based on an earlier entry with this title
}

// Suggest picks the account and category for a new entry: what you used last
// time for the same title, else the account you use most lately.
func (s *Service) Suggest(kind, title, env, cur string) (Suggestion, error) {
	var out Suggestion
	accs, err := s.Accounts("", "", false)
	if err != nil {
		return out, err
	}
	fits := map[int64]Account{}
	for _, a := range accs {
		if cur == "" || a.Currency == cur {
			fits[a.ID] = a
		}
	}
	use := func(a Account) {
		out.AccountID, out.AccountName, out.Currency, out.Env = a.ID, a.Name, a.Currency, a.Env
	}
	rows, err := s.DB.Query(`SELECT t.title, COALESCE(t.account_id,0), COALESCE(t.category_id,0), COALESCE(c.name,''), t.payment_method, t.date FROM fin_transactions t
		LEFT JOIN fin_categories c ON c.id=t.category_id WHERE t.deleted_at IS NULL AND t.kind=? AND (?='' OR t.env=?) ORDER BY t.date DESC, t.id DESC LIMIT 1500`, kind, env, env)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	want := normTitle(title)
	count := map[int64]int{}
	n := 0
	for rows.Next() {
		var t, cat, pm, d string
		var acc, catID int64
		rows.Scan(&t, &acc, &catID, &cat, &pm, &d)
		a, ok := fits[acc]
		if !ok {
			continue
		}
		if have := normTitle(t); want != "" && (have == want || strings.Contains(have, want) || have != "" && strings.Contains(want, have)) {
			use(a)
			out.CategoryID, out.CategoryName, out.PaymentMethod, out.Known = catID, cat, pm, true
			return out, rows.Err()
		}
		if n++; n <= 60 {
			count[acc]++
		}
	}
	best := -1
	for _, a := range accs { // in list order, so ties are stable
		// without history, stay with the ledger's own accounts
		if _, ok := fits[a.ID]; ok && (env == "" || a.Env == env) && count[a.ID] > best {
			best = count[a.ID]
			use(a)
		}
	}
	return out, rows.Err()
}

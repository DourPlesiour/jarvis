package finance

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Pro tools: profit in layers (contribution margins), ratios and a check of
// the books. They only read what is already recorded.

// Cost types decide in which profit layer an expense category counts.
const (
	CostGoods     = "goods"     // making or delivering what you sell
	CostVariable  = "variable"  // rises with every sale: fees, shipping
	CostMarketing = "marketing" // finding customers
	CostFixed     = "fixed"     // paid even without a sale
)

func validCostType(k string) bool {
	return k == CostGoods || k == CostVariable || k == CostMarketing || k == CostFixed
}

// guessCostType is the starting point; the user can change it per category.
func guessCostType(name string) string {
	n := strings.ToLower(name)
	has := func(w ...string) bool {
		for _, x := range w {
			if strings.Contains(n, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("market", "advert", "promo", "ads"):
		return CostMarketing
	case has("fee", "shipping", "delivery", "commission", "packag"):
		return CostVariable
	case has("outsourc", "contractor", "material", "stock", "goods", "inventory", "production"):
		return CostGoods
	}
	return CostFixed
}

// CostLine is one expense category inside a profit layer.
type CostLine struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Amount int64  `json:"amount"`
	Prev   int64  `json:"prev"`
}

// Layers is profit after each group of costs. CM is contribution margin.
type Layers struct {
	Revenue   int64 `json:"revenue"`
	Goods     int64 `json:"goods"`
	CM1       int64 `json:"cm1"`
	Variable  int64 `json:"variable"`
	CM2       int64 `json:"cm2"`
	Marketing int64 `json:"marketing"`
	CM3       int64 `json:"cm3"`
	Fixed     int64 `json:"fixed"`
	Operating int64 `json:"operating"`
}

func (l *Layers) add(kind string, v int64) {
	switch kind {
	case CostGoods:
		l.Goods += v
	case CostVariable:
		l.Variable += v
	case CostMarketing:
		l.Marketing += v
	default:
		l.Fixed += v
	}
}

func (l *Layers) sum() {
	l.CM1 = l.Revenue - l.Goods
	l.CM2 = l.CM1 - l.Variable
	l.CM3 = l.CM2 - l.Marketing
	l.Operating = l.CM3 - l.Fixed
}

// Ratio is one figure with the way it was worked out. Value is nil when the
// data doesn't allow an honest answer.
type Ratio struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	Unit  string   `json:"unit"` // pct | x | months | days | money
	Value *float64 `json:"value"`
	How   string   `json:"how"`
}

// ProData is everything on the Pro overview.
type ProData struct {
	Env      string           `json:"env"`
	Currency string           `json:"currency"`
	From     string           `json:"from"`
	To       string           `json:"to"`
	Now      Layers           `json:"now"`
	Prev     Layers           `json:"prev"`
	Costs    []CostLine       `json:"costs"`
	Months   []map[string]any `json:"months"`
	Ratios   []Ratio          `json:"ratios"`
	Mix      map[string]int64 `json:"mix"` // average month of the last three full months
	Warnings []string         `json:"warnings"`
}

func (s *Service) costTypes() (byID map[int64]string) {
	set := s.Settings().CostTypes
	byID = map[int64]string{0: CostFixed}
	cats, _ := s.Categories(All, "expense")
	for _, c := range cats {
		k := set[strconv.FormatInt(c.ID, 10)]
		if !validCostType(k) {
			k = guessCostType(c.Name)
		}
		byID[c.ID] = k
	}
	return byID
}

func (s *Service) layers(env, from, to, cur string, kinds map[int64]string) (Layers, []catSum) {
	var l Layers
	_, l.Revenue = s.sumByCategory(env, "income", from, to, cur)
	exp, _ := s.sumByCategory(env, "expense", from, to, cur)
	for _, c := range exp {
		l.add(kinds[c.ID], c.Total)
	}
	l.sum()
	return l, exp
}

func num(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func ratio(a, b int64, mul float64) *float64 {
	if b == 0 {
		return nil
	}
	return num(float64(a) / float64(b) * mul)
}

// Pro works out the profit layers and ratios for a period.
func (s *Service) Pro(p ReportParams) (*ProData, error) {
	if err := s.normParams(&p); err != nil {
		return nil, err
	}
	kinds := s.costTypes()
	d := &ProData{Env: p.Env, Currency: p.Currency, From: p.From, To: p.To, Costs: []CostLine{}, Warnings: []string{}, Mix: map[string]int64{}}
	days := daysBetween(p.From, p.To) + 1
	pTo := mustDate(p.From).AddDate(0, 0, -1).Format(DateFmt)
	pFrom := mustDate(p.From).AddDate(0, 0, -days).Format(DateFmt)
	var exp, pexp []catSum
	d.Now, exp = s.layers(p.Env, p.From, p.To, p.Currency, kinds)
	d.Prev, pexp = s.layers(p.Env, pFrom, pTo, p.Currency, kinds)
	before := map[int64]int64{}
	for _, c := range pexp {
		before[c.ID] = c.Total
	}
	for _, c := range exp {
		d.Costs = append(d.Costs, CostLine{ID: c.ID, Name: c.Name, Type: kinds[c.ID], Amount: c.Total, Prev: before[c.ID]})
	}

	// twelve months, ending with the month of p.To
	first := mustDate(p.To[:7]+"-01").AddDate(0, -11, 0)
	month := map[string]*Layers{}
	for i := 0; i < 12; i++ {
		month[first.AddDate(0, i, 0).Format("2006-01")] = &Layers{}
	}
	w, args := envWhere(p.Env, "")
	col := amtCol(p.Currency)
	last := first.AddDate(0, 12, -1).Format(DateFmt)
	rows, err := s.DB.Query(`SELECT substr(date,1,7),kind,COALESCE(category_id,0),COALESCE(SUM(`+col+`),0) FROM fin_transactions
		WHERE deleted_at IS NULL AND kind<>'transfer' AND date>=? AND date<=?`+w+` GROUP BY 1,2,3`, append([]any{first.Format(DateFmt), last}, args...)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m, kind string
		var cat, v int64
		if err := rows.Scan(&m, &kind, &cat, &v); err != nil {
			rows.Close()
			return nil, err
		}
		if l := month[m]; l == nil {
			continue
		} else if kind == "income" {
			l.Revenue += v
		} else {
			l.add(kinds[cat], v)
		}
	}
	rows.Close()
	for i := 0; i < 12; i++ {
		m := first.AddDate(0, i, 0).Format("2006-01")
		month[m].sum()
		d.Months = append(d.Months, map[string]any{"month": m, "revenue": month[m].Revenue, "cm3": month[m].CM3, "operating": month[m].Operating})
	}

	// average of the last three full months before today
	thisMonth := s.Today()[:7] + "-01"
	mFrom := mustDate(thisMonth).AddDate(0, -3, 0).Format(DateFmt)
	mTo := mustDate(thisMonth).AddDate(0, 0, -1).Format(DateFmt)
	avg, _ := s.layers(p.Env, mFrom, mTo, p.Currency, kinds)
	costs := avg.Goods + avg.Variable + avg.Marketing + avg.Fixed
	d.Mix["income"], d.Mix["costs"], d.Mix["fixed"] = avg.Revenue/3, costs/3, avg.Fixed/3
	var foreignIn, foreignOut int64
	s.DB.QueryRow(`SELECT COALESCE(SUM(CASE WHEN kind='income' THEN `+col+` END),0),COALESCE(SUM(CASE WHEN kind='expense' THEN `+col+` END),0) FROM fin_transactions
		WHERE deleted_at IS NULL AND kind<>'transfer' AND currency<>? AND date>=? AND date<=?`+w, append([]any{p.Currency, mFrom, mTo}, args...)...).Scan(&foreignIn, &foreignOut)
	d.Mix["foreignIncome"], d.Mix["foreignCosts"] = foreignIn/3, foreignOut/3

	fx := s.CurrentFX()
	conv := func(m map[string]int64) (int64, bool) {
		var t int64
		for c, v := range m {
			x, err := fx.Convert(v, c, p.Currency)
			if err != nil || (!fx.Valid() && c != p.Currency) {
				return 0, false
			}
			t += x
		}
		return t, true
	}
	held := map[string]int64{}
	accs, _ := s.Accounts(p.Env, "", false)
	for _, a := range accs {
		held[a.Currency] += int64(a.Balance)
	}
	cash, cashOK := conv(held)
	owed, owedOK := conv(s.receivables(p.Env))
	d.Mix["cash"] = cash

	n := d.Now
	add := func(key, label, unit string, v *float64, how string) {
		d.Ratios = append(d.Ratios, Ratio{key, label, unit, v, how})
	}
	all := n.Goods + n.Variable + n.Marketing + n.Fixed
	add("margin", "Operating margin", "pct", ratio(n.Operating, n.Revenue, 100), "What is left of each 100 earned after every cost.")
	add("cm3", "CM3 margin", "pct", ratio(n.CM3, n.Revenue, 100), "Revenue left after goods, fees and marketing, before fixed costs.")
	var even *float64
	if n.Revenue > 0 && n.CM3 > 0 {
		even = num(float64(n.Fixed) * float64(n.Revenue) / float64(n.CM3))
	}
	add("breakeven", "Break-even revenue", "money", even, "Fixed costs ÷ CM3 margin. Above this you make a profit in the period.")
	add("roas", "Return on ad spend", "x", ratio(n.Revenue, n.Marketing, 1), "Revenue ÷ marketing. All revenue is counted, also from customers who came by themselves.")
	add("roi", "Return on costs", "pct", ratio(n.Operating, all, 100), "Operating profit ÷ all costs of the period.")
	if p.Env == Personal {
		add("savings", "Savings rate", "pct", ratio(n.Revenue-all, n.Revenue, 100), "Share of your income you did not spend.")
	} else {
		var dso *float64
		if owedOK {
			f90 := mustDate(s.Today()).AddDate(0, 0, -89).Format(DateFmt)
			billed := map[string]int64{}
			if rs, err := s.DB.Query(`SELECT currency,SUM(total_minor) FROM fin_invoices WHERE status='sent' AND issue_date>=? AND issue_date<=? GROUP BY 1`, f90, s.Today()); err == nil {
				for rs.Next() {
					var c string
					var v int64
					rs.Scan(&c, &v)
					billed[c] = v
				}
				rs.Close()
			}
			if b, ok := conv(billed); ok {
				dso = ratio(owed, b, 90)
			}
		}
		add("dso", "Days to get paid", "days", dso, "Unpaid invoices ÷ invoiced in the last 90 days × 90.")
	}
	var runway *float64
	if burn := costs - avg.Revenue; cashOK && burn > 0 && cash > 0 {
		runway = num(float64(cash) / (float64(burn) / 3))
	}
	add("runway", "Runway", "months", runway, "Cash ÷ average monthly loss of the last 3 full months. Empty when you don't lose money.")
	var cover *float64
	if cashOK && costs > 0 {
		cover = num(float64(cash) / (float64(costs) / 3))
	}
	add("cover", "Months of costs in cash", "months", cover, "Cash ÷ average monthly costs of the last 3 full months.")
	add("fixedshare", "Fixed cost share", "pct", ratio(n.Fixed, all, 100), "The part of your costs that stays when sales stop.")

	r := &Report{}
	s.unconvertedWarning(r, p.Env, p.Currency, p.From, p.To)
	d.Warnings = append(d.Warnings, r.Warnings...)
	return d, nil
}

func (s *Service) reportContribution(p ReportParams) *Report {
	r := s.newReport("contribution", p)
	r.Title = "Profit layers (CM1, CM2, CM3)"
	r.Subtitle = envLabel(p.Env) + " · " + periodLabel(p.From, p.To) + " · amounts in " + p.Currency
	r.Basis = cashBasisNote
	r.Columns = []Column{{"label", "", "text"}, {"amount", "Amount", "money"}, {"share", "Of revenue", "pct"}}
	d, err := s.Pro(p)
	if err != nil {
		r.Warnings = append(r.Warnings, err.Error())
		return r
	}
	n := d.Now
	total := func(style, label string, v int64) {
		r.Rows = append(r.Rows, Row{"_style": style, "label": label, "amount": v, "share": pctOf(v, n.Revenue)})
	}
	group := func(label, kind string) {
		r.Rows = append(r.Rows, Row{"_style": "head", "label": label})
		for _, c := range d.Costs {
			if c.Type == kind {
				r.Rows = append(r.Rows, Row{"label": c.Name, "amount": -c.Amount, "share": pctOf(-c.Amount, n.Revenue)})
			}
		}
	}
	total("sub", "Revenue", n.Revenue)
	group("Cost of goods", CostGoods)
	total("sub", "CM1 (after goods)", n.CM1)
	group("Variable costs", CostVariable)
	total("sub", "CM2 (after fees and delivery)", n.CM2)
	group("Marketing", CostMarketing)
	total("sub", "CM3 (after marketing)", n.CM3)
	group("Fixed costs", CostFixed)
	total("total", "Operating profit", n.Operating)
	r.Warnings = append(r.Warnings, d.Warnings...)
	return r
}

// ---------------------------------------------------------------- check of the books

// CheckRow points at one entry that deserves a look.
type CheckRow struct {
	ID       int64  `json:"id,omitempty"` // transaction id
	Date     string `json:"date"`
	Title    string `json:"title"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Note     string `json:"note,omitempty"`
}

// Check is one audit test and what it found.
type Check struct {
	ID    string     `json:"id"`
	Title string     `json:"title"`
	Why   string     `json:"why"`
	Count int        `json:"count"`
	Rows  []CheckRow `json:"rows"`
}

// BookCheckResult is the whole check.
type BookCheckResult struct {
	Entries int     `json:"entries"`
	Passed  int     `json:"passed"`
	Checks  []Check `json:"checks"`
}

const checkRows = 100 // rows kept per check; Count is always the full number

var tailDigits = regexp.MustCompile(`^(.*?)(\d+)$`)

// BookCheck runs the audit tests over a period.
func (s *Service) BookCheck(p ReportParams) (*BookCheckResult, error) {
	if err := s.normParams(&p); err != nil {
		return nil, err
	}
	w, wa := envWhere(p.Env, "t.")
	period := append([]any{p.From, p.To}, wa...)
	res := &BookCheckResult{}
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM fin_transactions t WHERE t.deleted_at IS NULL AND t.date>=? AND t.date<=?`+w, period...).Scan(&res.Entries); err != nil {
		return nil, err
	}
	var failed error
	put := func(id, title, why string, rows []CheckRow) {
		c := Check{ID: id, Title: title, Why: why, Count: len(rows), Rows: rows}
		if len(rows) > checkRows {
			c.Rows = rows[:checkRows]
		}
		if c.Rows == nil {
			c.Rows = []CheckRow{}
		}
		if c.Count == 0 {
			res.Passed++
		}
		res.Checks = append(res.Checks, c)
	}
	find := func(where, note string, args ...any) []CheckRow {
		rows, err := s.DB.Query(`SELECT t.id,t.date,t.title,t.amount_minor,t.currency FROM fin_transactions t WHERE t.deleted_at IS NULL `+where+` ORDER BY t.date DESC, t.id DESC`, args...)
		if err != nil {
			failed = err
			return nil
		}
		defer rows.Close()
		var out []CheckRow
		for rows.Next() {
			c := CheckRow{Note: note}
			if err := rows.Scan(&c.ID, &c.Date, &c.Title, &c.Amount, &c.Currency); err != nil {
				failed = err
				return nil
			}
			out = append(out, c)
		}
		return out
	}
	in := `AND t.date>=? AND t.date<=?` + w

	put("double", "Entered twice", "Same day, amount, account and title.", find(`AND t.kind<>'transfer' AND EXISTS (SELECT 1 FROM fin_transactions o WHERE o.deleted_at IS NULL AND o.id<>t.id
		AND o.date=t.date AND o.amount_minor=t.amount_minor AND o.currency=t.currency AND o.account_id=t.account_id AND o.kind=t.kind AND lower(trim(o.title))=lower(trim(t.title))
		AND (o.split_id=0 OR o.split_id<>t.split_id)) `+in, "", period...))
	put("category", "No category", "Reports can't place these entries.", find(`AND t.kind<>'transfer' AND t.category_id IS NULL `+in, "", period...))
	put("receipt", "Larger expense without a receipt", "Expenses worth 50 USD or more with no document attached.", find(`AND t.kind='expense' AND t.transfer_id IS NULL AND t.amt_usd>=5000
		AND NOT EXISTS (SELECT 1 FROM fin_attachments a WHERE a.owner_type='transaction' AND a.owner_id=t.id AND a.deleted_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM fin_attachments a WHERE a.owner_type='bill' AND a.owner_id=t.bill_id AND a.deleted_at IS NULL) `+in, "", period...))
	future := append([]any{s.Today()}, wa...)
	put("future", "Dated in the future", "These already count in your balances.", find(`AND t.date>? `+w, "", future...))
	put("rate", "No exchange rate", "Recorded offline, so other currencies can't include them.", find(`AND (t.fx_usd_bdt='' OR t.fx_usd_aud='') `+in, "", period...))
	put("late", "Recorded long after the date", "Added more than 60 days later. Check that they belong in this period.", find(`AND julianday(substr(t.created_at,1,10))-julianday(t.date)>60 `+in, "", period...))

	var odd []CheckRow
	if list, err := s.Insights(p.Env, p.Currency); err == nil {
		for _, i := range list {
			if (i.Kind == "unusual" || i.Kind == "price") && i.TxID > 0 {
				if t, err := s.Transaction(i.TxID); err == nil && t.Date >= p.From && t.Date <= p.To {
					odd = append(odd, CheckRow{ID: t.ID, Date: t.Date, Title: t.Title, Amount: int64(t.Amount), Currency: t.Currency, Note: i.Detail})
				}
			}
		}
	}
	put("unusual", "Far from your normal", "Much higher than similar expenses, or a price that went up.", odd)

	var minus []CheckRow
	accs, err := s.Accounts(p.Env, "", false)
	if err != nil {
		return nil, err
	}
	for _, a := range accs {
		if a.Balance < 0 && a.Type != "card" {
			minus = append(minus, CheckRow{Date: s.Today(), Title: a.Name, Amount: int64(a.Balance), Currency: a.Currency, Note: "Something is missing or entered twice"})
		}
	}
	put("minus", "Account below zero", "Cash and bank accounts rarely go negative.", minus)

	if p.Env != Personal {
		gaps, err := s.invoiceGaps()
		if err != nil {
			return nil, err
		}
		put("gaps", "Missing invoice numbers", "Tax offices expect an unbroken series.", gaps)
		var old []CheckRow
		late, err := s.Invoices(InvoiceFilter{Status: "overdue", Limit: 5000})
		if err != nil {
			return nil, err
		}
		for _, v := range late {
			if v.DaysOverdue > 60 {
				old = append(old, CheckRow{Date: v.DueDate, Title: v.Number + " · " + v.CustomerName, Amount: int64(v.Outstanding), Currency: v.Currency, Note: fmt.Sprintf("%d days overdue", v.DaysOverdue)})
			}
		}
		put("bad-debt", "Unpaid for more than 60 days", "The longer it takes, the less often it is paid.", old)
	}
	if failed != nil {
		return nil, failed
	}
	sort.SliceStable(res.Checks, func(i, j int) bool { return (res.Checks[i].Count > 0) && res.Checks[j].Count == 0 })
	return res, nil
}

// invoiceGaps lists numbers missing between the first and last invoice of each
// prefix. Cancelled invoices keep their number, so they are not gaps.
func (s *Service) invoiceGaps() ([]CheckRow, error) {
	rows, err := s.DB.Query(`SELECT number, issue_date FROM fin_invoices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type have struct {
		date string
		pad  int
	}
	series := map[string]map[int]have{}
	for rows.Next() {
		var n, d string
		if err := rows.Scan(&n, &d); err != nil {
			return nil, err
		}
		m := tailDigits.FindStringSubmatch(n)
		if m == nil || len(m[2]) > 9 {
			continue
		}
		v, _ := strconv.Atoi(m[2])
		if series[m[1]] == nil {
			series[m[1]] = map[int]have{}
		}
		series[m[1]][v] = have{d, len(m[2])}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []CheckRow
	prefixes := make([]string, 0, len(series))
	for k := range series {
		prefixes = append(prefixes, k)
	}
	sort.Strings(prefixes)
	for _, pre := range prefixes {
		nums := make([]int, 0, len(series[pre]))
		for v := range series[pre] {
			nums = append(nums, v)
		}
		sort.Ints(nums)
		for i := 1; i < len(nums); i++ {
			a, b := nums[i-1], nums[i]
			if b-a < 2 {
				continue
			}
			h := series[pre][b]
			name := func(v int) string { return fmt.Sprintf("%s%0*d", pre, h.pad, v) }
			label := name(a + 1)
			if b-a > 2 {
				label += " to " + name(b-1)
			}
			out = append(out, CheckRow{Date: h.date, Title: label, Note: fmt.Sprintf("%d missing before %s", b-a-1, name(b))})
		}
	}
	return out, nil
}

func (s *Service) reportCheck(p ReportParams) *Report {
	r := s.newReport("check", p)
	r.Title = "Check of the books"
	r.Subtitle = envLabel(p.Env) + " · " + periodLabel(p.From, p.To)
	r.Columns = []Column{{"label", "", "text"}, {"date", "Date", "date"}, {"amount", "Amount", "money"}, {"note", "Note", "text"}}
	res, err := s.BookCheck(p)
	if err != nil {
		r.Warnings = append(r.Warnings, err.Error())
		return r
	}
	for _, c := range res.Checks {
		state := "nothing found"
		if c.Count > 0 {
			state = fmt.Sprintf("%d to look at", c.Count)
		}
		r.Rows = append(r.Rows, Row{"_style": "head", "label": c.Title + ": " + state})
		for _, x := range c.Rows {
			row := Row{"label": x.Title, "date": x.Date, "note": x.Note}
			if x.Currency != "" {
				row["amount"], row["_cur"] = x.Amount, x.Currency
			}
			r.Rows = append(r.Rows, row)
		}
		if c.Count > len(c.Rows) {
			r.Rows = append(r.Rows, Row{"_style": "note", "label": fmt.Sprintf("and %d more", c.Count-len(c.Rows))})
		}
	}
	r.Notes = append(r.Notes, fmt.Sprintf("%d entries read. %d of %d checks found nothing.", res.Entries, res.Passed, len(res.Checks)), "This is a help for tidy books, not an official audit.")
	return r
}

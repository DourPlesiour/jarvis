package finance

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"jarvis/internal/store"
)

// ---------------------------------------------------------------- recurring

// Recurring is a repeating income or expense.
type Recurring struct {
	ID            int64  `json:"id"`
	Env           string `json:"env"`
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	Amount        Amount `json:"amount"`
	Currency      string `json:"currency"`
	AccountID     int64  `json:"accountId"`
	AccountName   string `json:"accountName"`
	CategoryID    int64  `json:"categoryId"`
	CategoryName  string `json:"categoryName"`
	ContactID     int64  `json:"contactId"`
	ContactName   string `json:"contactName"`
	PaymentMethod string `json:"paymentMethod"`
	Description   string `json:"description"`
	Freq          string `json:"freq"`  // daily | weekly | monthly | yearly | custom (every N days)
	Every         int    `json:"every"` // interval multiplier
	StartDate     string `json:"startDate"`
	EndDate       string `json:"endDate"`
	Mode          string `json:"mode"` // remind | auto
	Active        bool   `json:"active"`
	CreatedAt     string `json:"createdAt"`
	NextDate      string `json:"nextDate"`
	Posted        int    `json:"posted"`
}

const recCols = `r.id,r.env,r.kind,r.title,r.amount_minor,r.currency,COALESCE(r.account_id,0),COALESCE(a.name,''),COALESCE(r.category_id,0),COALESCE(c.name,''),
	COALESCE(r.contact_id,0),COALESCE(p.name,''),r.payment_method,r.description,r.freq,r.every,r.start_date,r.end_date,r.mode,r.active,r.created_at,
	(SELECT COUNT(*) FROM fin_recurring_occ o WHERE o.recurring_id=r.id AND o.status='posted')
	FROM fin_recurring r LEFT JOIN fin_accounts a ON a.id=r.account_id LEFT JOIN fin_categories c ON c.id=r.category_id LEFT JOIN fin_contacts p ON p.id=r.contact_id`

func (s *Service) scanRec(sc interface{ Scan(...any) error }) (*Recurring, error) {
	var r Recurring
	var amt int64
	var act int
	if err := sc.Scan(&r.ID, &r.Env, &r.Kind, &r.Title, &amt, &r.Currency, &r.AccountID, &r.AccountName, &r.CategoryID, &r.CategoryName,
		&r.ContactID, &r.ContactName, &r.PaymentMethod, &r.Description, &r.Freq, &r.Every, &r.StartDate, &r.EndDate, &r.Mode, &act, &r.CreatedAt, &r.Posted); err != nil {
		return nil, err
	}
	r.Amount, r.Active = Amount(amt), act == 1
	if due := s.pending(&r, s.Now().AddDate(2, 0, 0).Format(DateFmt), 1); len(due) > 0 {
		r.NextDate = due[0]
	}
	return &r, nil
}

// RecurringList lists recurring items.
func (s *Service) RecurringList(env string) ([]Recurring, error) {
	q := `SELECT ` + recCols
	args := []any{}
	if env != "" && env != All {
		q += ` WHERE r.env=?`
		args = append(args, env)
	}
	q += ` ORDER BY r.active DESC, r.title COLLATE NOCASE`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var list []*Recurring
	for rows.Next() {
		r, err := s.scanRecNoNext(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	rows.Close()
	out := []Recurring{}
	horizon := s.Now().AddDate(2, 0, 0).Format(DateFmt)
	for _, r := range list {
		if due := s.pending(r, horizon, 1); len(due) > 0 {
			r.NextDate = due[0]
		}
		out = append(out, *r)
	}
	return out, nil
}

// scanRecNoNext scans without computing the next date (which queries the DB).
func (s *Service) scanRecNoNext(sc interface{ Scan(...any) error }) (*Recurring, error) {
	var r Recurring
	var amt int64
	var act int
	if err := sc.Scan(&r.ID, &r.Env, &r.Kind, &r.Title, &amt, &r.Currency, &r.AccountID, &r.AccountName, &r.CategoryID, &r.CategoryName,
		&r.ContactID, &r.ContactName, &r.PaymentMethod, &r.Description, &r.Freq, &r.Every, &r.StartDate, &r.EndDate, &r.Mode, &act, &r.CreatedAt, &r.Posted); err != nil {
		return nil, err
	}
	r.Amount, r.Active = Amount(amt), act == 1
	return &r, nil
}

// RecurringItem loads one.
func (s *Service) RecurringItem(id int64) (*Recurring, error) {
	r, err := s.scanRecNoNext(s.DB.QueryRow(`SELECT `+recCols+` WHERE r.id=?`, id))
	if err != nil {
		return nil, userErr("recurring item not found")
	}
	if due := s.pending(r, s.Now().AddDate(2, 0, 0).Format(DateFmt), 1); len(due) > 0 {
		r.NextDate = due[0]
	}
	return r, nil
}

// SaveRecurring creates or updates a recurring item.
func (s *Service) SaveRecurring(r Recurring) (*Recurring, error) {
	r.Title = clean(r.Title, 200)
	r.Description = clean(r.Description, 2000)
	r.PaymentMethod = clean(r.PaymentMethod, 60)
	if !ValidEnv(r.Env) {
		return nil, userErr("choose Personal or Business")
	}
	if r.Kind != "income" && r.Kind != "expense" {
		return nil, userErr("choose income or expense")
	}
	if r.Title == "" {
		return nil, userErr("give it a title")
	}
	if r.Amount <= 0 {
		return nil, userErr("enter an amount greater than zero")
	}
	if !ValidCurrency(r.Currency) {
		return nil, userErr("choose a currency")
	}
	switch r.Freq {
	case "daily", "weekly", "monthly", "yearly", "custom":
	default:
		return nil, userErr("choose how often it repeats")
	}
	if r.Every < 1 {
		r.Every = 1
	}
	if r.Every > 3650 {
		return nil, userErr("the interval is too long")
	}
	if r.StartDate == "" {
		r.StartDate = s.Today()
	}
	if _, err := ParseDate(r.StartDate); err != nil {
		return nil, err
	}
	if r.EndDate != "" {
		if _, err := ParseDate(r.EndDate); err != nil {
			return nil, err
		}
		if r.EndDate < r.StartDate {
			return nil, userErr("the end date is before the start date")
		}
	}
	if r.Mode != "auto" {
		r.Mode = "remind"
	}
	if r.AccountID > 0 {
		a, err := loadAcc(s.DB, r.AccountID)
		if err != nil {
			return nil, err
		}
		if a.env != r.Env {
			return nil, userErr("the account belongs to %s finance", a.env)
		}
	} else if r.Mode == "auto" {
		return nil, userErr("automatic recording needs an account")
	}
	if err := s.categoryOK(r.CategoryID, r.Env, r.Kind); err != nil {
		return nil, err
	}
	now := store.FormatTime(s.Now())
	if r.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO fin_recurring(env,kind,title,amount_minor,currency,account_id,category_id,contact_id,payment_method,description,freq,every,start_date,end_date,mode,active,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`, r.Env, r.Kind, r.Title, int64(r.Amount), r.Currency, nullID(r.AccountID), nullID(r.CategoryID), nullID(r.ContactID),
			r.PaymentMethod, r.Description, r.Freq, r.Every, r.StartDate, r.EndDate, r.Mode, now, now)
		if err != nil {
			return nil, err
		}
		r.ID, _ = res.LastInsertId()
		s.audit(nil, "create", "recurring", r.ID, fmt.Sprintf("Recurring %s created: %s %s (%s)", r.Kind, r.Title, FormatMoney(int64(r.Amount), r.Currency), r.Freq), nil, r)
	} else {
		if _, err := s.DB.Exec(`UPDATE fin_recurring SET env=?,kind=?,title=?,amount_minor=?,currency=?,account_id=?,category_id=?,contact_id=?,payment_method=?,description=?,freq=?,every=?,start_date=?,end_date=?,mode=?,active=?,updated_at=? WHERE id=?`,
			r.Env, r.Kind, r.Title, int64(r.Amount), r.Currency, nullID(r.AccountID), nullID(r.CategoryID), nullID(r.ContactID), r.PaymentMethod, r.Description,
			r.Freq, r.Every, r.StartDate, r.EndDate, r.Mode, store.BoolInt(r.Active), now, r.ID); err != nil {
			return nil, err
		}
		s.audit(nil, "update", "recurring", r.ID, "Recurring item edited: "+r.Title, nil, r)
	}
	return s.RecurringItem(r.ID)
}

// DeleteRecurring removes the schedule; transactions already recorded stay.
func (s *Service) DeleteRecurring(id int64) error {
	r, err := s.RecurringItem(id)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`DELETE FROM fin_recurring WHERE id=?`, id)
	s.audit(nil, "delete", "recurring", id, "Recurring item deleted: "+r.Title+" (recorded transactions kept)", r, nil)
	return err
}

// occurrences lists scheduled dates from the effective start up to `until`.
// Monthly and yearly items keep their day of month (31st → last day of shorter months).
func occurrences(r *Recurring, from string, until string, max int) []string {
	start, err := time.Parse(DateFmt, r.StartDate)
	if err != nil {
		return nil
	}
	end := until
	if r.EndDate != "" && r.EndDate < end {
		end = r.EndDate
	}
	every := r.Every
	if every < 1 {
		every = 1
	}
	out := []string{}
	for i := 0; i < 100000 && len(out) < max; i++ {
		var d time.Time
		switch r.Freq {
		case "daily":
			d = start.AddDate(0, 0, i*every)
		case "custom":
			d = start.AddDate(0, 0, i*every)
		case "weekly":
			d = start.AddDate(0, 0, 7*i*every)
		case "monthly":
			d = addMonthsClamped(start, i*every)
		case "yearly":
			d = addMonthsClamped(start, 12*i*every)
		default:
			return out
		}
		ds := d.Format(DateFmt)
		if ds > end {
			break
		}
		if ds >= from {
			out = append(out, ds)
		}
	}
	return out
}

func addMonthsClamped(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, time.UTC)
}

// pending returns occurrences that haven't been recorded or skipped, up to
// `until`. Dates before the item was created are never offered (you'd have
// recorded those already), so nothing is back-filled by surprise.
func (s *Service) pending(r *Recurring, until string, max int) []string {
	if !r.Active {
		return nil
	}
	created := r.StartDate
	if t := store.ParseTime(r.CreatedAt); !t.IsZero() {
		if c := t.Local().Format(DateFmt); c > created {
			created = c
		}
	}
	handled := map[string]bool{}
	rows, err := s.DB.Query(`SELECT due_date FROM fin_recurring_occ WHERE recurring_id=?`, r.ID)
	if err == nil {
		for rows.Next() {
			var d string
			rows.Scan(&d)
			handled[d] = true
		}
		rows.Close()
	}
	out := []string{}
	for _, d := range occurrences(r, created, until, max+len(handled)+1) {
		if !handled[d] {
			out = append(out, d)
			if len(out) >= max {
				break
			}
		}
	}
	return out
}

// Upcoming is a due or upcoming item for reminders and the dashboard.
type Upcoming struct {
	Type     string `json:"type"` // recurring | bill | invoice
	ID       int64  `json:"id"`
	Env      string `json:"env"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Date     string `json:"date"`
	Amount   Amount `json:"amount"`
	Currency string `json:"currency"`
	Overdue  bool   `json:"overdue"`
	Mode     string `json:"mode,omitempty"`
	Account  string `json:"account,omitempty"`
}

// UpcomingItems lists recurring occurrences, bills and invoices due within
// `days` days, plus anything already overdue.
func (s *Service) UpcomingItems(env string, days int) ([]Upcoming, error) {
	return s.upcoming(env, days, 12)
}

// upcoming offers at most maxEach dates of every recurring item.
func (s *Service) upcoming(env string, days, maxEach int) ([]Upcoming, error) {
	today := s.Today()
	until := s.Now().AddDate(0, 0, days).Format(DateFmt)
	out := []Upcoming{}
	recs, err := s.RecurringList(env)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		for _, d := range s.pending(&r, until, maxEach) {
			out = append(out, Upcoming{Type: "recurring", ID: r.ID, Env: r.Env, Kind: r.Kind, Title: r.Title, Date: d, Amount: r.Amount, Currency: r.Currency,
				Overdue: d < today, Mode: r.Mode, Account: r.AccountName})
		}
	}
	bills, _ := s.Bills(env, "unpaid", "")
	for _, b := range bills {
		if b.DueDate <= until {
			out = append(out, Upcoming{Type: "bill", ID: b.ID, Env: b.Env, Kind: "expense", Title: b.Title, Date: b.DueDate, Amount: b.Outstanding, Currency: b.Currency, Overdue: b.DueDate < today})
		}
	}
	if env != Personal {
		invs, _ := s.Invoices(InvoiceFilter{Status: "open"})
		for _, v := range invs {
			if v.DueDate <= until {
				out = append(out, Upcoming{Type: "invoice", ID: v.ID, Env: Business, Kind: "income", Title: v.Number + " — " + v.CustomerName, Date: v.DueDate, Amount: v.Outstanding, Currency: v.Currency, Overdue: v.DueDate < today})
			}
		}
	}
	sortUpcoming(out)
	return out, nil
}

func sortUpcoming(u []Upcoming) {
	for i := 1; i < len(u); i++ {
		for j := i; j > 0 && u[j].Date < u[j-1].Date; j-- {
			u[j], u[j-1] = u[j-1], u[j]
		}
	}
}

// PostOccurrence records one occurrence as a real transaction. It is
// idempotent per (item, date): repeating it returns the same transaction.
func (s *Service) PostOccurrence(id int64, date string, amount Amount, accountID int64) (*Transaction, error) {
	r, err := s.RecurringItem(id)
	if err != nil {
		return nil, err
	}
	if _, err := ParseDate(date); err != nil {
		return nil, err
	}
	var st string
	var txid sql.NullInt64
	if s.DB.QueryRow(`SELECT status, transaction_id FROM fin_recurring_occ WHERE recurring_id=? AND due_date=?`, id, date).Scan(&st, &txid) == nil {
		if st == "posted" && txid.Valid {
			return s.Transaction(txid.Int64)
		}
		if st == "skipped" {
			s.DB.Exec(`DELETE FROM fin_recurring_occ WHERE recurring_id=? AND due_date=?`, id, date)
		}
	}
	if amount <= 0 {
		amount = r.Amount
	}
	if accountID == 0 {
		accountID = r.AccountID
	}
	if accountID == 0 {
		return nil, userErr("choose the account for %q", r.Title)
	}
	in := TxInput{Env: r.Env, Kind: r.Kind, Title: r.Title, Date: date, AccountID: accountID, Amount: amount, Currency: r.Currency,
		CategoryID: r.CategoryID, ContactID: r.ContactID, PaymentMethod: r.PaymentMethod, Description: r.Description,
		ClientRef: fmt.Sprintf("recurring:%d:%s", id, date), Force: true, recurringID: id}
	t, err := s.SaveTransaction(in)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(`INSERT INTO fin_recurring_occ(recurring_id,due_date,status,transaction_id,created_at) VALUES(?,?,'posted',?,?)
		ON CONFLICT(recurring_id,due_date) DO UPDATE SET status='posted', transaction_id=excluded.transaction_id`, id, date, t.ID, store.Now()); err != nil {
		return nil, err
	}
	return t, nil
}

// SkipOccurrence marks an occurrence as not happening.
func (s *Service) SkipOccurrence(id int64, date string) error {
	if _, err := ParseDate(date); err != nil {
		return err
	}
	_, err := s.DB.Exec(`INSERT INTO fin_recurring_occ(recurring_id,due_date,status,created_at) VALUES(?,?,'skipped',?) ON CONFLICT(recurring_id,due_date) DO NOTHING`, id, date, store.Now())
	return err
}

// RunAutoRecurring records due occurrences of "automatic" items (up to today).
// Each occurrence is recorded at most once, even if Jarvis was closed for a
// while or this runs twice; a notification lists what was recorded.
func (s *Service) RunAutoRecurring() []string {
	recs, err := s.RecurringList(All)
	if err != nil {
		return nil
	}
	today := s.Today()
	var notes []string
	for _, r := range recs {
		if r.Mode != "auto" || !r.Active {
			continue
		}
		for _, d := range s.pending(&r, today, 400) {
			t, err := s.PostOccurrence(r.ID, d, 0, 0)
			if err != nil {
				s.Log.Printf("finance: automatic recording of %q (%s) failed: %v", r.Title, d, err)
				continue
			}
			notes = append(notes, fmt.Sprintf("%s %s (%s)", r.Title, FormatMoney(int64(t.Amount), t.Currency), d))
		}
	}
	return notes
}

// ---------------------------------------------------------------- budgets

// Budget is a spending limit for a category (or all expenses).
type Budget struct {
	ID           int64  `json:"id"`
	Env          string `json:"env"`
	Name         string `json:"name"`
	CategoryID   int64  `json:"categoryId"`
	CategoryName string `json:"categoryName"`
	Period       string `json:"period"` // monthly | custom
	StartDate    string `json:"startDate"`
	EndDate      string `json:"endDate"`
	Amount       Amount `json:"amount"`
	Currency     string `json:"currency"`
	WarnPct      int    `json:"warnPct"`
	Active       bool   `json:"active"`

	PeriodFrom  string `json:"periodFrom"`
	PeriodTo    string `json:"periodTo"`
	Spent       Amount `json:"spent"`
	Remaining   Amount `json:"remaining"`
	Percent     int    `json:"percent"`
	State       string `json:"state"` // ok | warn | over
	Unconverted int    `json:"unconverted"`
}

// Budgets lists budgets with spending for the period containing `ref` (YYYY-MM-DD).
func (s *Service) Budgets(env, ref string) ([]Budget, error) {
	if ref == "" {
		ref = s.Today()
	}
	q := `SELECT b.id,b.env,b.name,COALESCE(b.category_id,0),COALESCE(c.name,''),b.period,b.start_date,b.end_date,b.amount_minor,b.currency,b.warn_pct,b.active
		FROM fin_budgets b LEFT JOIN fin_categories c ON c.id=b.category_id`
	args := []any{}
	if env != "" && env != All {
		q += ` WHERE b.env=?`
		args = append(args, env)
	}
	q += ` ORDER BY b.active DESC, c.name`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var list []Budget
	for rows.Next() {
		var b Budget
		var amt int64
		var act int
		rows.Scan(&b.ID, &b.Env, &b.Name, &b.CategoryID, &b.CategoryName, &b.Period, &b.StartDate, &b.EndDate, &amt, &b.Currency, &b.WarnPct, &act)
		b.Amount, b.Active = Amount(amt), act == 1
		list = append(list, b)
	}
	rows.Close()
	out := []Budget{}
	for _, b := range list {
		s.fillBudget(&b, ref)
		out = append(out, b)
	}
	return out, nil
}

func (s *Service) fillBudget(b *Budget, ref string) {
	if b.Period == "monthly" {
		b.PeriodFrom = ref[:7] + "-01"
		t, _ := time.Parse(DateFmt, b.PeriodFrom)
		b.PeriodTo = t.AddDate(0, 1, -1).Format(DateFmt)
	} else {
		b.PeriodFrom, b.PeriodTo = b.StartDate, b.EndDate
	}
	col := amtCol(b.Currency)
	q := `SELECT COALESCE(SUM(` + col + `),0), SUM(CASE WHEN ` + col + ` IS NULL THEN 1 ELSE 0 END) FROM fin_transactions WHERE deleted_at IS NULL AND kind='expense' AND env=? AND date>=? AND date<=?`
	args := []any{b.Env, b.PeriodFrom, b.PeriodTo}
	if b.CategoryID > 0 {
		q += ` AND category_id=?`
		args = append(args, b.CategoryID)
	}
	var spent int64
	var unconv sql.NullInt64
	s.DB.QueryRow(q, args...).Scan(&spent, &unconv)
	b.Spent, b.Unconverted = Amount(spent), int(unconv.Int64)
	b.Remaining = b.Amount - b.Spent
	if b.Amount > 0 {
		b.Percent = int(int64(b.Spent) * 100 / int64(b.Amount))
	}
	warn := b.WarnPct
	if warn <= 0 {
		warn = s.Settings().BudgetWarnPct
	}
	switch {
	case b.Spent > b.Amount:
		b.State = "over"
	case b.Percent >= warn:
		b.State = "warn"
	default:
		b.State = "ok"
	}
}

// SaveBudget creates or updates a budget.
func (s *Service) SaveBudget(b Budget) (*Budget, error) {
	b.Name = clean(b.Name, 80)
	if !ValidEnv(b.Env) {
		return nil, userErr("choose Personal or Business")
	}
	if b.Amount <= 0 {
		return nil, userErr("enter the budget amount")
	}
	if !ValidCurrency(b.Currency) {
		return nil, userErr("choose a currency")
	}
	if err := s.categoryOK(b.CategoryID, b.Env, "expense"); err != nil {
		return nil, err
	}
	if b.Period != "custom" {
		b.Period, b.StartDate, b.EndDate = "monthly", "", ""
	} else {
		if _, err := ParseDate(b.StartDate); err != nil {
			return nil, err
		}
		if _, err := ParseDate(b.EndDate); err != nil {
			return nil, err
		}
		if b.EndDate < b.StartDate {
			return nil, userErr("the end date is before the start date")
		}
	}
	if b.WarnPct <= 0 || b.WarnPct > 100 {
		b.WarnPct = s.Settings().BudgetWarnPct
	}
	now := store.Now()
	if b.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO fin_budgets(env,name,category_id,period,start_date,end_date,amount_minor,currency,warn_pct,active,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,1,?,?)`,
			b.Env, b.Name, nullID(b.CategoryID), b.Period, b.StartDate, b.EndDate, int64(b.Amount), b.Currency, b.WarnPct, now, now)
		if err != nil {
			return nil, err
		}
		b.ID, _ = res.LastInsertId()
		b.Active = true
	} else if _, err := s.DB.Exec(`UPDATE fin_budgets SET env=?,name=?,category_id=?,period=?,start_date=?,end_date=?,amount_minor=?,currency=?,warn_pct=?,active=?,updated_at=? WHERE id=?`,
		b.Env, b.Name, nullID(b.CategoryID), b.Period, b.StartDate, b.EndDate, int64(b.Amount), b.Currency, b.WarnPct, store.BoolInt(b.Active), now, b.ID); err != nil {
		return nil, err
	}
	s.audit(nil, "update", "budget", b.ID, "Budget saved: "+strings.TrimSpace(b.Name+" "+FormatMoney(int64(b.Amount), b.Currency)), nil, b)
	s.DB.QueryRow(`SELECT COALESCE(name,'') FROM fin_categories WHERE id=?`, b.CategoryID).Scan(&b.CategoryName)
	s.fillBudget(&b, s.Today())
	return &b, nil
}

// DeleteBudget removes a budget (spending records are untouched).
func (s *Service) DeleteBudget(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM fin_budgets WHERE id=?`, id)
	s.audit(nil, "delete", "budget", id, "Budget deleted", nil, nil)
	return err
}

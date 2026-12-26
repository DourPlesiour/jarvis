package finance

import (
	"database/sql"
	"errors"
	"strings"

	"jarvis/internal/store"
)

// ---------------------------------------------------------------- accounts

// AccountTypes are suggestions; any short label is accepted.
var AccountTypes = []string{"cash", "bank", "mobile", "card", "online", "other"}

// Account is a wallet, bank account or mobile-money account.
type Account struct {
	ID          int64  `json:"id"`
	Env         string `json:"env"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Currency    string `json:"currency"`
	Opening     Amount `json:"opening"`
	OpeningDate string `json:"openingDate"`
	Notes       string `json:"notes"`
	Archived    bool   `json:"archived"`
	Balance     Amount `json:"balance"`
	TxCount     int    `json:"txCount"`
	CreatedAt   string `json:"createdAt"`
	FX          FX     `json:"fx"`
}

const accountCols = `a.id,a.env,a.name,a.type,a.currency,a.opening_minor,a.opening_date,a.notes,a.archived,a.created_at,a.fx_usd_bdt,a.fx_usd_aud,
	(CASE WHEN a.opening_date <= ? THEN a.opening_minor ELSE 0 END) + COALESCE((SELECT SUM(CASE WHEN t.flow='in' THEN t.account_amount_minor ELSE -t.account_amount_minor END) FROM fin_transactions t WHERE t.account_id=a.id AND t.deleted_at IS NULL AND t.date <= ?),0),
	(SELECT COUNT(*) FROM fin_transactions t WHERE t.account_id=a.id AND t.deleted_at IS NULL)`

func scanAccount(sc interface{ Scan(...any) error }) (*Account, error) {
	var a Account
	var arch int
	var op, bal int64
	if err := sc.Scan(&a.ID, &a.Env, &a.Name, &a.Type, &a.Currency, &op, &a.OpeningDate, &a.Notes, &arch, &a.CreatedAt, &a.FX.USDBDT, &a.FX.USDAUD, &bal, &a.TxCount); err != nil {
		return nil, err
	}
	a.Opening, a.Balance, a.Archived = Amount(op), Amount(bal), arch == 1
	return &a, nil
}

// Accounts lists accounts of an environment ("all" for both) with balances as of a date (default today).
func (s *Service) Accounts(env string, asOf string, includeArchived bool) ([]Account, error) {
	if asOf == "" {
		asOf = "9999-12-31"
	}
	q := `SELECT ` + accountCols + ` FROM fin_accounts a WHERE 1=1`
	args := []any{asOf, asOf}
	if env != All && env != "" {
		q += ` AND a.env=?`
		args = append(args, env)
	}
	if !includeArchived {
		q += ` AND a.archived=0`
	}
	q += ` ORDER BY a.env, a.archived, a.name COLLATE NOCASE`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// Account loads one account (balance as of today and beyond).
func (s *Service) Account(id int64) (*Account, error) {
	a, err := scanAccount(s.DB.QueryRow(`SELECT `+accountCols+` FROM fin_accounts a WHERE a.id=?`, "9999-12-31", "9999-12-31", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, userErr("account not found")
	}
	return a, err
}

// SaveAccount creates or updates an account. The currency can't change once
// the account has transactions (their amounts are in that currency).
func (s *Service) SaveAccount(a Account) (*Account, error) {
	a.Name = clean(a.Name, 80)
	a.Type = clean(strings.ToLower(a.Type), 30)
	a.Notes = clean(a.Notes, 1000)
	if a.Name == "" {
		return nil, userErr("give the account a name")
	}
	if a.Type == "" {
		a.Type = "bank"
	}
	if !ValidEnv(a.Env) {
		return nil, userErr("choose Personal or Business")
	}
	if !ValidCurrency(a.Currency) {
		return nil, userErr("choose the account currency (BDT, USD or AUD)")
	}
	if a.OpeningDate == "" {
		a.OpeningDate = s.Today()
	}
	if _, err := ParseDate(a.OpeningDate); err != nil {
		return nil, err
	}
	now := store.Now()
	if a.ID == 0 {
		fx := s.CurrentFX()
		res, err := s.DB.Exec(`INSERT INTO fin_accounts(env,name,type,currency,opening_minor,opening_date,fx_usd_bdt,fx_usd_aud,notes,archived,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.Env, a.Name, a.Type, a.Currency, int64(a.Opening), a.OpeningDate, fx.USDBDT, fx.USDAUD, a.Notes, store.BoolInt(a.Archived), now, now)
		if err != nil {
			return nil, uniqueErr(err, "an account with this name already exists")
		}
		a.ID, _ = res.LastInsertId()
		s.audit(nil, "create", "account", a.ID, "Account created: "+a.Name+" ("+a.Currency+")", nil, a)
		return s.Account(a.ID)
	}
	old, err := s.Account(a.ID)
	if err != nil {
		return nil, err
	}
	if old.Currency != a.Currency && old.TxCount > 0 {
		return nil, userErr("the currency can't be changed because this account already has transactions")
	}
	if old.Env != a.Env && old.TxCount > 0 {
		return nil, userErr("an account with transactions can't move between Personal and Business")
	}
	if _, err := s.DB.Exec(`UPDATE fin_accounts SET env=?,name=?,type=?,currency=?,opening_minor=?,opening_date=?,notes=?,archived=?,updated_at=? WHERE id=?`,
		a.Env, a.Name, a.Type, a.Currency, int64(a.Opening), a.OpeningDate, a.Notes, store.BoolInt(a.Archived), now, a.ID); err != nil {
		return nil, uniqueErr(err, "an account with this name already exists")
	}
	s.audit(nil, "update", "account", a.ID, "Account updated: "+a.Name, old, a)
	return s.Account(a.ID)
}

// DeleteAccount removes an account only if nothing refers to it.
func (s *Service) DeleteAccount(id int64) error {
	a, err := s.Account(id)
	if err != nil {
		return err
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM fin_transactions WHERE account_id=?`, id).Scan(&n)
	if n > 0 {
		return userErr("this account has %d transaction(s) (including deleted ones in Trash). Archive it instead — archived accounts keep their history", n)
	}
	if _, err := s.DB.Exec(`DELETE FROM fin_accounts WHERE id=?`, id); err != nil {
		return err
	}
	s.audit(nil, "delete", "account", id, "Account deleted: "+a.Name, a, nil)
	return nil
}

// ---------------------------------------------------------------- categories

// Category groups income or expenses.
type Category struct {
	ID       int64  `json:"id"`
	Env      string `json:"env"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Builtin  bool   `json:"builtin"`
	Archived bool   `json:"archived"`
	Uses     int    `json:"uses"`
}

// Categories lists categories (env may be "all").
func (s *Service) Categories(env, kind string) ([]Category, error) {
	q := `SELECT c.id,c.env,c.kind,c.name,c.builtin,c.archived,(SELECT COUNT(*) FROM fin_transactions t WHERE t.category_id=c.id AND t.deleted_at IS NULL) FROM fin_categories c WHERE 1=1`
	args := []any{}
	if env != "" && env != All {
		q += ` AND c.env=?`
		args = append(args, env)
	}
	if kind != "" {
		q += ` AND c.kind=?`
		args = append(args, kind)
	}
	q += ` ORDER BY c.env, c.kind, c.archived, c.name COLLATE NOCASE`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		var b, a int
		rows.Scan(&c.ID, &c.Env, &c.Kind, &c.Name, &b, &a, &c.Uses)
		c.Builtin, c.Archived = b == 1, a == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCategory creates, renames or archives a category.
func (s *Service) SaveCategory(c Category) (*Category, error) {
	c.Name = clean(c.Name, 60)
	if c.Name == "" {
		return nil, userErr("give the category a name")
	}
	if c.ID == 0 {
		if !ValidEnv(c.Env) || (c.Kind != "income" && c.Kind != "expense") {
			return nil, userErr("choose Personal/Business and Income/Expense")
		}
		res, err := s.DB.Exec(`INSERT INTO fin_categories(env,kind,name,builtin,archived,created_at) VALUES(?,?,?,0,0,?)`, c.Env, c.Kind, c.Name, store.Now())
		if err != nil {
			return nil, uniqueErr(err, "that category already exists")
		}
		c.ID, _ = res.LastInsertId()
		s.audit(nil, "create", "category", c.ID, "Category created: "+c.Name, nil, c)
		return &c, nil
	}
	if _, err := s.DB.Exec(`UPDATE fin_categories SET name=?, archived=? WHERE id=?`, c.Name, store.BoolInt(c.Archived), c.ID); err != nil {
		return nil, uniqueErr(err, "that category already exists")
	}
	s.audit(nil, "update", "category", c.ID, "Category updated: "+c.Name, nil, c)
	return &c, nil
}

// DeleteCategory deletes an unused category (used ones should be archived).
func (s *Service) DeleteCategory(id int64) error {
	var n int
	s.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM fin_transactions WHERE category_id=?)+(SELECT COUNT(*) FROM fin_bills WHERE category_id=?)+(SELECT COUNT(*) FROM fin_recurring WHERE category_id=?)+(SELECT COUNT(*) FROM fin_budgets WHERE category_id=?)`, id, id, id, id).Scan(&n)
	if n > 0 {
		return userErr("this category is in use (%d record(s)). Archive it instead so history keeps its label", n)
	}
	_, err := s.DB.Exec(`DELETE FROM fin_categories WHERE id=?`, id)
	s.audit(nil, "delete", "category", id, "Category deleted", nil, nil)
	return err
}

func (s *Service) categoryOK(id int64, env, kind string) error {
	if id <= 0 {
		return nil
	}
	var e, k string
	if err := s.DB.QueryRow(`SELECT env,kind FROM fin_categories WHERE id=?`, id).Scan(&e, &k); err != nil {
		return userErr("category not found")
	}
	if e != env || k != kind {
		return userErr("that category belongs to %s %s, not %s %s", e, k, env, kind)
	}
	return nil
}

func (s *Service) categoryByName(env, kind, name string) int64 {
	var id int64
	s.DB.QueryRow(`SELECT id FROM fin_categories WHERE env=? AND kind=? AND name=? COLLATE NOCASE`, env, kind, name).Scan(&id)
	return id
}

// ---------------------------------------------------------------- contacts

// Contact is a customer or vendor.
type Contact struct {
	ID          int64  `json:"id"`
	Env         string `json:"env"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Company     string `json:"company"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Address     string `json:"address"`
	Currency    string `json:"currency"`
	Notes       string `json:"notes"`
	Archived    bool   `json:"archived"`
	CreatedAt   string `json:"createdAt"`
	Invoices    int    `json:"invoices"`
	Billed      Amount `json:"billed"`      // in Currency (or first invoice currency)
	Paid        Amount `json:"paid"`        // invoice payments
	Outstanding Amount `json:"outstanding"` // open invoices
	TotalsCur   string `json:"totalsCurrency"`
	MixedCur    bool   `json:"mixedCurrencies"`
}

// Contacts lists customers or vendors.
func (s *Service) Contacts(env, kind, q string, includeArchived bool) ([]Contact, error) {
	sqlq := `SELECT id,env,kind,name,company,email,phone,address,currency,notes,archived,created_at FROM fin_contacts WHERE 1=1`
	args := []any{}
	if env != "" && env != All {
		sqlq += ` AND env=?`
		args = append(args, env)
	}
	if kind != "" {
		sqlq += ` AND kind=?`
		args = append(args, kind)
	}
	if !includeArchived {
		sqlq += ` AND archived=0`
	}
	if q = strings.TrimSpace(q); q != "" {
		sqlq += ` AND (name LIKE ? OR company LIKE ? OR email LIKE ? OR phone LIKE ?)`
		l := "%" + q + "%"
		args = append(args, l, l, l, l)
	}
	sqlq += ` ORDER BY name COLLATE NOCASE LIMIT 2000`
	rows, err := s.DB.Query(sqlq, args...)
	if err != nil {
		return nil, err
	}
	out := []Contact{}
	for rows.Next() {
		var c Contact
		var a int
		rows.Scan(&c.ID, &c.Env, &c.Kind, &c.Name, &c.Company, &c.Email, &c.Phone, &c.Address, &c.Currency, &c.Notes, &a, &c.CreatedAt)
		c.Archived = a == 1
		out = append(out, c)
	}
	rows.Close()
	for i := range out {
		if out[i].Kind == "customer" {
			s.fillContactTotals(&out[i])
		}
	}
	return out, nil
}

// fillContactTotals sums invoices per currency; the preferred (or most used)
// currency is shown, with a flag if invoices use several currencies.
func (s *Service) fillContactTotals(c *Contact) {
	rows, err := s.DB.Query(`SELECT i.currency, COUNT(*), SUM(`+invoiceDueExpr+`),
		SUM(COALESCE((SELECT SUM(t.amount_minor) FROM fin_transactions t WHERE t.invoice_id=i.id AND t.deleted_at IS NULL),0))
		FROM fin_invoices i WHERE i.customer_id=? AND i.status<>'draft' AND i.status<>'cancelled' GROUP BY i.currency ORDER BY COUNT(*) DESC`, c.ID)
	if err != nil {
		return
	}
	defer rows.Close()
	first := true
	for rows.Next() {
		var cur string
		var n int
		var billed, paid int64
		rows.Scan(&cur, &n, &billed, &paid)
		c.Invoices += n
		if first || cur == c.Currency {
			c.TotalsCur, c.Billed, c.Paid, c.Outstanding = cur, Amount(billed), Amount(paid), Amount(billed-paid)
		}
		if !first {
			c.MixedCur = true
		}
		first = false
	}
}

// Contact loads one contact with totals.
func (s *Service) Contact(id int64) (*Contact, error) {
	var c Contact
	var a int
	err := s.DB.QueryRow(`SELECT id,env,kind,name,company,email,phone,address,currency,notes,archived,created_at FROM fin_contacts WHERE id=?`, id).
		Scan(&c.ID, &c.Env, &c.Kind, &c.Name, &c.Company, &c.Email, &c.Phone, &c.Address, &c.Currency, &c.Notes, &a, &c.CreatedAt)
	if err != nil {
		return nil, userErr("contact not found")
	}
	c.Archived = a == 1
	if c.Kind == "customer" {
		s.fillContactTotals(&c)
	}
	return &c, nil
}

// SaveContact creates or updates a customer or vendor.
func (s *Service) SaveContact(c Contact) (*Contact, error) {
	c.Name = clean(c.Name, 120)
	c.Company = clean(c.Company, 120)
	c.Email = clean(c.Email, 200)
	c.Phone = clean(c.Phone, 60)
	c.Address = clean(c.Address, 600)
	c.Notes = clean(c.Notes, 2000)
	if c.Name == "" {
		return nil, userErr("enter a name")
	}
	if c.Kind != "customer" && c.Kind != "vendor" {
		return nil, userErr("choose customer or vendor")
	}
	if !ValidEnv(c.Env) {
		c.Env = Business
	}
	if c.Currency != "" && !ValidCurrency(c.Currency) {
		return nil, userErr("unsupported currency")
	}
	if c.Email != "" && (!strings.Contains(c.Email, "@") || strings.ContainsAny(c.Email, " \t\n")) {
		return nil, userErr("that email address doesn't look right")
	}
	now := store.Now()
	if c.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO fin_contacts(env,kind,name,company,email,phone,address,currency,notes,archived,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			c.Env, c.Kind, c.Name, c.Company, c.Email, c.Phone, c.Address, c.Currency, c.Notes, store.BoolInt(c.Archived), now, now)
		if err != nil {
			return nil, err
		}
		c.ID, _ = res.LastInsertId()
		s.audit(nil, "create", "contact", c.ID, "Contact created: "+c.Name, nil, c)
		return s.Contact(c.ID)
	}
	if _, err := s.DB.Exec(`UPDATE fin_contacts SET env=?,kind=?,name=?,company=?,email=?,phone=?,address=?,currency=?,notes=?,archived=?,updated_at=? WHERE id=?`,
		c.Env, c.Kind, c.Name, c.Company, c.Email, c.Phone, c.Address, c.Currency, c.Notes, store.BoolInt(c.Archived), now, c.ID); err != nil {
		return nil, err
	}
	s.audit(nil, "update", "contact", c.ID, "Contact updated: "+c.Name, nil, c)
	return s.Contact(c.ID)
}

// DeleteContact deletes a contact that has no invoices, bills or transactions.
func (s *Service) DeleteContact(id int64) error {
	var n int
	s.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM fin_invoices WHERE customer_id=?)+(SELECT COUNT(*) FROM fin_bills WHERE vendor_id=?)+(SELECT COUNT(*) FROM fin_transactions WHERE contact_id=?)`, id, id, id).Scan(&n)
	if n > 0 {
		return userErr("this contact is used by %d record(s). Archive it instead", n)
	}
	_, err := s.DB.Exec(`DELETE FROM fin_contacts WHERE id=?`, id)
	s.audit(nil, "delete", "contact", id, "Contact deleted", nil, nil)
	return err
}

func uniqueErr(err error, msg string) error {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
		return userErr("%s", msg)
	}
	return err
}

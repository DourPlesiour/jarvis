package finance

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"jarvis/internal/store"
)

// TxInput is what the interface sends to create or edit income or an expense.
type TxInput struct {
	ID            int64  `json:"id"`
	Env           string `json:"env"`
	Kind          string `json:"kind"` // income | expense
	Title         string `json:"title"`
	Date          string `json:"date"`
	AccountID     int64  `json:"accountId"`
	Amount        Amount `json:"amount"`
	Currency      string `json:"currency"`
	AccountAmount Amount `json:"accountAmount"` // only when the currency differs from the account's
	CategoryID    int64  `json:"categoryId"`
	ContactID     int64  `json:"contactId"`
	InvoiceID     int64  `json:"invoiceId"`
	BillID        int64  `json:"billId"`
	PaymentMethod string `json:"paymentMethod"`
	Description   string `json:"description"`
	Project       string `json:"project"`
	FX            *FX    `json:"fx"`        // explicit rates (optional)
	ClientRef     string `json:"clientRef"` // idempotency key from the form
	Force         bool   `json:"force"`     // the user confirmed a probable duplicate

	recurringID int64
}

// Transaction is a stored ledger entry with display names joined in.
type Transaction struct {
	ID            int64             `json:"id"`
	Env           string            `json:"env"`
	Kind          string            `json:"kind"`
	Flow          string            `json:"flow"`
	Title         string            `json:"title"`
	Date          string            `json:"date"`
	AccountID     int64             `json:"accountId"`
	AccountName   string            `json:"accountName"`
	AccountCur    string            `json:"accountCurrency"`
	Amount        Amount            `json:"amount"`
	Currency      string            `json:"currency"`
	AccountAmount Amount            `json:"accountAmount"`
	FX            FX                `json:"fx"`
	Converted     map[string]*int64 `json:"converted"`
	ReportCur     string            `json:"reportCurrency"`
	CategoryID    int64             `json:"categoryId"`
	CategoryName  string            `json:"categoryName"`
	ContactID     int64             `json:"contactId"`
	ContactName   string            `json:"contactName"`
	InvoiceID     int64             `json:"invoiceId"`
	InvoiceNumber string            `json:"invoiceNumber"`
	BillID        int64             `json:"billId"`
	BillTitle     string            `json:"billTitle"`
	RecurringID   int64             `json:"recurringId"`
	TransferID    int64             `json:"transferId"`
	SplitID       int64             `json:"splitId"`
	AccountEnv    string            `json:"accountEnv"`
	PaymentMethod string            `json:"paymentMethod"`
	Description   string            `json:"description"`
	Project       string            `json:"project"`
	Attachments   int               `json:"attachments"`
	DeletedAt     string            `json:"deletedAt,omitempty"`
	CreatedAt     string            `json:"createdAt"`
	UpdatedAt     string            `json:"updatedAt"`
}

const txSelect = `SELECT t.id,t.env,t.kind,t.flow,t.title,t.date,t.account_id,COALESCE(a.name,''),COALESCE(a.currency,''),t.amount_minor,t.currency,t.account_amount_minor,
	t.fx_usd_bdt,t.fx_usd_aud,t.fx_source,t.fx_as_of,t.amt_bdt,t.amt_usd,t.amt_aud,t.report_currency,
	COALESCE(t.category_id,0),COALESCE(c.name,''),COALESCE(t.contact_id,0),COALESCE(p.name,''),COALESCE(t.invoice_id,0),COALESCE(i.number,''),
	COALESCE(t.bill_id,0),COALESCE(b.title,''),COALESCE(t.recurring_id,0),COALESCE(t.transfer_id,0),t.payment_method,t.description,t.project,
	(SELECT COUNT(*) FROM fin_attachments x WHERE x.owner_type='transaction' AND x.owner_id=t.id AND x.deleted_at IS NULL),
	COALESCE(t.deleted_at,''),t.created_at,t.updated_at,t.split_id,COALESCE(a.env,t.env)
	FROM fin_transactions t
	LEFT JOIN fin_accounts a ON a.id=t.account_id
	LEFT JOIN fin_categories c ON c.id=t.category_id
	LEFT JOIN fin_contacts p ON p.id=t.contact_id
	LEFT JOIN fin_invoices i ON i.id=t.invoice_id
	LEFT JOIN fin_bills b ON b.id=t.bill_id`

func scanTx(sc interface{ Scan(...any) error }) (*Transaction, error) {
	var t Transaction
	var amt, acc int64
	var bdt, usd, aud sql.NullInt64
	if err := sc.Scan(&t.ID, &t.Env, &t.Kind, &t.Flow, &t.Title, &t.Date, &t.AccountID, &t.AccountName, &t.AccountCur, &amt, &t.Currency, &acc,
		&t.FX.USDBDT, &t.FX.USDAUD, &t.FX.Source, &t.FX.AsOf, &bdt, &usd, &aud, &t.ReportCur,
		&t.CategoryID, &t.CategoryName, &t.ContactID, &t.ContactName, &t.InvoiceID, &t.InvoiceNumber,
		&t.BillID, &t.BillTitle, &t.RecurringID, &t.TransferID, &t.PaymentMethod, &t.Description, &t.Project,
		&t.Attachments, &t.DeletedAt, &t.CreatedAt, &t.UpdatedAt, &t.SplitID, &t.AccountEnv); err != nil {
		return nil, err
	}
	t.Amount, t.AccountAmount = Amount(amt), Amount(acc)
	nv := func(n sql.NullInt64) *int64 {
		if !n.Valid {
			return nil
		}
		v := n.Int64
		return &v
	}
	t.Converted = map[string]*int64{BDT: nv(bdt), USD: nv(usd), AUD: nv(aud)}
	return &t, nil
}

// Transaction loads one entry.
func (s *Service) Transaction(id int64) (*Transaction, error) {
	t, err := scanTx(s.DB.QueryRow(txSelect+` WHERE t.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, userErr("transaction not found")
	}
	return t, err
}

func (s *Service) txByRef(ref string) *Transaction {
	if ref == "" {
		return nil
	}
	t, err := scanTx(s.DB.QueryRow(txSelect+` WHERE t.client_ref=?`, ref))
	if err != nil {
		return nil
	}
	return t
}

// TxFilter selects transactions for lists and searches.
type TxFilter struct {
	Env        string
	Kind       string // income | expense | transfer | "" (all)
	AccountID  int64
	CategoryID int64
	ContactID  int64
	InvoiceID  int64
	From, To   string
	Currency   string
	Query      string
	Trash      bool
	Sort       string // date | amount | title
	Desc       bool
	Limit      int
	Offset     int
}

// TxList is a page of transactions with totals for the whole filter.
type TxList struct {
	Rows      []Transaction    `json:"rows"`
	Total     int              `json:"total"`
	Sums      map[string]int64 `json:"sums"` // income/expense in the reporting currency
	SumCur    string           `json:"sumCurrency"`
	Unconvert int              `json:"unconverted"`
}

func (f TxFilter) where() (string, []any) {
	w := []string{}
	args := []any{}
	if f.Trash {
		w = append(w, "t.deleted_at IS NOT NULL")
	} else {
		w = append(w, "t.deleted_at IS NULL")
	}
	if f.Env != "" && f.Env != All {
		w = append(w, "t.env=?")
		args = append(args, f.Env)
	}
	if f.Kind != "" {
		w = append(w, "t.kind=?")
		args = append(args, f.Kind)
	}
	if f.AccountID > 0 {
		w = append(w, "t.account_id=?")
		args = append(args, f.AccountID)
	}
	if f.CategoryID > 0 {
		w = append(w, "t.category_id=?")
		args = append(args, f.CategoryID)
	}
	if f.ContactID > 0 {
		w = append(w, "t.contact_id=?")
		args = append(args, f.ContactID)
	}
	if f.InvoiceID > 0 {
		w = append(w, "t.invoice_id=?")
		args = append(args, f.InvoiceID)
	}
	if f.From != "" {
		w = append(w, "t.date>=?")
		args = append(args, f.From)
	}
	if f.To != "" {
		w = append(w, "t.date<=?")
		args = append(args, f.To)
	}
	if f.Currency != "" {
		w = append(w, "t.currency=?")
		args = append(args, f.Currency)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		cond := "(t.title LIKE ? OR t.description LIKE ? OR t.project LIKE ? OR t.payment_method LIKE ? OR c.name LIKE ? OR p.name LIKE ? OR i.number LIKE ? OR a.name LIKE ? OR t.date LIKE ?"
		args = append(args, like, like, like, like, like, like, like, like, like)
		if v, err := ParseAmount(q); err == nil && v != 0 {
			if v < 0 {
				v = -v
			}
			cond += " OR t.amount_minor=? OR t.account_amount_minor=?"
			args = append(args, v, v)
		}
		w = append(w, cond+")")
	}
	return " WHERE " + strings.Join(w, " AND "), args
}

// ListTransactions returns a filtered, sorted page.
func (s *Service) ListTransactions(f TxFilter) (*TxList, error) {
	where, args := f.where()
	from := ` FROM fin_transactions t LEFT JOIN fin_accounts a ON a.id=t.account_id LEFT JOIN fin_categories c ON c.id=t.category_id
		LEFT JOIN fin_contacts p ON p.id=t.contact_id LEFT JOIN fin_invoices i ON i.id=t.invoice_id`
	out := &TxList{Rows: []Transaction{}, Sums: map[string]int64{}}
	cur := s.ReportingCurrency(f.Env)
	out.SumCur = cur
	col := amtCol(cur)
	var inc, exp sql.NullInt64
	if err := s.DB.QueryRow(`SELECT COUNT(*), SUM(CASE WHEN t.kind='income' THEN t.`+col+` END), SUM(CASE WHEN t.kind='expense' THEN t.`+col+` END),
		SUM(CASE WHEN t.kind<>'transfer' AND t.`+col+` IS NULL THEN 1 ELSE 0 END)`+from+where, args...).Scan(&out.Total, &inc, &exp, new(sql.NullInt64)); err != nil {
		return nil, err
	}
	s.DB.QueryRow(`SELECT COUNT(*)`+from+where+` AND t.kind<>'transfer' AND t.`+col+` IS NULL`, args...).Scan(&out.Unconvert)
	out.Sums["income"], out.Sums["expense"] = inc.Int64, exp.Int64
	order := "t.date"
	switch f.Sort {
	case "amount":
		order = "t." + col
	case "title":
		order = "t.title COLLATE NOCASE"
	case "account":
		order = "a.name COLLATE NOCASE"
	case "category":
		order = "c.name COLLATE NOCASE"
	}
	dir := " ASC"
	if f.Desc || f.Sort == "" {
		dir = " DESC"
	}
	if f.Limit <= 0 || f.Limit > 5000 {
		f.Limit = 200
	}
	rows, err := s.DB.Query(txSelect+where+` ORDER BY `+order+dir+`, t.id`+dir+` LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTx(rows)
		if err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, *t)
	}
	return out, rows.Err()
}

func amtCol(cur string) string {
	switch cur {
	case BDT:
		return "amt_bdt"
	case AUD:
		return "amt_aud"
	}
	return "amt_usd"
}

// ---------------------------------------------------------------- create / edit

type accRow struct {
	id       int64
	env      string
	name     string
	currency string
	archived bool
}

func loadAcc(q interface {
	QueryRow(string, ...any) *sql.Row
}, id int64) (*accRow, error) {
	var a accRow
	var arch int
	if err := q.QueryRow(`SELECT id,env,name,currency,archived FROM fin_accounts WHERE id=?`, id).Scan(&a.id, &a.env, &a.name, &a.currency, &arch); err != nil {
		return nil, userErr("choose an account")
	}
	a.archived = arch == 1
	return &a, nil
}

// SaveTransaction creates or updates income or an expense.
func (s *Service) SaveTransaction(in TxInput) (*Transaction, error) {
	in.Title = clean(in.Title, 200)
	in.Description = clean(in.Description, 4000)
	in.Project = clean(in.Project, 120)
	in.PaymentMethod = clean(in.PaymentMethod, 60)
	in.ClientRef = clean(in.ClientRef, 80)
	if in.Kind != "income" && in.Kind != "expense" {
		return nil, userErr("choose income or expense")
	}
	if in.Amount <= 0 {
		return nil, userErr("enter an amount greater than zero")
	}
	if in.Date == "" {
		in.Date = s.Today()
	}
	if _, err := ParseDate(in.Date); err != nil {
		return nil, err
	}
	if !ValidCurrency(in.Currency) {
		return nil, userErr("choose a currency")
	}
	// Idempotency: the same form submitted twice returns the first result.
	if in.ID == 0 {
		if t := s.txByRef(in.ClientRef); t != nil {
			return t, nil
		}
	}
	acc, err := loadAcc(s.DB, in.AccountID)
	if err != nil {
		return nil, err
	}
	if in.Env == "" {
		in.Env = acc.env
	}
	if !ValidEnv(in.Env) {
		return nil, userErr("choose Personal or Business")
	}
	// The entry counts in in.Env; the money may sit in an account of the other
	// ledger (paid with a business card, client paid you personally …). See share.go.
	if in.Title == "" {
		if in.Kind == "income" {
			return nil, userErr("give the income a title")
		}
		return nil, userErr("give the expense a title")
	}
	if err := s.categoryOK(in.CategoryID, in.Env, in.Kind); err != nil {
		return nil, err
	}
	if in.ContactID > 0 {
		if _, err := s.Contact(in.ContactID); err != nil {
			return nil, err
		}
	}
	if in.InvoiceID > 0 && in.Kind != "income" {
		return nil, userErr("only income can be linked to an invoice")
	}
	if in.BillID > 0 && in.Kind != "expense" {
		return nil, userErr("only an expense can pay a bill")
	}

	var old *Transaction
	if in.ID > 0 {
		old, err = s.Transaction(in.ID)
		if err != nil {
			return nil, err
		}
		if old.DeletedAt != "" {
			return nil, userErr("restore this transaction from Trash before editing it")
		}
		if old.Kind == "transfer" || old.TransferID > 0 {
			return nil, userErr("transfers are edited from the Transfers list (delete and record again)")
		}
	} else if acc.archived {
		return nil, userErr("the account %q is archived. Unarchive it to add transactions", acc.name)
	}

	// Rates: a new entry freezes the current (or entered) rates; an edit keeps
	// its original rates unless the user explicitly enters new ones.
	var fx FX
	if old != nil && (in.FX == nil || (in.FX.USDBDT == "" && in.FX.USDAUD == "")) {
		fx = old.FX
	} else {
		fx, err = s.fxFor(in.FX)
		if err != nil {
			return nil, err
		}
	}
	accAmount := int64(in.Amount)
	if in.Currency != acc.currency {
		if in.AccountAmount > 0 {
			accAmount = int64(in.AccountAmount)
		} else if fx.Valid() {
			accAmount, _ = fx.Convert(int64(in.Amount), in.Currency, acc.currency)
		} else {
			return nil, userErr("no exchange rate is available yet. Enter how much %s left/arrived in the %s account, or set rates in Finance › Settings", acc.currency, acc.name)
		}
		if accAmount <= 0 {
			return nil, userErr("the amount in the account's currency must be greater than zero")
		}
	}

	if in.ID == 0 && !in.Force {
		if err := s.duplicateCheck(in, acc); err != nil {
			return nil, err
		}
	}

	var id int64
	err = s.DB.Tx(func(tx *sql.Tx) error {
		if in.InvoiceID > 0 {
			if err := s.checkInvoicePayment(tx, in.InvoiceID, in.ID, in.Currency, int64(in.Amount)); err != nil {
				return err
			}
			if in.ContactID == 0 {
				tx.QueryRow(`SELECT COALESCE(customer_id,0) FROM fin_invoices WHERE id=?`, in.InvoiceID).Scan(&in.ContactID)
			}
		}
		if in.BillID > 0 {
			if err := s.checkBillPayment(tx, in.BillID, in.ID, in.Env, in.Currency, int64(in.Amount)); err != nil {
				return err
			}
			if in.ContactID == 0 {
				tx.QueryRow(`SELECT COALESCE(vendor_id,0) FROM fin_bills WHERE id=?`, in.BillID).Scan(&in.ContactID)
			}
		}
		flow := "in"
		if in.Kind == "expense" {
			flow = "out"
		}
		var err error
		id, err = s.writeTx(tx, txRow{id: in.ID, env: in.Env, kind: in.Kind, flow: flow, title: in.Title, date: in.Date, accountID: acc.id,
			amount: int64(in.Amount), currency: in.Currency, accAmount: accAmount, fx: fx, categoryID: in.CategoryID, contactID: in.ContactID,
			invoiceID: in.InvoiceID, billID: in.BillID, recurringID: in.recurringID, method: in.PaymentMethod, desc: in.Description,
			project: in.Project, ref: in.ClientRef})
		if err != nil {
			return err
		}
		label := map[string]string{"income": "Income", "expense": "Expense"}[in.Kind]
		summary := fmt.Sprintf("%s %s: %s %s on %s", label, map[bool]string{true: "edited", false: "recorded"}[old != nil], in.Title, FormatMoney(int64(in.Amount), in.Currency), in.Date)
		action := "create"
		if old != nil {
			action = "update"
		}
		s.audit(tx, action, "transaction", id, summary, old, in)
		return nil
	})
	if err != nil {
		if strings.Contains(err.Error(), "ux_fin_tx_ref") || strings.Contains(err.Error(), "client_ref") {
			if t := s.txByRef(in.ClientRef); t != nil {
				return t, nil
			}
		}
		return nil, err
	}
	return s.Transaction(id)
}

type txRow struct {
	id                                       int64
	env, kind, flow, title, date             string
	accountID                                int64
	amount                                   int64
	currency                                 string
	accAmount                                int64
	fx                                       FX
	categoryID, contactID, invoiceID, billID int64
	recurringID, transferID                  int64
	method, desc, project, ref               string
}

// writeTx inserts or updates one ledger row with its frozen conversions.
func (s *Service) writeTx(tx *sql.Tx, r txRow) (int64, error) {
	bdt, usd, aud := r.fx.ConvertAll(r.amount, r.currency)
	if !r.fx.Valid() {
		r.fx.USDBDT, r.fx.USDAUD = "", ""
		if r.fx.Source == "" {
			r.fx.Source = "none"
		}
	}
	rep := s.ReportingCurrency(r.env)
	now := store.Now()
	if r.id == 0 {
		res, err := tx.Exec(`INSERT INTO fin_transactions(env,kind,flow,title,date,account_id,amount_minor,currency,account_amount_minor,
			fx_usd_bdt,fx_usd_aud,fx_source,fx_as_of,amt_bdt,amt_usd,amt_aud,report_currency,category_id,contact_id,invoice_id,bill_id,recurring_id,transfer_id,
			payment_method,description,project,client_ref,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.env, r.kind, r.flow, r.title, r.date, r.accountID, r.amount, r.currency, r.accAmount,
			r.fx.USDBDT, r.fx.USDAUD, r.fx.Source, r.fx.AsOf, bdt, usd, aud, rep, nullID(r.categoryID), nullID(r.contactID), nullID(r.invoiceID), nullID(r.billID), nullID(r.recurringID), nullID(r.transferID),
			r.method, r.desc, r.project, nullStr(r.ref), now, now)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := tx.Exec(`UPDATE fin_transactions SET env=?,kind=?,flow=?,title=?,date=?,account_id=?,amount_minor=?,currency=?,account_amount_minor=?,
		fx_usd_bdt=?,fx_usd_aud=?,fx_source=?,fx_as_of=?,amt_bdt=?,amt_usd=?,amt_aud=?,category_id=?,contact_id=?,invoice_id=?,bill_id=?,
		payment_method=?,description=?,project=?,updated_at=? WHERE id=?`,
		r.env, r.kind, r.flow, r.title, r.date, r.accountID, r.amount, r.currency, r.accAmount,
		r.fx.USDBDT, r.fx.USDAUD, r.fx.Source, r.fx.AsOf, bdt, usd, aud, nullID(r.categoryID), nullID(r.contactID), nullID(r.invoiceID), nullID(r.billID),
		r.method, r.desc, r.project, now, r.id)
	return r.id, err
}

// duplicateCheck catches the two classic double-counting mistakes.
func (s *Service) duplicateCheck(in TxInput, acc *accRow) error {
	var id int64
	err := s.DB.QueryRow(`SELECT id FROM fin_transactions WHERE deleted_at IS NULL AND env=? AND kind=? AND account_id=? AND date=? AND amount_minor=? AND currency=? AND lower(title)=lower(?) LIMIT 1`,
		in.Env, in.Kind, acc.id, in.Date, int64(in.Amount), in.Currency, in.Title).Scan(&id)
	if err == nil {
		return &DuplicateError{Code: "duplicate", Match: id,
			Msg: fmt.Sprintf("An identical %s (%s, %s on %s in %s) already exists. Save it again anyway?", in.Kind, in.Title, FormatMoney(int64(in.Amount), in.Currency), in.Date, acc.name)}
	}
	if in.Kind == "income" && in.InvoiceID == 0 && in.ContactID > 0 {
		inv, _ := s.OpenInvoices(in.ContactID)
		for _, iv := range inv {
			if iv.Currency == in.Currency && int64(iv.Outstanding) == int64(in.Amount) {
				return &DuplicateError{Code: "invoice_payment", Match: map[string]any{"id": iv.ID, "number": iv.Number},
					Msg: fmt.Sprintf("Invoice %s from this customer has exactly %s outstanding. If this money is that payment, record it against the invoice instead so it isn't counted twice.", iv.Number, FormatMoney(int64(iv.Outstanding), iv.Currency))}
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------- delete / restore

// DeleteTransaction moves an entry (or a whole transfer) to Trash.
func (s *Service) DeleteTransaction(id int64) error {
	t, err := s.Transaction(id)
	if err != nil {
		return err
	}
	if t.DeletedAt != "" {
		return nil
	}
	if t.TransferID > 0 {
		return s.DeleteTransfer(t.TransferID)
	}
	if t.RecurringID > 0 {
		// Keep the date handled (as skipped) so automatic recording never
		// re-creates something the user deliberately deleted.
		s.DB.Exec(`UPDATE fin_recurring_occ SET status='skipped', transaction_id=NULL WHERE transaction_id=?`, id)
	}
	_, err = s.DB.Exec(`UPDATE fin_transactions SET deleted_at=?, client_ref=NULL, updated_at=? WHERE id=?`, store.Now(), store.Now(), id)
	if err == nil {
		s.audit(nil, "delete", "transaction", id, fmt.Sprintf("Moved to Trash: %s %s (%s)", t.Title, FormatMoney(int64(t.Amount), t.Currency), t.Date), t, nil)
	}
	return err
}

// RestoreTransaction brings an entry back from Trash.
func (s *Service) RestoreTransaction(id int64) error {
	t, err := s.Transaction(id)
	if err != nil {
		return err
	}
	if t.DeletedAt == "" {
		return nil
	}
	if t.TransferID > 0 {
		return s.RestoreTransfer(t.TransferID)
	}
	return s.DB.Tx(func(tx *sql.Tx) error {
		if t.InvoiceID > 0 {
			if err := s.checkInvoicePayment(tx, t.InvoiceID, t.ID, t.Currency, int64(t.Amount)); err != nil {
				return userErr("can't restore: %v", err)
			}
		}
		if t.BillID > 0 {
			if err := s.checkBillPayment(tx, t.BillID, t.ID, t.Env, t.Currency, int64(t.Amount)); err != nil {
				return userErr("can't restore: %v", err)
			}
		}
		if _, err := tx.Exec(`UPDATE fin_transactions SET deleted_at=NULL, updated_at=? WHERE id=?`, store.Now(), id); err != nil {
			return err
		}
		if t.RecurringID > 0 {
			tx.Exec(`UPDATE fin_recurring_occ SET status='posted', transaction_id=? WHERE recurring_id=? AND due_date=? AND transaction_id IS NULL`, id, t.RecurringID, t.Date)
		}
		s.audit(tx, "restore", "transaction", id, "Restored from Trash: "+t.Title, nil, nil)
		return nil
	})
}

// PurgeTrash permanently removes entries that are in Trash (older than days, 0 = all).
func (s *Service) PurgeTrash(days int) (int, error) {
	cutoff := "9999"
	if days > 0 {
		cutoff = store.FormatTime(s.Now().AddDate(0, 0, -days))
	}
	var ids []int64
	rows, err := s.DB.Query(`SELECT id FROM fin_transactions WHERE deleted_at IS NOT NULL AND deleted_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	err = s.DB.Tx(func(tx *sql.Tx) error {
		for _, id := range ids {
			tx.Exec(`UPDATE fin_attachments SET deleted_at=? WHERE owner_type='transaction' AND owner_id=? AND deleted_at IS NULL`, store.Now(), id)
			tx.Exec(`UPDATE fin_recurring_occ SET transaction_id=NULL WHERE transaction_id=?`, id)
			if _, err := tx.Exec(`DELETE FROM fin_transactions WHERE id=?`, id); err != nil {
				return err
			}
		}
		tx.Exec(`DELETE FROM fin_transfers WHERE deleted_at IS NOT NULL AND id NOT IN (SELECT transfer_id FROM fin_transactions WHERE transfer_id IS NOT NULL)`)
		if len(ids) > 0 {
			s.audit(tx, "purge", "transaction", 0, "Permanently deleted "+strconv.Itoa(len(ids))+" transaction(s) from Trash", ids, nil)
		}
		return nil
	})
	s.cleanAttachmentFiles()
	return len(ids), err
}

// ---------------------------------------------------------------- transfers

// TransferInput moves money between two accounts.
type TransferInput struct {
	Date          string `json:"date"`
	FromAccountID int64  `json:"fromAccountId"`
	ToAccountID   int64  `json:"toAccountId"`
	FromAmount    Amount `json:"fromAmount"`
	ToAmount      Amount `json:"toAmount"` // required when currencies differ (unless rates are available)
	Fee           Amount `json:"fee"`      // charged in the sending account's currency
	Note          string `json:"note"`
	Method        string `json:"method"`   // "" (plain transfer) | withdrawal | p2p
	Platform      string `json:"platform"` // Payoneer, Binance P2P, …
	ClientRef     string `json:"clientRef"`
	FX            *FX    `json:"fx"`
}

// Transfer is a stored transfer.
type Transfer struct {
	ID          int64  `json:"id"`
	Date        string `json:"date"`
	FromAccount int64  `json:"fromAccountId"`
	FromName    string `json:"fromName"`
	FromCur     string `json:"fromCurrency"`
	FromEnv     string `json:"fromEnv"`
	ToAccount   int64  `json:"toAccountId"`
	ToName      string `json:"toName"`
	ToCur       string `json:"toCurrency"`
	ToEnv       string `json:"toEnv"`
	FromAmount  Amount `json:"fromAmount"`
	ToAmount    Amount `json:"toAmount"`
	Rate        string `json:"rate"`
	Fee         Amount `json:"fee"`
	Note        string `json:"note"`
	Method      string `json:"method"`
	MethodLabel string `json:"methodLabel"`
	Platform    string `json:"platform"`
	// Compared with the market rate frozen when the transfer was recorded
	// (only for transfers between currencies).
	MarketRate   string  `json:"marketRate,omitempty"`
	MarketAmount *Amount `json:"marketAmount,omitempty"`
	FXDiff       *Amount `json:"fxDiff,omitempty"`
	DeletedAt    string  `json:"deletedAt,omitempty"`
}

// transferMethods are the ways money moves between your own accounts.
var transferMethods = map[string]string{"": "Transfer", "withdrawal": "Withdrawal", "p2p": "P2P exchange", "settle": "Settle up"}

// transferLabels returns the ledger title prefix/suffix and payment method.
func transferLabels(method, platform string) (label, suffix, pay string) {
	label = transferMethods[method]
	pay = map[string]string{"withdrawal": "Withdrawal", "p2p": "P2P"}[method]
	if platform != "" {
		suffix = " (" + platform + ")"
		if pay != "" {
			pay += " · "
		}
		pay += platform
	}
	return
}

// CreateTransfer records a transfer as two linked ledger legs (never income or
// expense) plus, if there is a fee, a separate fee expense.
func (s *Service) CreateTransfer(in TransferInput) (*Transfer, error) {
	in.Note = clean(in.Note, 500)
	in.ClientRef = clean(in.ClientRef, 80)
	in.Platform = clean(in.Platform, 60)
	if _, ok := transferMethods[in.Method]; !ok {
		return nil, userErr("unknown transfer method %q", in.Method)
	}
	if in.ClientRef != "" {
		var id int64
		if s.DB.QueryRow(`SELECT id FROM fin_transfers WHERE client_ref=?`, in.ClientRef).Scan(&id) == nil {
			return s.Transfer(id)
		}
	}
	if in.Date == "" {
		in.Date = s.Today()
	}
	if _, err := ParseDate(in.Date); err != nil {
		return nil, err
	}
	if in.FromAccountID == in.ToAccountID {
		return nil, userErr("choose two different accounts")
	}
	from, err := loadAcc(s.DB, in.FromAccountID)
	if err != nil {
		return nil, userErr("choose the account the money leaves")
	}
	to, err := loadAcc(s.DB, in.ToAccountID)
	if err != nil {
		return nil, userErr("choose the account the money arrives in")
	}
	if from.archived || to.archived {
		return nil, userErr("unarchive the account first")
	}
	if in.FromAmount <= 0 {
		return nil, userErr("enter the amount sent")
	}
	if in.Fee < 0 {
		return nil, userErr("the fee can't be negative")
	}
	fx, err := s.fxFor(in.FX)
	if err != nil {
		return nil, err
	}
	toAmt := int64(in.FromAmount)
	if from.currency != to.currency {
		switch {
		case in.ToAmount > 0:
			toAmt = int64(in.ToAmount)
		case fx.Valid():
			toAmt, _ = fx.Convert(int64(in.FromAmount), from.currency, to.currency)
		default:
			return nil, userErr("enter the amount that arrived in %s", to.name)
		}
	}
	if in.Method == "settle" {
		// Platform holds the currency of the debt being repaid.
		if from.env == to.env {
			return nil, userErr("settling up needs one Personal and one Business account")
		}
		if in.Platform != from.currency && in.Platform != to.currency {
			return nil, userErr("to settle a %s amount, at least one of the accounts must be in %s", in.Platform, in.Platform)
		}
	}
	rate := RateString(newRat(toAmt, int64(in.FromAmount)))
	label, suffix, pay := transferLabels(in.Method, in.Platform)
	var tid int64
	err = s.DB.Tx(func(tx *sql.Tx) error {
		now := store.Now()
		res, err := tx.Exec(`INSERT INTO fin_transfers(date,from_account_id,to_account_id,from_minor,to_minor,rate,fee_minor,note,method,platform,client_ref,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			in.Date, from.id, to.id, int64(in.FromAmount), toAmt, rate, int64(in.Fee), in.Note, in.Method, in.Platform, nullStr(in.ClientRef), now, now)
		if err != nil {
			return err
		}
		tid, _ = res.LastInsertId()
		if _, err := s.writeTx(tx, txRow{env: from.env, kind: "transfer", flow: "out", title: label + " to " + to.name + suffix, method: pay, date: in.Date, accountID: from.id,
			amount: int64(in.FromAmount), currency: from.currency, accAmount: int64(in.FromAmount), fx: fx, transferID: tid, desc: in.Note}); err != nil {
			return err
		}
		if _, err := s.writeTx(tx, txRow{env: to.env, kind: "transfer", flow: "in", title: label + " from " + from.name + suffix, method: pay, date: in.Date, accountID: to.id,
			amount: toAmt, currency: to.currency, accAmount: toAmt, fx: fx, transferID: tid, desc: in.Note}); err != nil {
			return err
		}
		if in.Fee > 0 {
			catName := "Transaction Fees"
			if from.env == Personal {
				catName = "Bank & Transfer Fees"
			}
			cat := s.categoryByNameTx(tx, from.env, "expense", catName)
			if _, err := s.writeTx(tx, txRow{env: from.env, kind: "expense", flow: "out", title: "Transfer fee (" + from.name + " → " + to.name + ")", date: in.Date,
				accountID: from.id, amount: int64(in.Fee), currency: from.currency, accAmount: int64(in.Fee), fx: fx, transferID: tid, categoryID: cat, desc: in.Note}); err != nil {
				return err
			}
		}
		s.audit(tx, "create", "transfer", tid, fmt.Sprintf("%s %s (%s) → %s (%s) on %s", label+suffix, FormatMoney(int64(in.FromAmount), from.currency), from.name, FormatMoney(toAmt, to.currency), to.name, in.Date), nil, in)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Transfer(tid)
}

func (s *Service) categoryByNameTx(tx *sql.Tx, env, kind, name string) int64 {
	var id int64
	if tx.QueryRow(`SELECT id FROM fin_categories WHERE env=? AND kind=? AND name=? COLLATE NOCASE`, env, kind, name).Scan(&id) != nil {
		res, err := tx.Exec(`INSERT INTO fin_categories(env,kind,name,builtin,archived,created_at) VALUES(?,?,?,0,0,?)`, env, kind, name, store.Now())
		if err == nil {
			id, _ = res.LastInsertId()
		}
	}
	return id
}

const transferSelect = `SELECT r.id,r.date,r.from_account_id,fa.name,fa.currency,fa.env,r.to_account_id,ta.name,ta.currency,ta.env,r.from_minor,r.to_minor,r.rate,r.fee_minor,r.note,r.method,r.platform,COALESCE(r.deleted_at,''),
	COALESCE((SELECT x.fx_usd_bdt FROM fin_transactions x WHERE x.transfer_id=r.id AND x.kind='transfer' AND x.flow='in' LIMIT 1),''),
	COALESCE((SELECT x.fx_usd_aud FROM fin_transactions x WHERE x.transfer_id=r.id AND x.kind='transfer' AND x.flow='in' LIMIT 1),'')
	FROM fin_transfers r JOIN fin_accounts fa ON fa.id=r.from_account_id JOIN fin_accounts ta ON ta.id=r.to_account_id`

func scanTransfer(sc interface{ Scan(...any) error }) (*Transfer, error) {
	var t Transfer
	var f, to, fee int64
	var fx FX
	err := sc.Scan(&t.ID, &t.Date, &t.FromAccount, &t.FromName, &t.FromCur, &t.FromEnv, &t.ToAccount, &t.ToName, &t.ToCur, &t.ToEnv, &f, &to, &t.Rate, &fee, &t.Note, &t.Method, &t.Platform, &t.DeletedAt, &fx.USDBDT, &fx.USDAUD)
	t.FromAmount, t.ToAmount, t.Fee = Amount(f), Amount(to), Amount(fee)
	t.MethodLabel = transferMethods[t.Method]
	if m, ok := marketValue(fx, f, t.FromCur, t.ToCur); ok {
		ma, diff := Amount(m), Amount(to-m)
		t.MarketRate, t.MarketAmount, t.FXDiff = RateString(newRat(m, f)), &ma, &diff
	}
	return &t, err
}

// Transfer loads one transfer.
func (s *Service) Transfer(id int64) (*Transfer, error) {
	t, err := scanTransfer(s.DB.QueryRow(transferSelect+` WHERE r.id=?`, id))
	if err != nil {
		return nil, userErr("transfer not found")
	}
	return t, nil
}

// Transfers lists transfers touching an environment.
func (s *Service) Transfers(env, from, to string, limit int) ([]Transfer, error) {
	q := transferSelect + ` WHERE r.deleted_at IS NULL`
	args := []any{}
	if env != "" && env != All {
		q += ` AND (fa.env=? OR ta.env=?)`
		args = append(args, env, env)
	}
	if from != "" {
		q += ` AND r.date>=?`
		args = append(args, from)
	}
	if to != "" {
		q += ` AND r.date<=?`
		args = append(args, to)
	}
	if limit <= 0 || limit > 5000 {
		limit = 300
	}
	q += ` ORDER BY r.date DESC, r.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Transfer{}
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, nil
}

// DeleteTransfer moves a transfer and all its legs to Trash.
func (s *Service) DeleteTransfer(id int64) error {
	t, err := s.Transfer(id)
	if err != nil {
		return err
	}
	return s.DB.Tx(func(tx *sql.Tx) error {
		now := store.Now()
		tx.Exec(`UPDATE fin_transfers SET deleted_at=?, client_ref=NULL WHERE id=?`, now, id)
		if _, err := tx.Exec(`UPDATE fin_transactions SET deleted_at=?, updated_at=? WHERE transfer_id=? AND deleted_at IS NULL`, now, now, id); err != nil {
			return err
		}
		s.audit(tx, "delete", "transfer", id, fmt.Sprintf("Transfer moved to Trash: %s → %s on %s", t.FromName, t.ToName, t.Date), t, nil)
		return nil
	})
}

// RestoreTransfer restores a transfer and its legs.
func (s *Service) RestoreTransfer(id int64) error {
	return s.DB.Tx(func(tx *sql.Tx) error {
		tx.Exec(`UPDATE fin_transfers SET deleted_at=NULL WHERE id=?`, id)
		if _, err := tx.Exec(`UPDATE fin_transactions SET deleted_at=NULL, updated_at=? WHERE transfer_id=?`, store.Now(), id); err != nil {
			return err
		}
		s.audit(tx, "restore", "transfer", id, "Transfer restored from Trash", nil, nil)
		return nil
	})
}

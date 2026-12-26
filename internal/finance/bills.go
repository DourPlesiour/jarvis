package finance

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"jarvis/internal/store"
)

// Bill is money owed to a vendor (a payable) until payments are recorded.
type Bill struct {
	ID          int64         `json:"id"`
	Env         string        `json:"env"`
	VendorID    int64         `json:"vendorId"`
	VendorName  string        `json:"vendorName"`
	Title       string        `json:"title"`
	Reference   string        `json:"reference"`
	CategoryID  int64         `json:"categoryId"`
	Category    string        `json:"categoryName"`
	IssueDate   string        `json:"issueDate"`
	DueDate     string        `json:"dueDate"`
	Amount      Amount        `json:"amount"`
	Currency    string        `json:"currency"`
	Notes       string        `json:"notes"`
	Status      string        `json:"status"` // open | partial | paid | overdue | cancelled
	Paid        Amount        `json:"paid"`
	Outstanding Amount        `json:"outstanding"`
	CreatedAt   string        `json:"createdAt"`
	Payments    []Transaction `json:"payments,omitempty"`
}

const billPaidExpr = `COALESCE((SELECT SUM(t.amount_minor) FROM fin_transactions t WHERE t.bill_id=b.id AND t.deleted_at IS NULL),0)`
const billCols = `b.id,b.env,COALESCE(b.vendor_id,0),b.vendor_name,b.title,b.reference,COALESCE(b.category_id,0),COALESCE(c.name,''),b.issue_date,b.due_date,b.amount_minor,b.currency,b.notes,b.status,b.created_at,` + billPaidExpr

func (s *Service) scanBill(sc interface{ Scan(...any) error }) (*Bill, error) {
	var b Bill
	var amt, paid int64
	var st string
	if err := sc.Scan(&b.ID, &b.Env, &b.VendorID, &b.VendorName, &b.Title, &b.Reference, &b.CategoryID, &b.Category, &b.IssueDate, &b.DueDate, &amt, &b.Currency, &b.Notes, &st, &b.CreatedAt, &paid); err != nil {
		return nil, err
	}
	b.Amount, b.Paid = Amount(amt), Amount(paid)
	switch {
	case st == "cancelled":
		b.Status = "cancelled"
	case paid >= amt:
		b.Status = "paid"
	case b.DueDate < s.Today():
		b.Status = "overdue"
	case paid > 0:
		b.Status = "partial"
	default:
		b.Status = "open"
	}
	if st != "cancelled" && amt > paid {
		b.Outstanding = Amount(amt - paid)
	}
	return &b, nil
}

// Bills lists bills (status filter: open = unpaid, or a specific status).
func (s *Service) Bills(env, status, q string) ([]Bill, error) {
	sqlq := `SELECT ` + billCols + ` FROM fin_bills b LEFT JOIN fin_categories c ON c.id=b.category_id WHERE b.deleted_at IS NULL`
	args := []any{}
	if env != "" && env != All {
		sqlq += ` AND b.env=?`
		args = append(args, env)
	}
	if q = strings.TrimSpace(q); q != "" {
		l := "%" + q + "%"
		sqlq += ` AND (b.title LIKE ? OR b.vendor_name LIKE ? OR b.reference LIKE ?)`
		args = append(args, l, l, l)
	}
	sqlq += ` ORDER BY b.due_date, b.id LIMIT 3000`
	rows, err := s.DB.Query(sqlq, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bill{}
	for rows.Next() {
		b, err := s.scanBill(rows)
		if err != nil {
			return nil, err
		}
		if status == "" || b.Status == status || (status == "unpaid" && (b.Status == "open" || b.Status == "partial" || b.Status == "overdue")) {
			out = append(out, *b)
		}
	}
	return out, nil
}

// Bill loads one bill with its payments.
func (s *Service) Bill(id int64) (*Bill, error) {
	b, err := s.scanBill(s.DB.QueryRow(`SELECT `+billCols+` FROM fin_bills b LEFT JOIN fin_categories c ON c.id=b.category_id WHERE b.id=? AND b.deleted_at IS NULL`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, userErr("bill not found")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(txSelect+` WHERE t.bill_id=? AND t.deleted_at IS NULL ORDER BY t.date`, id)
	if err == nil {
		for rows.Next() {
			if t, err := scanTx(rows); err == nil {
				b.Payments = append(b.Payments, *t)
			}
		}
		rows.Close()
	}
	return b, nil
}

// SaveBill creates or updates a bill.
func (s *Service) SaveBill(b Bill) (*Bill, error) {
	b.Title = clean(b.Title, 200)
	b.Reference = clean(b.Reference, 80)
	b.Notes = clean(b.Notes, 2000)
	b.VendorName = clean(b.VendorName, 160)
	if !ValidEnv(b.Env) {
		return nil, userErr("choose Personal or Business")
	}
	if b.Title == "" {
		return nil, userErr("describe the bill")
	}
	if b.Amount <= 0 {
		return nil, userErr("enter an amount greater than zero")
	}
	if !ValidCurrency(b.Currency) {
		return nil, userErr("choose a currency")
	}
	if b.IssueDate == "" {
		b.IssueDate = s.Today()
	}
	if b.DueDate == "" {
		b.DueDate = b.IssueDate
	}
	if _, err := ParseDate(b.IssueDate); err != nil {
		return nil, err
	}
	if _, err := ParseDate(b.DueDate); err != nil {
		return nil, err
	}
	if err := s.categoryOK(b.CategoryID, b.Env, "expense"); err != nil {
		return nil, err
	}
	if b.VendorID > 0 {
		c, err := s.Contact(b.VendorID)
		if err != nil {
			return nil, err
		}
		b.VendorName = c.Name
	}
	now := store.Now()
	if b.ID == 0 {
		fx := s.CurrentFX()
		res, err := s.DB.Exec(`INSERT INTO fin_bills(env,vendor_id,vendor_name,title,reference,category_id,issue_date,due_date,amount_minor,currency,fx_usd_bdt,fx_usd_aud,notes,status,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,'open',?,?)`, b.Env, nullID(b.VendorID), b.VendorName, b.Title, b.Reference, nullID(b.CategoryID), b.IssueDate, b.DueDate,
			int64(b.Amount), b.Currency, fx.USDBDT, fx.USDAUD, b.Notes, now, now)
		if err != nil {
			return nil, err
		}
		b.ID, _ = res.LastInsertId()
		s.audit(nil, "create", "bill", b.ID, fmt.Sprintf("Bill recorded: %s %s due %s", b.Title, FormatMoney(int64(b.Amount), b.Currency), b.DueDate), nil, b)
		return s.Bill(b.ID)
	}
	old, err := s.Bill(b.ID)
	if err != nil {
		return nil, err
	}
	if old.Status == "cancelled" {
		return nil, userErr("this bill is cancelled")
	}
	if b.Amount < old.Paid {
		return nil, userErr("the amount can't be less than what has already been paid (%s)", FormatMoney(int64(old.Paid), old.Currency))
	}
	if b.Currency != old.Currency && old.Paid > 0 {
		return nil, userErr("the currency can't change after payments have been recorded")
	}
	if _, err := s.DB.Exec(`UPDATE fin_bills SET env=?,vendor_id=?,vendor_name=?,title=?,reference=?,category_id=?,issue_date=?,due_date=?,amount_minor=?,currency=?,notes=?,updated_at=? WHERE id=?`,
		b.Env, nullID(b.VendorID), b.VendorName, b.Title, b.Reference, nullID(b.CategoryID), b.IssueDate, b.DueDate, int64(b.Amount), b.Currency, b.Notes, now, b.ID); err != nil {
		return nil, err
	}
	s.audit(nil, "update", "bill", b.ID, "Bill edited: "+b.Title, old, b)
	return s.Bill(b.ID)
}

// CancelBill cancels an unpaid bill; DeleteBill removes one (only without payments).
func (s *Service) CancelBill(id int64) error {
	b, err := s.Bill(id)
	if err != nil {
		return err
	}
	if b.Paid > 0 {
		return userErr("this bill has payments; it can't be cancelled")
	}
	_, err = s.DB.Exec(`UPDATE fin_bills SET status='cancelled', updated_at=? WHERE id=?`, store.Now(), id)
	s.audit(nil, "update", "bill", id, "Bill cancelled: "+b.Title, nil, nil)
	return err
}

// DeleteBill moves a bill without payments out of the lists.
func (s *Service) DeleteBill(id int64) error {
	b, err := s.Bill(id)
	if err != nil {
		return err
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM fin_transactions WHERE bill_id=? AND deleted_at IS NULL`, id).Scan(&n)
	if n > 0 {
		return userErr("this bill has payments. Move them to Trash first")
	}
	_, err = s.DB.Exec(`UPDATE fin_bills SET deleted_at=? WHERE id=?`, store.Now(), id)
	s.audit(nil, "delete", "bill", id, "Bill deleted: "+b.Title, b, nil)
	return err
}

// PayBill records an expense against a bill.
func (s *Service) PayBill(id int64, p PaymentInput) (*Transaction, error) {
	b, err := s.Bill(id)
	if err != nil {
		return nil, err
	}
	if b.Status == "cancelled" {
		return nil, userErr("this bill is cancelled")
	}
	return s.SaveTransaction(TxInput{Env: b.Env, Kind: "expense", Title: "Paid: " + b.Title, Date: p.Date, AccountID: p.AccountID, Amount: p.Amount,
		Currency: b.Currency, AccountAmount: p.AccountAmount, CategoryID: b.CategoryID, ContactID: b.VendorID, BillID: id,
		PaymentMethod: p.Method, Description: p.Note, FX: p.FX, ClientRef: p.ClientRef, Force: true})
}

func (s *Service) checkBillPayment(tx *sql.Tx, billID, excludeTx int64, env, currency string, amount int64) error {
	var st, cur, benv, title string
	var amt, paid int64
	err := tx.QueryRow(`SELECT status,currency,env,title,amount_minor,COALESCE((SELECT SUM(amount_minor) FROM fin_transactions WHERE bill_id=fin_bills.id AND deleted_at IS NULL AND id<>?),0) FROM fin_bills WHERE id=? AND deleted_at IS NULL`,
		excludeTx, billID).Scan(&st, &cur, &benv, &title, &amt, &paid)
	if err != nil {
		return userErr("bill not found")
	}
	if st == "cancelled" {
		return userErr("bill %q is cancelled", title)
	}
	if benv != env {
		return userErr("bill %q belongs to %s finance", title, benv)
	}
	if currency != cur {
		return userErr("payments for this bill must be entered in %s", cur)
	}
	if paid+amount > amt {
		return userErr("this payment (%s) is more than the %s still owed", FormatMoney(amount, cur), FormatMoney(amt-paid, cur))
	}
	return nil
}

func (s *Service) payables(env string) map[string]int64 {
	out := map[string]int64{}
	list, _ := s.Bills(env, "unpaid", "")
	for _, b := range list {
		out[b.Currency] += int64(b.Outstanding)
	}
	return out
}

package finance

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"jarvis/internal/store"
)

func newRat(a, b int64) *big.Rat {
	if b == 0 {
		return big.NewRat(0, 1)
	}
	return big.NewRat(a, b)
}

// parseQtyMilli parses a quantity with up to 3 decimals ("2", "1.5", "0.125").
func parseQtyMilli(s string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 1000, nil
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() <= 0 {
		return 0, userErr("quantity %q must be a number greater than zero", s)
	}
	v := MulRound(1000, r)
	if new(big.Rat).Mul(r, big.NewRat(1000, 1)).Cmp(new(big.Rat).SetInt64(v)) != 0 {
		return 0, userErr("quantity %q has more than 3 decimal places", s)
	}
	if v > 1e12 {
		return 0, userErr("quantity is too large")
	}
	return v, nil
}

// parsePercentBP parses a percentage with up to 2 decimals into basis points.
func parsePercentBP(s string) (int64, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return 0, userErr("percentage %q isn't valid", s)
	}
	v := MulRound(100, r)
	if v > 10000 {
		return 0, userErr("percentage can't be more than 100%%")
	}
	return v, nil
}

// FormatBP formats basis points as a percentage string ("15", "7.5").
func FormatBP(bp int64) string {
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}

// FormatQty formats milli-units ("2", "1.5").
func FormatQty(m int64) string {
	s := fmt.Sprintf("%d.%03d", m/1000, m%1000)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}

// LineInput is one invoice line as typed.
type LineInput struct {
	Description string `json:"description"`
	Qty         string `json:"qty"`
	UnitPrice   Amount `json:"unitPrice"`
	Discount    string `json:"discount"` // percent
}

// InvoiceInput creates or edits an invoice.
type InvoiceInput struct {
	ID                  int64       `json:"id"`
	Number              string      `json:"number"`
	CustomerID          int64       `json:"customerId"`
	CustomerName        string      `json:"customerName"`
	CustomerCompany     string      `json:"customerCompany"`
	CustomerAddress     string      `json:"customerAddress"`
	CustomerEmail       string      `json:"customerEmail"`
	CustomerPhone       string      `json:"customerPhone"`
	SaveCustomer        bool        `json:"saveCustomer"`
	IssueDate           string      `json:"issueDate"`
	DueDate             string      `json:"dueDate"`
	Currency            string      `json:"currency"`
	Lines               []LineInput `json:"lines"`
	DiscountType        string      `json:"discountType"` // none | percent | amount
	DiscountValue       string      `json:"discountValue"`
	TaxLabel            string      `json:"taxLabel"`
	TaxRate             string      `json:"taxRate"`
	TaxFixed            string      `json:"taxFixed"`   // fixed part of a card fee, e.g. "0.30"
	TaxMode             string      `json:"taxMode"`    // collect (paid to you) | gateway (kept by the card company)
	TaxGrossUp          bool        `json:"taxGrossUp"` // the percentage is charged on the whole payment
	Notes               string      `json:"notes"`
	Terms               string      `json:"terms"`
	PaymentInstructions string      `json:"paymentInstructions"`
	DepositAccountID    int64       `json:"depositAccountId"`
	IncomeCategoryID    int64       `json:"incomeCategoryId"`
	RevisionReason      string      `json:"revisionReason"`
}

// InvoiceLine is a stored line.
type InvoiceLine struct {
	Description string `json:"description"`
	QtyMilli    int64  `json:"qtyMilli"`
	Qty         string `json:"qty"`
	UnitPrice   Amount `json:"unitPrice"`
	DiscountBP  int64  `json:"discountBp"`
	Discount    string `json:"discount"`
	Total       Amount `json:"total"`
}

// Totals is the full calculation of an invoice.
type Totals struct {
	Subtotal     Amount `json:"subtotal"`     // sum of quantity × price
	LineDiscount Amount `json:"lineDiscount"` // sum of per-line discounts
	Discount     Amount `json:"discount"`     // invoice-level discount
	Taxable      Amount `json:"taxable"`
	Tax          Amount `json:"tax"`
	Total        Amount `json:"total"`
	Receivable   Amount `json:"receivable"` // what should reach you: the total minus a fee kept by the gateway
}

// Invoice is a full invoice with payments.
type Invoice struct {
	ID                  int64         `json:"id"`
	Number              string        `json:"number"`
	StoredStatus        string        `json:"storedStatus"`
	Status              string        `json:"status"` // draft | sent | partial | paid | overdue | cancelled
	CustomerID          int64         `json:"customerId"`
	CustomerName        string        `json:"customerName"`
	CustomerCompany     string        `json:"customerCompany"`
	CustomerAddress     string        `json:"customerAddress"`
	CustomerEmail       string        `json:"customerEmail"`
	CustomerPhone       string        `json:"customerPhone"`
	BusinessName        string        `json:"businessName"`
	BusinessDetails     string        `json:"businessDetails"`
	IssueDate           string        `json:"issueDate"`
	DueDate             string        `json:"dueDate"`
	Currency            string        `json:"currency"`
	DiscountType        string        `json:"discountType"`
	DiscountValue       string        `json:"discountValue"`
	TaxLabel            string        `json:"taxLabel"`
	TaxRate             string        `json:"taxRate"`
	TaxFixed            string        `json:"taxFixed"`
	TaxMode             string        `json:"taxMode"`
	TaxGrossUp          bool          `json:"taxGrossUp"`
	TaxDescription      string        `json:"taxDescription"`
	Notes               string        `json:"notes"`
	Terms               string        `json:"terms"`
	PaymentInstructions string        `json:"paymentInstructions"`
	Totals              Totals        `json:"totals"`
	Paid                Amount        `json:"paid"`
	Outstanding         Amount        `json:"outstanding"`
	ClientPaid          Amount        `json:"clientPaid"`    // the same payments as the client sees them (fee included)
	ClientBalance       Amount        `json:"clientBalance"` // what the client still has to pay (fee included)
	DaysOverdue         int           `json:"daysOverdue"`
	DepositAccountID    int64         `json:"depositAccountId"`
	IncomeCategoryID    int64         `json:"incomeCategoryId"`
	FX                  FX            `json:"fx"`
	Revision            int           `json:"revision"`
	SentAt              string        `json:"sentAt"`
	CancelledAt         string        `json:"cancelledAt"`
	CancelReason        string        `json:"cancelReason"`
	CreatedAt           string        `json:"createdAt"`
	UpdatedAt           string        `json:"updatedAt"`
	Lines               []InvoiceLine `json:"lines,omitempty"`
	Payments            []Transaction `json:"payments,omitempty"`
	Revisions           []Revision    `json:"revisions,omitempty"`
}

// Revision is a saved copy of an issued invoice before it was changed.
type Revision struct {
	Revision  int    `json:"revision"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
	Snapshot  string `json:"snapshot"`
}

// Tax modes: who ends up with the tax or fee line of an invoice.
const (
	TaxCollect = "collect" // you receive it (VAT, GST)
	TaxGateway = "gateway" // the card company or gateway keeps it (Payoneer, Stripe, PayPal)
)

// Tax is an invoice's tax or card fee: a percentage plus an optional fixed part.
type Tax struct {
	BP      int64
	Fixed   int64
	Mode    string
	GrossUp bool // charge the percentage on the whole payment, fee included
}

// Amount returns the tax or fee on a taxable amount.
func (t Tax) Amount(taxable int64) int64 {
	if taxable <= 0 {
		return 0
	}
	if t.GrossUp && t.BP > 0 {
		return MulRound(taxable+t.Fixed, newRat(10000, 10000-t.BP)) - taxable
	}
	return MulRound(taxable, newRat(t.BP, 10000)) + t.Fixed
}

func taxDescription(label string, bp, fixed int64, cur string) string {
	if label == "" {
		label = "Tax"
	}
	var parts []string
	if bp > 0 {
		parts = append(parts, FormatBP(bp)+"%")
	}
	if fixed > 0 {
		parts = append(parts, FormatMoney(fixed, cur))
	}
	if len(parts) == 0 {
		return label
	}
	return label + " (" + strings.Join(parts, " + ") + ")"
}

// CalcTotals computes line totals and invoice totals with integer maths.
func CalcTotals(lines []InvoiceLine, discountType string, discountValue int64, tax Tax) ([]InvoiceLine, Totals) {
	var t Totals
	out := make([]InvoiceLine, len(lines))
	for i, l := range lines {
		gross := MulRound(l.QtyMilli, newRat(int64(l.UnitPrice), 1000))
		disc := MulRound(gross, newRat(l.DiscountBP, 10000))
		l.Total = Amount(gross - disc)
		t.Subtotal += Amount(gross)
		t.LineDiscount += Amount(disc)
		out[i] = l
	}
	after := int64(t.Subtotal - t.LineDiscount)
	switch discountType {
	case "percent":
		t.Discount = Amount(MulRound(after, newRat(discountValue, 10000)))
	case "amount":
		d := discountValue
		if d > after {
			d = after
		}
		t.Discount = Amount(d)
	}
	t.Taxable = Amount(after) - t.Discount
	t.Tax = Amount(tax.Amount(int64(t.Taxable)))
	t.Total = t.Taxable + t.Tax
	t.Receivable = t.Total
	if tax.Mode == TaxGateway {
		t.Receivable = t.Taxable
	}
	return out, t
}

type invoiceCalc struct {
	lines    []InvoiceLine
	totals   Totals
	discType string
	discVal  int64
	tax      Tax
}

func (s *Service) calcInput(in *InvoiceInput) (*invoiceCalc, error) {
	c := &invoiceCalc{discType: in.DiscountType}
	if len(in.Lines) == 0 {
		return nil, userErr("add at least one line")
	}
	if len(in.Lines) > 500 {
		return nil, userErr("too many lines")
	}
	for i, l := range in.Lines {
		desc := clean(l.Description, 1000)
		if desc == "" && l.UnitPrice == 0 {
			continue // ignore empty rows
		}
		if desc == "" {
			return nil, userErr("line %d needs a description", i+1)
		}
		q, err := parseQtyMilli(l.Qty)
		if err != nil {
			return nil, userErr("line %d: %v", i+1, err)
		}
		if l.UnitPrice < 0 {
			return nil, userErr("line %d: the unit price can't be negative", i+1)
		}
		d, err := parsePercentBP(l.Discount)
		if err != nil {
			return nil, userErr("line %d: %v", i+1, err)
		}
		c.lines = append(c.lines, InvoiceLine{Description: desc, QtyMilli: q, UnitPrice: l.UnitPrice, DiscountBP: d})
	}
	if len(c.lines) == 0 {
		return nil, userErr("add at least one line with a description")
	}
	switch in.DiscountType {
	case "", "none":
		c.discType = "none"
	case "percent":
		v, err := parsePercentBP(in.DiscountValue)
		if err != nil {
			return nil, err
		}
		c.discVal = v
	case "amount":
		v, err := ParseAmount(in.DiscountValue)
		if err != nil || v < 0 {
			return nil, userErr("discount amount isn't valid")
		}
		c.discVal = v
	default:
		return nil, userErr("unknown discount type")
	}
	bp, err := parsePercentBP(in.TaxRate)
	if err != nil {
		return nil, userErr("tax rate: %v", err)
	}
	c.tax = Tax{BP: bp, Mode: in.TaxMode, GrossUp: in.TaxGrossUp}
	if strings.TrimSpace(in.TaxFixed) != "" {
		if c.tax.Fixed, err = ParseAmount(in.TaxFixed); err != nil {
			return nil, userErr("the fixed fee %q isn't valid", in.TaxFixed)
		}
		if c.tax.Fixed < 0 {
			return nil, userErr("the fixed fee can't be negative")
		}
	}
	switch c.tax.Mode {
	case "":
		c.tax.Mode = TaxCollect
	case TaxCollect, TaxGateway:
	default:
		return nil, userErr("unknown tax mode %q", in.TaxMode)
	}
	if c.tax.GrossUp && bp >= 5000 {
		return nil, userErr("a fee of 50%% or more can't be charged on itself")
	}
	c.lines, c.totals = CalcTotals(c.lines, c.discType, c.discVal, c.tax)
	if c.totals.Total > Amount(maxMinor) {
		return nil, userErr("the invoice total is too large")
	}
	return c, nil
}

// Preview computes totals without saving (for the live editor).
func (s *Service) PreviewTotals(in InvoiceInput) (map[string]any, error) {
	c, err := s.calcInput(&in)
	if err != nil {
		return nil, err
	}
	return map[string]any{"lines": c.lines, "totals": c.totals}, nil
}

// nextInvoiceNumber reserves the next number inside the transaction.
func (s *Service) nextInvoiceNumber(tx *sql.Tx) (string, error) {
	st := s.Settings()
	var v int64
	err := tx.QueryRow(`SELECT value FROM fin_counters WHERE name='invoice'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		v = 0
		if _, err := tx.Exec(`INSERT INTO fin_counters(name,value) VALUES('invoice',0)`); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	for i := 0; i < 100000; i++ {
		v++
		num := fmt.Sprintf("%s%0*d", st.InvoicePrefix, st.InvoicePad, v)
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM fin_invoices WHERE number=? COLLATE NOCASE`, num).Scan(&n)
		if n == 0 {
			if _, err := tx.Exec(`UPDATE fin_counters SET value=? WHERE name='invoice'`, v); err != nil {
				return "", err
			}
			return num, nil
		}
	}
	return "", errors.New("couldn't find a free invoice number")
}

// PeekInvoiceNumber shows the number the next invoice will get.
func (s *Service) PeekInvoiceNumber() string {
	st := s.Settings()
	var v int64
	s.DB.QueryRow(`SELECT value FROM fin_counters WHERE name='invoice'`).Scan(&v)
	for i := 0; i < 1000; i++ {
		v++
		num := fmt.Sprintf("%s%0*d", st.InvoicePrefix, st.InvoicePad, v)
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM fin_invoices WHERE number=? COLLATE NOCASE`, num).Scan(&n)
		if n == 0 {
			return num
		}
	}
	return ""
}

// SetInvoiceCounter sets the next sequence number (e.g. to continue an old series).
func (s *Service) SetInvoiceCounter(next int64) error {
	if next < 1 {
		return userErr("the next number must be 1 or more")
	}
	_, err := s.DB.Exec(`INSERT INTO fin_counters(name,value) VALUES('invoice',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value`, next-1)
	return err
}

func (s *Service) businessDetails() (string, string) {
	st := s.Settings()
	parts := []string{}
	for _, p := range []string{st.BusinessAddress, st.BusinessEmail, st.BusinessPhone, st.BusinessWebsite} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	if st.BusinessTaxID != "" {
		parts = append(parts, "Tax ID: "+st.BusinessTaxID)
	}
	return st.BusinessName, strings.Join(parts, "\n")
}

// SaveInvoice creates a draft or edits an invoice. Drafts change freely.
// Issued invoices keep a revision copy of every change (a reason is required),
// and their total can't drop below what has already been paid.
func (s *Service) SaveInvoice(in InvoiceInput) (*Invoice, error) {
	in.Number = clean(in.Number, 40)
	in.CustomerName = clean(in.CustomerName, 160)
	in.CustomerCompany = clean(in.CustomerCompany, 160)
	in.CustomerAddress = clean(in.CustomerAddress, 600)
	in.CustomerEmail = clean(in.CustomerEmail, 200)
	in.CustomerPhone = clean(in.CustomerPhone, 60)
	in.Notes = clean(in.Notes, 4000)
	in.Terms = clean(in.Terms, 4000)
	in.PaymentInstructions = clean(in.PaymentInstructions, 4000)
	in.TaxLabel = clean(in.TaxLabel, 30)
	if in.CustomerID > 0 && in.CustomerName == "" {
		if c, err := s.Contact(in.CustomerID); err == nil {
			in.CustomerName, in.CustomerCompany, in.CustomerAddress, in.CustomerEmail, in.CustomerPhone = c.Name, c.Company, c.Address, c.Email, c.Phone
		}
	}
	if in.CustomerName == "" {
		return nil, userErr("enter the customer's name")
	}
	if !ValidCurrency(in.Currency) {
		return nil, userErr("choose the invoice currency")
	}
	if in.IssueDate == "" {
		in.IssueDate = s.Today()
	}
	iss, err := ParseDate(in.IssueDate)
	if err != nil {
		return nil, err
	}
	if in.DueDate == "" {
		in.DueDate = iss.AddDate(0, 0, s.Settings().DefaultDueDays).Format(DateFmt)
	}
	due, err := ParseDate(in.DueDate)
	if err != nil {
		return nil, err
	}
	if due.Before(iss) {
		return nil, userErr("the due date can't be before the invoice date")
	}
	if in.CustomerEmail != "" && !strings.Contains(in.CustomerEmail, "@") {
		return nil, userErr("the customer's email address doesn't look right")
	}
	if in.DepositAccountID > 0 {
		a, err := loadAcc(s.DB, in.DepositAccountID)
		if err != nil || a.env != Business {
			return nil, userErr("the default deposit account must be a Business account")
		}
	}
	if err := s.categoryOK(in.IncomeCategoryID, Business, "income"); err != nil {
		return nil, err
	}
	calc, err := s.calcInput(&in)
	if err != nil {
		return nil, err
	}
	var old *Invoice
	if in.ID > 0 {
		old, err = s.Invoice(in.ID)
		if err != nil {
			return nil, err
		}
		if old.StoredStatus == "cancelled" {
			return nil, userErr("a cancelled invoice can't be edited. Duplicate it to start a new one")
		}
		if old.StoredStatus == "sent" {
			if strings.TrimSpace(in.RevisionReason) == "" {
				return nil, userErr("this invoice has been issued. Give a reason for the change — the previous version is kept as a revision")
			}
			if calc.totals.Receivable < old.Paid {
				return nil, userErr("the new total (%s) would be less than what has already been paid (%s)", FormatMoney(int64(calc.totals.Receivable), in.Currency), FormatMoney(int64(old.Paid), old.Currency))
			}
			if in.Currency != old.Currency && old.Paid > 0 {
				return nil, userErr("the currency can't change after payments have been recorded")
			}
		}
	}
	if in.SaveCustomer && in.CustomerID == 0 {
		c, err := s.SaveContact(Contact{Env: Business, Kind: "customer", Name: in.CustomerName, Company: in.CustomerCompany, Address: in.CustomerAddress,
			Email: in.CustomerEmail, Phone: in.CustomerPhone, Currency: in.Currency})
		if err != nil {
			return nil, err
		}
		in.CustomerID = c.ID
	}
	var id int64
	err = s.DB.Tx(func(tx *sql.Tx) error {
		now := store.Now()
		bname, bdet := s.businessDetails()
		number := in.Number
		if in.ID == 0 {
			if number == "" {
				if number, err = s.nextInvoiceNumber(tx); err != nil {
					return err
				}
			} else {
				var n int
				tx.QueryRow(`SELECT COUNT(*) FROM fin_invoices WHERE number=? COLLATE NOCASE`, number).Scan(&n)
				if n > 0 {
					return userErr("invoice number %s is already used", number)
				}
			}
			res, err := tx.Exec(`INSERT INTO fin_invoices(number,status,customer_id,customer_name,customer_company,customer_address,customer_email,customer_phone,
				business_name,business_details,issue_date,due_date,currency,discount_type,discount_value,tax_label,tax_rate_bp,notes,terms,payment_instructions,
				subtotal_minor,line_discount_minor,discount_minor,tax_minor,total_minor,tax_fixed_minor,tax_mode,tax_grossup,deposit_account_id,income_category_id,created_at,updated_at)
				VALUES(?,'draft',?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				number, nullID(in.CustomerID), in.CustomerName, in.CustomerCompany, in.CustomerAddress, in.CustomerEmail, in.CustomerPhone,
				bname, bdet, in.IssueDate, in.DueDate, in.Currency, calc.discType, calc.discVal, in.TaxLabel, calc.tax.BP, in.Notes, in.Terms, in.PaymentInstructions,
				int64(calc.totals.Subtotal), int64(calc.totals.LineDiscount), int64(calc.totals.Discount), int64(calc.totals.Tax), int64(calc.totals.Total),
				calc.tax.Fixed, calc.tax.Mode, store.BoolInt(calc.tax.GrossUp),
				nullID(in.DepositAccountID), nullID(in.IncomeCategoryID), now, now)
			if err != nil {
				return uniqueErr(err, "invoice number "+number+" is already used")
			}
			id, _ = res.LastInsertId()
			s.audit(tx, "create", "invoice", id, "Invoice "+number+" created (draft) for "+in.CustomerName+": "+FormatMoney(int64(calc.totals.Total), in.Currency), nil, nil)
		} else {
			id = in.ID
			if number == "" {
				number = old.Number
			}
			if !strings.EqualFold(number, old.Number) {
				if old.StoredStatus != "draft" {
					return userErr("an issued invoice keeps its number")
				}
				var n int
				tx.QueryRow(`SELECT COUNT(*) FROM fin_invoices WHERE number=? COLLATE NOCASE AND id<>?`, number, id).Scan(&n)
				if n > 0 {
					return userErr("invoice number %s is already used", number)
				}
			}
			rev := old.Revision
			if old.StoredStatus == "sent" {
				snap, _ := json.Marshal(old)
				rev++
				if _, err := tx.Exec(`INSERT INTO fin_invoice_revisions(invoice_id,revision,reason,snapshot,created_at) VALUES(?,?,?,?,?)`, id, old.Revision, clean(in.RevisionReason, 500), string(snap), now); err != nil {
					return err
				}
			}
			if old.StoredStatus == "draft" {
				// drafts pick up the current business details
				old.BusinessName, old.BusinessDetails = bname, bdet
			}
			if _, err := tx.Exec(`UPDATE fin_invoices SET number=?,customer_id=?,customer_name=?,customer_company=?,customer_address=?,customer_email=?,customer_phone=?,
				business_name=?,business_details=?,issue_date=?,due_date=?,currency=?,discount_type=?,discount_value=?,tax_label=?,tax_rate_bp=?,notes=?,terms=?,payment_instructions=?,
				subtotal_minor=?,line_discount_minor=?,discount_minor=?,tax_minor=?,total_minor=?,tax_fixed_minor=?,tax_mode=?,tax_grossup=?,deposit_account_id=?,income_category_id=?,revision=?,updated_at=? WHERE id=?`,
				number, nullID(in.CustomerID), in.CustomerName, in.CustomerCompany, in.CustomerAddress, in.CustomerEmail, in.CustomerPhone,
				old.BusinessName, old.BusinessDetails, in.IssueDate, in.DueDate, in.Currency, calc.discType, calc.discVal, in.TaxLabel, calc.tax.BP, in.Notes, in.Terms, in.PaymentInstructions,
				int64(calc.totals.Subtotal), int64(calc.totals.LineDiscount), int64(calc.totals.Discount), int64(calc.totals.Tax), int64(calc.totals.Total),
				calc.tax.Fixed, calc.tax.Mode, store.BoolInt(calc.tax.GrossUp),
				nullID(in.DepositAccountID), nullID(in.IncomeCategoryID), rev, now, id); err != nil {
				return uniqueErr(err, "invoice number "+number+" is already used")
			}
			summary := "Invoice " + number + " edited (draft)"
			if old.StoredStatus == "sent" {
				summary = fmt.Sprintf("Invoice %s revised (revision %d → %d): %s. Total %s → %s", number, old.Revision, rev, clean(in.RevisionReason, 200),
					FormatMoney(int64(old.Totals.Total), old.Currency), FormatMoney(int64(calc.totals.Total), in.Currency))
			}
			s.audit(tx, "update", "invoice", id, summary, nil, nil)
			if _, err := tx.Exec(`DELETE FROM fin_invoice_lines WHERE invoice_id=?`, id); err != nil {
				return err
			}
		}
		for i, l := range calc.lines {
			if _, err := tx.Exec(`INSERT INTO fin_invoice_lines(invoice_id,seq,description,qty_milli,unit_minor,discount_bp,total_minor) VALUES(?,?,?,?,?,?,?)`,
				id, i, l.Description, l.QtyMilli, int64(l.UnitPrice), l.DiscountBP, int64(l.Total)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Invoice(id)
}

// statusExpr derives the display status. today is bound as a parameter.
const invoicePaidExpr = `COALESCE((SELECT SUM(t.amount_minor) FROM fin_transactions t WHERE t.invoice_id=i.id AND t.deleted_at IS NULL),0)`

// invoiceDueExpr is what has to reach you: a fee kept by the gateway doesn't.
const invoiceDueExpr = `(i.total_minor - CASE WHEN i.tax_mode='gateway' THEN i.tax_minor ELSE 0 END)`
const invoiceStatusExpr = `CASE WHEN i.status='cancelled' THEN 'cancelled' WHEN i.status='draft' THEN 'draft'
	WHEN ` + invoicePaidExpr + ` >= ` + invoiceDueExpr + ` THEN 'paid' WHEN i.due_date < ? THEN 'overdue'
	WHEN ` + invoicePaidExpr + ` > 0 THEN 'partial' ELSE 'sent' END`

const invoiceCols = `i.id,i.number,i.status,COALESCE(i.customer_id,0),i.customer_name,i.customer_company,i.customer_address,i.customer_email,i.customer_phone,
	i.business_name,i.business_details,i.issue_date,i.due_date,i.currency,i.discount_type,i.discount_value,i.tax_label,i.tax_rate_bp,i.notes,i.terms,i.payment_instructions,
	i.subtotal_minor,i.line_discount_minor,i.discount_minor,i.tax_minor,i.total_minor,i.tax_fixed_minor,i.tax_mode,i.tax_grossup,COALESCE(i.deposit_account_id,0),COALESCE(i.income_category_id,0),
	i.fx_usd_bdt,i.fx_usd_aud,i.fx_source,i.revision,COALESCE(i.sent_at,''),COALESCE(i.cancelled_at,''),i.cancel_reason,i.created_at,i.updated_at,` + invoicePaidExpr + `,` + invoiceStatusExpr

func (s *Service) scanInvoice(sc interface{ Scan(...any) error }) (*Invoice, error) {
	var v Invoice
	var dval, taxbp, sub, ld, disc, tax, tot, fixed, gross, paid int64
	if err := sc.Scan(&v.ID, &v.Number, &v.StoredStatus, &v.CustomerID, &v.CustomerName, &v.CustomerCompany, &v.CustomerAddress, &v.CustomerEmail, &v.CustomerPhone,
		&v.BusinessName, &v.BusinessDetails, &v.IssueDate, &v.DueDate, &v.Currency, &v.DiscountType, &dval, &v.TaxLabel, &taxbp, &v.Notes, &v.Terms, &v.PaymentInstructions,
		&sub, &ld, &disc, &tax, &tot, &fixed, &v.TaxMode, &gross, &v.DepositAccountID, &v.IncomeCategoryID, &v.FX.USDBDT, &v.FX.USDAUD, &v.FX.Source, &v.Revision, &v.SentAt, &v.CancelledAt, &v.CancelReason,
		&v.CreatedAt, &v.UpdatedAt, &paid, &v.Status); err != nil {
		return nil, err
	}
	switch v.DiscountType {
	case "percent":
		v.DiscountValue = FormatBP(dval)
	case "amount":
		v.DiscountValue = FormatPlain(dval)
	}
	v.TaxRate = FormatBP(taxbp)
	v.Totals = Totals{Subtotal: Amount(sub), LineDiscount: Amount(ld), Discount: Amount(disc), Taxable: Amount(sub - ld - disc), Tax: Amount(tax), Total: Amount(tot), Receivable: Amount(tot)}
	v.TaxFixed, v.TaxGrossUp = FormatPlain(fixed), gross == 1
	v.TaxDescription = taxDescription(v.TaxLabel, taxbp, fixed, v.Currency)
	if v.TaxMode == TaxGateway {
		v.Totals.Receivable -= Amount(tax)
	}
	recv := int64(v.Totals.Receivable)
	v.Paid = Amount(paid)
	if v.StoredStatus != "cancelled" && v.StoredStatus != "draft" {
		v.Outstanding = Amount(max(recv-paid, 0))
		// The client pays the fee on top, so show them their own figures.
		switch {
		case paid >= recv:
			v.ClientPaid = Amount(tot + paid - recv)
		case recv > 0:
			v.ClientPaid = Amount(MulRound(paid, newRat(tot, recv)))
		}
		v.ClientBalance = Amount(max(tot-int64(v.ClientPaid), 0))
	}
	if v.Status == "overdue" {
		if d, err := ParseDate(v.DueDate); err == nil {
			v.DaysOverdue = int(s.Now().Sub(d).Hours() / 24)
		}
	}
	return &v, nil
}

// Invoice loads an invoice with lines, payments and revisions.
func (s *Service) Invoice(id int64) (*Invoice, error) {
	v, err := s.scanInvoice(s.DB.QueryRow(`SELECT `+invoiceCols+` FROM fin_invoices i WHERE i.id=?`, s.Today(), id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, userErr("invoice not found")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(`SELECT description,qty_milli,unit_minor,discount_bp,total_minor FROM fin_invoice_lines WHERE invoice_id=? ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l InvoiceLine
		var u, t int64
		rows.Scan(&l.Description, &l.QtyMilli, &u, &l.DiscountBP, &t)
		l.UnitPrice, l.Total, l.Qty, l.Discount = Amount(u), Amount(t), FormatQty(l.QtyMilli), FormatBP(l.DiscountBP)
		v.Lines = append(v.Lines, l)
	}
	rows.Close()
	pay, err := s.ListTransactions(TxFilter{InvoiceID: id, Sort: "date", Limit: 500})
	if err == nil {
		v.Payments = pay.Rows
	}
	rrows, err := s.DB.Query(`SELECT revision,reason,created_at,snapshot FROM fin_invoice_revisions WHERE invoice_id=? ORDER BY revision DESC`, id)
	if err == nil {
		for rrows.Next() {
			var r Revision
			rrows.Scan(&r.Revision, &r.Reason, &r.CreatedAt, &r.Snapshot)
			v.Revisions = append(v.Revisions, r)
		}
		rrows.Close()
	}
	return v, nil
}

// InvoiceFilter selects invoices.
type InvoiceFilter struct {
	Status     string // draft|sent|partial|paid|overdue|cancelled|open (sent+partial+overdue)
	CustomerID int64
	Currency   string
	From, To   string
	Query      string
	Limit      int
}

// Invoices lists invoices (without lines).
func (s *Service) Invoices(f InvoiceFilter) ([]Invoice, error) {
	q := `SELECT * FROM (SELECT ` + invoiceCols + ` AS st FROM fin_invoices i WHERE 1=1`
	args := []any{s.Today()}
	if f.CustomerID > 0 {
		q += ` AND i.customer_id=?`
		args = append(args, f.CustomerID)
	}
	if f.Currency != "" {
		q += ` AND i.currency=?`
		args = append(args, f.Currency)
	}
	if f.From != "" {
		q += ` AND i.issue_date>=?`
		args = append(args, f.From)
	}
	if f.To != "" {
		q += ` AND i.issue_date<=?`
		args = append(args, f.To)
	}
	if qq := strings.TrimSpace(f.Query); qq != "" {
		l := "%" + qq + "%"
		q += ` AND (i.number LIKE ? OR i.customer_name LIKE ? OR i.customer_company LIKE ? OR i.customer_email LIKE ? OR i.notes LIKE ?
			OR EXISTS (SELECT 1 FROM fin_invoice_lines l WHERE l.invoice_id=i.id AND l.description LIKE ?)`
		args = append(args, l, l, l, l, l, l)
		if v, err := ParseAmount(qq); err == nil && v > 0 {
			q += ` OR i.total_minor=?`
			args = append(args, v)
		}
		q += `)`
	}
	q += `)`
	switch f.Status {
	case "":
	case "open":
		q += ` WHERE st IN ('sent','partial','overdue')`
	default:
		q += ` WHERE st=?`
		args = append(args, f.Status)
	}
	if f.Limit <= 0 || f.Limit > 5000 {
		f.Limit = 1000
	}
	q += ` ORDER BY issue_date DESC, id DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invoice{}
	for rows.Next() {
		v, err := s.scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

// OpenInvoices lists issued, unpaid invoices of a customer.
func (s *Service) OpenInvoices(customerID int64) ([]Invoice, error) {
	return s.Invoices(InvoiceFilter{Status: "open", CustomerID: customerID})
}

// MarkSent issues a draft: it freezes the exchange rates of the issue moment
// (used only to show realised exchange differences) and the business details.
func (s *Service) MarkSent(id int64) (*Invoice, error) {
	v, err := s.Invoice(id)
	if err != nil {
		return nil, err
	}
	if v.StoredStatus != "draft" {
		return v, nil
	}
	if v.Totals.Total <= 0 {
		return nil, userErr("the invoice total must be greater than zero before it is issued")
	}
	fx := s.CurrentFX()
	bname, bdet := s.businessDetails()
	if _, err := s.DB.Exec(`UPDATE fin_invoices SET status='sent', sent_at=?, fx_usd_bdt=?, fx_usd_aud=?, fx_source=?, business_name=?, business_details=?, updated_at=? WHERE id=? AND status='draft'`,
		store.Now(), fx.USDBDT, fx.USDAUD, fx.Source, bname, bdet, store.Now(), id); err != nil {
		return nil, err
	}
	s.audit(nil, "update", "invoice", id, "Invoice "+v.Number+" issued (marked as sent)", nil, nil)
	return s.Invoice(id)
}

// CancelInvoice voids an issued or draft invoice that has no payments.
func (s *Service) CancelInvoice(id int64, reason string) (*Invoice, error) {
	v, err := s.Invoice(id)
	if err != nil {
		return nil, err
	}
	if v.StoredStatus == "cancelled" {
		return v, nil
	}
	if v.Paid > 0 {
		return nil, userErr("this invoice has payments. Remove (or move to Trash) its payments first, or issue a revision instead")
	}
	if strings.TrimSpace(reason) == "" {
		return nil, userErr("give a reason for cancelling")
	}
	if _, err := s.DB.Exec(`UPDATE fin_invoices SET status='cancelled', cancelled_at=?, cancel_reason=?, updated_at=? WHERE id=?`, store.Now(), clean(reason, 500), store.Now(), id); err != nil {
		return nil, err
	}
	s.audit(nil, "update", "invoice", id, "Invoice "+v.Number+" cancelled: "+clean(reason, 200), nil, nil)
	return s.Invoice(id)
}

// DeleteInvoice removes an invoice in any state. Its payments either stay in
// the ledger as ordinary income or go to Trash (deletePayments). The number is
// not reused and the audit history keeps a full copy.
func (s *Service) DeleteInvoice(id int64, deletePayments bool) error {
	v, err := s.Invoice(id)
	if err != nil {
		return err
	}
	return s.DB.Tx(func(tx *sql.Tx) error {
		now := store.Now()
		n := len(v.Payments)
		if deletePayments {
			if _, err := tx.Exec(`UPDATE fin_transactions SET deleted_at=?, client_ref=NULL, updated_at=? WHERE invoice_id=? AND deleted_at IS NULL`, now, now, id); err != nil {
				return err
			}
		}
		// unlink every entry (including those already in Trash), or the
		// foreign key would block the delete
		if _, err := tx.Exec(`UPDATE fin_transactions SET invoice_id=NULL, updated_at=? WHERE invoice_id=?`, now, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE fin_attachments SET deleted_at=? WHERE owner_type='invoice' AND owner_id=? AND deleted_at IS NULL`, now, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM fin_invoices WHERE id=?`, id); err != nil {
			return err
		}
		sum := fmt.Sprintf("Invoice %s (%s, %s) deleted", v.Number, v.Status, FormatMoney(int64(v.Totals.Total), v.Currency))
		if n > 0 {
			sum += fmt.Sprintf("; its %d payment(s) %s", n, map[bool]string{true: "moved to Trash", false: "kept as ordinary income"}[deletePayments])
		}
		s.audit(tx, "delete", "invoice", id, sum, v, nil)
		return nil
	})
}

// DuplicateInvoice copies an invoice into a new draft dated today.
func (s *Service) DuplicateInvoice(id int64) (*Invoice, error) {
	v, err := s.Invoice(id)
	if err != nil {
		return nil, err
	}
	in := InvoiceInput{CustomerID: v.CustomerID, CustomerName: v.CustomerName, CustomerCompany: v.CustomerCompany, CustomerAddress: v.CustomerAddress,
		CustomerEmail: v.CustomerEmail, CustomerPhone: v.CustomerPhone, Currency: v.Currency, DiscountType: v.DiscountType, DiscountValue: v.DiscountValue,
		TaxLabel: v.TaxLabel, TaxRate: v.TaxRate, TaxFixed: v.TaxFixed, TaxMode: v.TaxMode, TaxGrossUp: v.TaxGrossUp, Notes: v.Notes, Terms: v.Terms, PaymentInstructions: v.PaymentInstructions,
		DepositAccountID: v.DepositAccountID, IncomeCategoryID: v.IncomeCategoryID}
	iss, _ := ParseDate(v.IssueDate)
	due, _ := ParseDate(v.DueDate)
	today := s.Now()
	in.IssueDate = today.Format(DateFmt)
	in.DueDate = today.AddDate(0, 0, int(due.Sub(iss).Hours()/24)).Format(DateFmt)
	for _, l := range v.Lines {
		in.Lines = append(in.Lines, LineInput{Description: l.Description, Qty: l.Qty, UnitPrice: l.UnitPrice, Discount: l.Discount})
	}
	return s.SaveInvoice(in)
}

// PaymentInput records money received for an invoice or paid for a bill.
type PaymentInput struct {
	Date          string `json:"date"`
	Amount        Amount `json:"amount"` // in the invoice/bill currency
	AccountID     int64  `json:"accountId"`
	AccountAmount Amount `json:"accountAmount"` // what reached the account, if its currency differs
	Method        string `json:"method"`
	Note          string `json:"note"`
	ClientRef     string `json:"clientRef"`
	FX            *FX    `json:"fx"`
}

// RecordInvoicePayment records a (partial) payment as one income transaction
// linked to the invoice. Repeated submissions with the same clientRef return
// the first payment; payments can never exceed the outstanding balance.
func (s *Service) RecordInvoicePayment(id int64, p PaymentInput) (*Transaction, error) {
	v, err := s.Invoice(id)
	if err != nil {
		return nil, err
	}
	switch v.StoredStatus {
	case "draft":
		return nil, userErr("mark the invoice as sent before recording a payment")
	case "cancelled":
		return nil, userErr("this invoice is cancelled")
	}
	if p.AccountID == 0 {
		p.AccountID = v.DepositAccountID
	}
	cat := v.IncomeCategoryID
	if cat == 0 {
		cat = s.categoryByName(Business, "income", "Service Income")
	}
	return s.SaveTransaction(TxInput{Env: Business, Kind: "income", Title: "Payment for " + v.Number + " — " + v.CustomerName, Date: p.Date,
		AccountID: p.AccountID, Amount: p.Amount, Currency: v.Currency, AccountAmount: p.AccountAmount, CategoryID: cat, ContactID: v.CustomerID,
		InvoiceID: id, PaymentMethod: p.Method, Description: p.Note, FX: p.FX, ClientRef: p.ClientRef, Force: true})
}

// checkInvoicePayment validates a payment inside the write transaction so two
// simultaneous submissions can't both pass.
func (s *Service) checkInvoicePayment(tx *sql.Tx, invoiceID, excludeTx int64, currency string, amount int64) error {
	var status, cur, number string
	var total, paid int64
	err := tx.QueryRow(`SELECT status,currency,number,total_minor - CASE WHEN tax_mode='gateway' THEN tax_minor ELSE 0 END,COALESCE((SELECT SUM(amount_minor) FROM fin_transactions WHERE invoice_id=fin_invoices.id AND deleted_at IS NULL AND id<>?),0) FROM fin_invoices WHERE id=?`,
		excludeTx, invoiceID).Scan(&status, &cur, &number, &total, &paid)
	if err != nil {
		return userErr("invoice not found")
	}
	if status == "draft" {
		return userErr("mark invoice %s as sent before recording a payment", number)
	}
	if status == "cancelled" {
		return userErr("invoice %s is cancelled", number)
	}
	if currency != cur {
		return userErr("payments for %s must be entered in %s (the invoice currency). If the money arrived in another currency, choose that account and enter the amount received", number, cur)
	}
	if paid+amount > total {
		return userErr("this payment (%s) is more than the %s still outstanding on %s", FormatMoney(amount, cur), FormatMoney(total-paid, cur), number)
	}
	return nil
}

// InvoiceSummary returns open receivables per currency.
func (s *Service) receivables(env string) map[string]int64 {
	out := map[string]int64{}
	if env == Personal {
		return out
	}
	list, _ := s.Invoices(InvoiceFilter{Status: "open", Limit: 5000})
	for _, v := range list {
		out[v.Currency] += int64(v.Outstanding)
	}
	return out
}

func daysBetween(a, b string) int {
	ta, e1 := time.Parse(DateFmt, a)
	tb, e2 := time.Parse(DateFmt, b)
	if e1 != nil || e2 != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

var _ = strconv.Itoa

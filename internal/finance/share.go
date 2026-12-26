package finance

import (
	"database/sql"
	"fmt"
	"sort"

	"jarvis/internal/store"
)

// Personal and Business keep separate books, but real money crosses between
// them: a subscription for work paid with your own card, a client who pays into
// your personal bank, an internet bill that is 60% business. Every entry
// counts in one ledger (its env) and the money moves in one account; when the
// account belongs to the other ledger, one side owes the other. Owed amounts
// are derived from the entries, never stored, so they can't drift.

// Owed is what one ledger owes the other in one currency.
type Owed struct {
	From     string `json:"from"` // who owes: personal | business
	To       string `json:"to"`
	Currency string `json:"currency"`
	Amount   Amount `json:"amount"`
	Entries  int    `json:"entries"`
}

// Between returns the open amounts between Personal and Business, per currency.
func (s *Service) Between() []Owed {
	out := []Owed{}
	// positive = Business owes Personal
	rows, err := s.DB.Query(`SELECT cur, SUM(v), SUM(n) FROM (
		SELECT a.currency AS cur,
			CASE WHEN (t.flow='out') = (t.env='business') THEN t.account_amount_minor ELSE -t.account_amount_minor END AS v, 1 AS n
			FROM fin_transactions t JOIN fin_accounts a ON a.id=t.account_id
			WHERE t.deleted_at IS NULL AND t.kind<>'transfer' AND t.env<>a.env
		UNION ALL
		SELECT r.platform, (CASE WHEN fa.env='business' THEN -1 ELSE 1 END) * (CASE WHEN fa.currency=r.platform THEN r.from_minor ELSE r.to_minor END), 0
			FROM fin_transfers r JOIN fin_accounts fa ON fa.id=r.from_account_id
			WHERE r.deleted_at IS NULL AND r.method='settle'
		) GROUP BY cur`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		o := Owed{From: Business, To: Personal}
		var v int64
		if rows.Scan(&o.Currency, &v, &o.Entries) != nil || v == 0 {
			continue
		}
		if v < 0 {
			v, o.From, o.To = -v, Personal, Business
		}
		o.Amount = Amount(v)
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out
}

func otherEnv(env string) string {
	if env == Personal {
		return Business
	}
	return Personal
}

// sameJob pairs the built-in categories that mean the same thing in both ledgers.
var sameJob = [][2]string{ // personal, business
	{"Subscriptions", "Software and Tools"}, {"Utilities", "Internet and Communication"}, {"Transport", "Travel"},
	{"Bank & Transfer Fees", "Transaction Fees"}, {"Freelance Income", "Service Income"},
}

// matchCategory finds the category of the other ledger with the same name or
// meaning. It returns 0 (uncategorised) when nothing fits.
func matchCategory(tx *sql.Tx, id int64, env, kind string) int64 {
	var name string
	if id <= 0 || tx.QueryRow(`SELECT name FROM fin_categories WHERE id=?`, id).Scan(&name) != nil {
		return 0
	}
	find := func(n string) (x int64) {
		tx.QueryRow(`SELECT id FROM fin_categories WHERE env=? AND kind=? AND archived=0 AND name=? COLLATE NOCASE`, env, kind, n).Scan(&x)
		return
	}
	if x := find(name); x > 0 {
		return x
	}
	for _, p := range sameJob {
		if env == Business && p[0] == name {
			return find(p[1])
		}
		if env == Personal && p[1] == name {
			return find(p[0])
		}
	}
	return 0
}

// shareable explains why an entry can't change ledger, or returns nil.
func shareable(t *Transaction) error {
	switch {
	case t.DeletedAt != "":
		return userErr("%q is in Trash", t.Title)
	case t.Kind == "transfer" || t.TransferID > 0:
		return userErr("%q is part of a transfer, which belongs to its accounts", t.Title)
	case t.BillID > 0:
		return userErr("%q pays a %s bill. Change the bill instead", t.Title, t.Env)
	}
	return nil
}

// MoveResult reports a move between ledgers.
type MoveResult struct {
	Moved         int      `json:"moved"`
	Uncategorised int      `json:"uncategorised"`
	Skipped       []string `json:"skipped"`
}

// MoveTransactions makes entries count in the other ledger. The account the
// money moved in stays the same. category 0 = match by name.
func (s *Service) MoveTransactions(ids []int64, env string, category int64) (*MoveResult, error) {
	if !ValidEnv(env) {
		return nil, userErr("choose Personal or Business")
	}
	if len(ids) == 0 || len(ids) > 1000 {
		return nil, userErr("choose between 1 and 1000 entries")
	}
	res := &MoveResult{Skipped: []string{}}
	var list []*Transaction
	for _, id := range ids {
		t, err := s.Transaction(id)
		if err != nil {
			return nil, err
		}
		if t.Env == env {
			continue
		}
		if err := shareable(t); err != nil {
			res.Skipped = append(res.Skipped, err.Error())
			continue
		}
		if category > 0 {
			if err := s.categoryOK(category, env, t.Kind); err != nil {
				return nil, err
			}
		}
		list = append(list, t)
	}
	err := s.DB.Tx(func(tx *sql.Tx) error {
		for _, t := range list {
			cat := category
			if cat == 0 {
				cat = matchCategory(tx, t.CategoryID, env, t.Kind)
			}
			if cat == 0 {
				res.Uncategorised++
			}
			if _, err := tx.Exec(`UPDATE fin_transactions SET env=?, category_id=?, updated_at=? WHERE id=?`, env, nullID(cat), store.Now(), t.ID); err != nil {
				return err
			}
			s.audit(tx, "move", "transaction", t.ID, fmt.Sprintf("Moved from %s to %s: %s", envLabel(t.Env), envLabel(env), t.Title), t, map[string]any{"env": env, "categoryId": cat})
			res.Moved++
		}
		return nil
	})
	return res, err
}

// SplitInput divides one entry between the two ledgers.
type SplitInput struct {
	ID         int64  `json:"id"`
	Amount     Amount `json:"amount"`     // the other ledger's share, in the entry's currency
	CategoryID int64  `json:"categoryId"` // in the other ledger; 0 = match by name
}

// SplitTransaction gives part of an entry to the other ledger. Both parts keep
// the date, account, frozen rates and invoice, and add up exactly to the original.
func (s *Service) SplitTransaction(in SplitInput) (*Transaction, error) {
	t, err := s.Transaction(in.ID)
	if err != nil {
		return nil, err
	}
	if err := shareable(t); err != nil {
		return nil, err
	}
	if t.SplitID > 0 {
		return nil, userErr("%q is already split. Join it first to change the shares", t.Title)
	}
	share := int64(in.Amount)
	total, accTotal := int64(t.Amount), int64(t.AccountAmount)
	if share <= 0 || share >= total {
		return nil, userErr("the share must be more than zero and less than %s", FormatMoney(total, t.Currency))
	}
	accShare := share
	if accTotal != total {
		r := newRat(share, total)
		r.Mul(r, newRat(accTotal, 1))
		accShare = roundRat(r)
	}
	if accShare <= 0 || accShare >= accTotal {
		return nil, userErr("that share is too small to record in the account's currency")
	}
	env := otherEnv(t.Env)
	if err := s.categoryOK(in.CategoryID, env, t.Kind); err != nil {
		return nil, err
	}
	err = s.DB.Tx(func(tx *sql.Tx) error {
		cat := in.CategoryID
		if cat == 0 {
			cat = matchCategory(tx, t.CategoryID, env, t.Kind)
		}
		row := txRow{id: t.ID, env: t.Env, kind: t.Kind, flow: t.Flow, title: t.Title, date: t.Date, accountID: t.AccountID, amount: total - share, currency: t.Currency,
			accAmount: accTotal - accShare, fx: t.FX, categoryID: t.CategoryID, contactID: t.ContactID, invoiceID: t.InvoiceID, method: t.PaymentMethod, desc: t.Description, project: t.Project}
		if _, err := s.writeTx(tx, row); err != nil {
			return err
		}
		row.id, row.env, row.categoryID, row.amount, row.accAmount = 0, env, cat, share, accShare
		id, err := s.writeTx(tx, row)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE fin_transactions SET split_id=? WHERE id IN (?,?)`, t.ID, t.ID, id); err != nil {
			return err
		}
		msg := fmt.Sprintf("Split %s: %s stays %s, %s to %s", t.Title, FormatMoney(total-share, t.Currency), t.Env, FormatMoney(share, t.Currency), env)
		s.audit(tx, "split", "transaction", t.ID, msg, t, in)
		s.audit(tx, "split", "transaction", id, msg, nil, in)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Transaction(t.ID)
}

// JoinSplit puts the parts of a split back into one entry.
func (s *Service) JoinSplit(id int64) (*Transaction, error) {
	t, err := s.Transaction(id)
	if err != nil {
		return nil, err
	}
	if t.SplitID == 0 {
		return nil, userErr("%q isn't split", t.Title)
	}
	var ids []int64
	rows, err := s.DB.Query(`SELECT id FROM fin_transactions WHERE split_id=? ORDER BY id`, t.SplitID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x int64
		rows.Scan(&x)
		ids = append(ids, x)
	}
	rows.Close()
	if len(ids) != 2 {
		return nil, userErr("the other part was deleted permanently, so there is nothing to join")
	}
	a, err := s.Transaction(ids[0])
	if err != nil {
		return nil, err
	}
	b, err := s.Transaction(ids[1])
	if err != nil {
		return nil, err
	}
	if a.DeletedAt != "" || b.DeletedAt != "" {
		return nil, userErr("one part is in Trash. Restore it first")
	}
	if a.AccountID != b.AccountID || a.Currency != b.Currency || a.Date != b.Date || a.Kind != b.Kind || a.InvoiceID != b.InvoiceID {
		return nil, userErr("the parts were edited and no longer match (date, account or currency)")
	}
	err = s.DB.Tx(func(tx *sql.Tx) error {
		if _, err := s.writeTx(tx, txRow{id: a.ID, env: a.Env, kind: a.Kind, flow: a.Flow, title: a.Title, date: a.Date, accountID: a.AccountID, amount: int64(a.Amount + b.Amount),
			currency: a.Currency, accAmount: int64(a.AccountAmount + b.AccountAmount), fx: a.FX, categoryID: a.CategoryID, contactID: a.ContactID, invoiceID: a.InvoiceID,
			method: a.PaymentMethod, desc: a.Description, project: a.Project}); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE fin_transactions SET split_id=0 WHERE split_id=?`, t.SplitID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE fin_transactions SET deleted_at=?, client_ref=NULL, updated_at=? WHERE id=?`, store.Now(), store.Now(), b.ID); err != nil {
			return err
		}
		s.audit(tx, "join", "transaction", a.ID, "Joined the two parts of "+a.Title, []any{a, b}, nil)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Transaction(a.ID)
}

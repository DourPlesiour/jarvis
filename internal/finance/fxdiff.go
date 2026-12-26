package finance

import "sort"

// FXEvent is one conversion between currencies, compared with the market rate
// frozen when it was recorded.
type FXEvent struct {
	Date         string `json:"date"`
	Kind         string `json:"kind"`   // transfer | income | expense
	Method       string `json:"method"` // withdrawal | p2p | payment method
	Title        string `json:"title"`
	Sent         int64  `json:"sent"`
	SentCurrency string `json:"sentCurrency"`
	Got          int64  `json:"got"`
	GotCurrency  string `json:"gotCurrency"`
	YourRate     string `json:"yourRate"`
	MarketRate   string `json:"marketRate"`
	Market       int64  `json:"market"` // what the market rate would have given
	Diff         int64  `json:"diff"`   // negative = lost to the rate
	DiffCurrency string `json:"diffCurrency"`
	TransferID   int64  `json:"transferId,omitempty"`
	TxID         int64  `json:"txId,omitempty"`
}

// FXSummary is every conversion in a period and what the rates cost or gained.
type FXSummary struct {
	Events    []FXEvent `json:"events"`
	Transfers int64     `json:"transfers"`
	Payments  int64     `json:"payments"`
	Total     int64     `json:"total"`
	Currency  string    `json:"currency"`
}

func (f FXSummary) recent(n int) FXSummary {
	if len(f.Events) > n {
		f.Events = f.Events[:n]
	}
	return f
}

// marketValue converts an amount at the frozen market rates.
func marketValue(fx FX, minor int64, from, to string) (int64, bool) {
	if from == to || !fx.Valid() || minor <= 0 {
		return 0, false
	}
	v, err := fx.Convert(minor, from, to)
	return v, err == nil && v > 0
}

// FXDifferences lists the conversions of a period: transfers between accounts
// in different currencies, and entries whose money reached (or left) an
// account in another currency.
func (s *Service) FXDifferences(p ReportParams) FXSummary {
	out := FXSummary{Events: []FXEvent{}, Currency: p.Currency}
	add := func(e FXEvent, fx FX, sign int64) {
		m, ok := marketValue(fx, e.Sent, e.SentCurrency, e.GotCurrency)
		if !ok {
			return
		}
		d, err := fx.Convert(sign*(e.Got-m), e.GotCurrency, p.Currency)
		if err != nil {
			return
		}
		e.Market, e.Diff, e.DiffCurrency = m, d, p.Currency
		e.YourRate, e.MarketRate = RateString(newRat(e.Got, e.Sent)), RateString(newRat(m, e.Sent))
		out.Events = append(out.Events, e)
		if e.Kind == "transfer" {
			out.Transfers += d
		} else {
			out.Payments += d
		}
	}

	q := `SELECT r.id, r.date, r.method, r.platform, fa.name, ta.name, r.from_minor, fa.currency, r.to_minor, ta.currency, x.fx_usd_bdt, x.fx_usd_aud
		FROM fin_transfers r JOIN fin_accounts fa ON fa.id=r.from_account_id JOIN fin_accounts ta ON ta.id=r.to_account_id
		JOIN fin_transactions x ON x.transfer_id=r.id AND x.kind='transfer' AND x.flow='in'
		WHERE r.deleted_at IS NULL AND fa.currency<>ta.currency AND r.date>=? AND r.date<=?`
	args := []any{p.From, p.To}
	if p.Env != All && p.Env != "" {
		// a transfer belongs to every ledger it touches
		q += ` AND (fa.env=? OR ta.env=?)`
		args = append(args, p.Env, p.Env)
	}
	if rows, err := s.DB.Query(q, args...); err == nil {
		for rows.Next() {
			e := FXEvent{Kind: "transfer"}
			var platform, from, to string
			var fx FX
			if rows.Scan(&e.TransferID, &e.Date, &e.Method, &platform, &from, &to, &e.Sent, &e.SentCurrency, &e.Got, &e.GotCurrency, &fx.USDBDT, &fx.USDAUD) != nil {
				continue
			}
			label, suffix, _ := transferLabels(e.Method, platform)
			e.Title = label + ": " + from + " → " + to + suffix
			add(e, fx, 1)
		}
		rows.Close()
	}

	w, wargs := envWhere(p.Env, "t.")
	q = `SELECT t.id, t.date, t.kind, t.payment_method, t.title, t.amount_minor, t.currency, t.account_amount_minor, a.currency, t.fx_usd_bdt, t.fx_usd_aud
		FROM fin_transactions t JOIN fin_accounts a ON a.id=t.account_id
		WHERE t.deleted_at IS NULL AND t.kind<>'transfer' AND t.currency<>a.currency AND t.date>=? AND t.date<=?` + w
	if rows, err := s.DB.Query(q, append([]any{p.From, p.To}, wargs...)...); err == nil {
		for rows.Next() {
			var e FXEvent
			var fx FX
			if rows.Scan(&e.TxID, &e.Date, &e.Kind, &e.Method, &e.Title, &e.Sent, &e.SentCurrency, &e.Got, &e.GotCurrency, &fx.USDBDT, &fx.USDAUD) != nil {
				continue
			}
			sign := int64(1)
			if e.Kind == "expense" {
				sign = -1 // paying more than the market rate is a loss
			}
			add(e, fx, sign)
		}
		rows.Close()
	}
	sort.SliceStable(out.Events, func(i, j int) bool {
		a, b := out.Events[i], out.Events[j]
		if a.Date != b.Date {
			return a.Date > b.Date
		}
		return a.TransferID > b.TransferID
	})
	out.Total = out.Transfers + out.Payments
	return out
}

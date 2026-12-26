package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"time"

	"jarvis/internal/store"
)

// RateProvider is a public exchange-rate source (USD base).
type RateProvider struct {
	Name string
	URL  string
	// parse returns BDT and AUD per 1 USD plus the provider's own timestamp.
	parse func(body []byte) (bdt, aud float64, when string, err error)
}

// Providers are tried in order. Both are free and need no API key.
var Providers = []RateProvider{
	{Name: "open.er-api.com", URL: "https://open.er-api.com/v6/latest/USD", parse: func(b []byte) (float64, float64, string, error) {
		var r struct {
			Result string             `json:"result"`
			When   string             `json:"time_last_update_utc"`
			Rates  map[string]float64 `json:"rates"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return 0, 0, "", err
		}
		if r.Result != "success" {
			return 0, 0, "", fmt.Errorf("provider answered %q", r.Result)
		}
		return r.Rates["BDT"], r.Rates["AUD"], r.When, nil
	}},
	{Name: "fawazahmed0 currency-api", URL: "https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@latest/v1/currencies/usd.json", parse: parseCurrencyAPI},
	{Name: "currency-api (mirror)", URL: "https://latest.currency-api.pages.dev/v1/currencies/usd.json", parse: parseCurrencyAPI},
}

func parseCurrencyAPI(b []byte) (float64, float64, string, error) {
	var r struct {
		Date string             `json:"date"`
		USD  map[string]float64 `json:"usd"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, 0, "", err
	}
	return r.USD["bdt"], r.USD["aud"], r.Date, nil
}

type rateAttempt struct {
	At     time.Time
	OK     bool
	Error  string
	Source string
}

// sanityCheckRates rejects numbers that can't be right (typos, broken feeds).
func sanityCheckRates(f FX) error {
	b, err := ParseRate(f.USDBDT)
	if err != nil {
		return userErr("BDT rate: %v", err)
	}
	a, err := ParseRate(f.USDAUD)
	if err != nil {
		return userErr("AUD rate: %v", err)
	}
	bf, _ := b.Float64()
	af, _ := a.Float64()
	if bf < 20 || bf > 1000 {
		return userErr("1 USD = %s BDT looks wrong (expected roughly 80–200)", f.USDBDT)
	}
	if af < 0.3 || af > 5 {
		return userErr("1 USD = %s AUD looks wrong (expected roughly 1.2–2)", f.USDAUD)
	}
	return nil
}

func floatRate(v float64) string {
	return RateString(new(big.Rat).SetFloat64(v))
}

// RefreshRates downloads current rates, trying each provider in turn, and
// caches the first sane answer. Failure is normal when offline and never
// blocks anything else.
func (s *Service) RefreshRates(ctx context.Context) (*RateRecord, error) {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if s.Offline != nil && s.Offline() {
		return nil, userErr("Offline mode is on, so Jarvis doesn't use the internet. Turn it off in Settings › Privacy, or enter rates by hand")
	}
	var errs []string
	for _, p := range Providers {
		rec, err := s.fetchFrom(ctx, p)
		if s.NetLog != nil {
			res := "ok"
			if err != nil {
				res = err.Error()
			}
			s.NetLog(p.URL, "Exchange rates", "nothing about you — a plain download", res)
		}
		if err == nil {
			s.lastRate = rateAttempt{At: time.Now(), OK: true, Source: p.Name}
			return rec, nil
		}
		errs = append(errs, p.Name+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
	}
	msg := "couldn't reach any exchange-rate service (offline?)"
	if len(errs) > 0 {
		msg += " — " + errs[0]
	}
	s.lastRate = rateAttempt{At: time.Now(), OK: false, Error: msg}
	return nil, errors.New(msg)
}

func (s *Service) fetchFrom(ctx context.Context, p RateProvider) (*RateRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", p.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Jarvis/6")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	bdt, aud, when, err := p.parse(body)
	if err != nil {
		return nil, fmt.Errorf("unexpected answer: %v", err)
	}
	if bdt <= 0 || aud <= 0 {
		return nil, errors.New("answer didn't include BDT and AUD")
	}
	f := FX{USDBDT: floatRate(bdt), USDAUD: floatRate(aud)}
	if err := sanityCheckRates(f); err != nil {
		return nil, err
	}
	rec := &RateRecord{FetchedAt: store.Now(), Source: p.Name, USDBDT: f.USDBDT, USDAUD: f.USDAUD, ProviderTime: when}
	res, err := s.DB.Exec(`INSERT INTO fin_rates(fetched_at,source,usd_bdt,usd_aud,provider_time) VALUES(?,?,?,?,?)`,
		rec.FetchedAt, rec.Source, rec.USDBDT, rec.USDAUD, rec.ProviderTime)
	if err != nil {
		return nil, err
	}
	rec.ID, _ = res.LastInsertId()
	// keep the cache small: one row per fetch is plenty for a year of history
	s.DB.Exec(`DELETE FROM fin_rates WHERE id NOT IN (SELECT id FROM fin_rates ORDER BY id DESC LIMIT 2000)`)
	return rec, nil
}

// RateRecord is one cached download.
type RateRecord struct {
	ID           int64  `json:"id"`
	FetchedAt    string `json:"fetchedAt"`
	Source       string `json:"source"`
	USDBDT       string `json:"usdBdt"`
	USDAUD       string `json:"usdAud"`
	ProviderTime string `json:"providerTime"`
}

// LatestRates returns the newest cached download, if any.
func (s *Service) LatestRates() (*RateRecord, error) {
	var r RateRecord
	err := s.DB.QueryRow(`SELECT id,fetched_at,source,usd_bdt,usd_aud,provider_time FROM fin_rates ORDER BY id DESC LIMIT 1`).
		Scan(&r.ID, &r.FetchedAt, &r.Source, &r.USDBDT, &r.USDAUD, &r.ProviderTime)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// RateHistory lists cached downloads, newest first.
func (s *Service) RateHistory(limit int) ([]RateRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 60
	}
	rows, err := s.DB.Query(`SELECT id,fetched_at,source,usd_bdt,usd_aud,provider_time FROM fin_rates ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RateRecord{}
	for rows.Next() {
		var r RateRecord
		rows.Scan(&r.ID, &r.FetchedAt, &r.Source, &r.USDBDT, &r.USDAUD, &r.ProviderTime)
		out = append(out, r)
	}
	return out, nil
}

// StaleAfter is how old cached rates may be before the interface flags them.
const StaleAfter = 24 * time.Hour

// CurrentFX returns the rates used for new entries right now: the manual
// override if switched on, otherwise the newest cached download. Source is
// "manual", "live" (fresh) or "cached" (older than StaleAfter), or "none"
// when no rate has ever been available.
func (s *Service) CurrentFX() FX {
	st := s.Settings()
	if st.ManualRates {
		f := FX{USDBDT: st.ManualUSDBDT, USDAUD: st.ManualUSDAUD, Source: "manual", AsOf: st.ManualRatesSetAt}
		if f.Valid() {
			return f
		}
	}
	r, err := s.LatestRates()
	if err != nil {
		return FX{Source: "none"}
	}
	src := "live"
	if time.Since(store.ParseTime(r.FetchedAt)) > StaleAfter {
		src = "cached"
	}
	return FX{USDBDT: r.USDBDT, USDAUD: r.USDAUD, Source: src, AsOf: r.FetchedAt}
}

// RatesInfo summarises the rate state for the interface.
func (s *Service) RatesInfo() map[string]any {
	st := s.Settings()
	cur := s.CurrentFX()
	latest, _ := s.LatestRates()
	s.rateMu.Lock()
	last := s.lastRate
	s.rateMu.Unlock()
	out := map[string]any{
		"current": cur, "latest": latest, "manual": st.ManualRates, "manualUsdBdt": st.ManualUSDBDT, "manualUsdAud": st.ManualUSDAUD,
		"autoRefreshHours": st.RateAutoRefreshHours, "stale": cur.Source == "cached" || cur.Source == "none",
	}
	if !last.At.IsZero() {
		out["lastAttempt"] = map[string]any{"at": store.FormatTime(last.At), "ok": last.OK, "error": last.Error, "source": last.Source}
	}
	if cur.Valid() {
		cross := map[string]string{}
		for _, a := range Currencies {
			for _, b := range Currencies {
				if a != b {
					r, _ := cur.Rate(a, b)
					cross[a+b] = RateString(r)
				}
			}
		}
		out["cross"] = cross
	}
	return out
}

// RatesDue reports whether an automatic refresh should run.
func (s *Service) RatesDue() bool {
	if s.Offline != nil && s.Offline() {
		return false
	}
	st := s.Settings()
	s.rateMu.Lock()
	last := s.lastRate
	s.rateMu.Unlock()
	// after a failed attempt wait 15 minutes before trying again
	if !last.At.IsZero() && !last.OK && time.Since(last.At) < 15*time.Minute {
		return false
	}
	r, err := s.LatestRates()
	if err != nil {
		return true
	}
	return time.Since(store.ParseTime(r.FetchedAt)) > time.Duration(st.RateAutoRefreshHours)*time.Hour
}

// fxFor resolves the rates for a new entry: explicitly entered rates win,
// then the current rates.
func (s *Service) fxFor(entered *FX) (FX, error) {
	if entered != nil && (entered.USDBDT != "" || entered.USDAUD != "") {
		f := FX{USDBDT: entered.USDBDT, USDAUD: entered.USDAUD, Source: "entered", AsOf: store.Now()}
		if !f.Valid() {
			return FX{}, userErr("enter both exchange rates (BDT and AUD per 1 USD)")
		}
		if err := sanityCheckRates(f); err != nil {
			return FX{}, err
		}
		return f, nil
	}
	return s.CurrentFX(), nil
}

// FixMissingConversions fills in conversions for entries recorded while no
// exchange rate was available, using rates the user enters explicitly. It never
// touches entries that already have rates.
func (s *Service) FixMissingConversions(f FX) (int, error) {
	f.Source, f.AsOf = "entered", store.Now()
	if !f.Valid() {
		return 0, userErr("enter both exchange rates (BDT and AUD per 1 USD)")
	}
	if err := sanityCheckRates(f); err != nil {
		return 0, err
	}
	rows, err := s.DB.Query(`SELECT id, amount_minor, currency FROM fin_transactions WHERE fx_usd_bdt='' OR fx_usd_aud=''`)
	if err != nil {
		return 0, err
	}
	type item struct {
		id, amt int64
		cur     string
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.amt, &it.cur)
		items = append(items, it)
	}
	rows.Close()
	for _, it := range items {
		b, u, a := f.ConvertAll(it.amt, it.cur)
		s.DB.Exec(`UPDATE fin_transactions SET fx_usd_bdt=?, fx_usd_aud=?, fx_source='entered', fx_as_of=?, amt_bdt=?, amt_usd=?, amt_aud=?, updated_at=? WHERE id=?`,
			f.USDBDT, f.USDAUD, f.AsOf, *b, *u, *a, store.Now(), it.id)
	}
	s.DB.Exec(`UPDATE fin_invoices SET fx_usd_bdt=?, fx_usd_aud=?, fx_source='entered' WHERE fx_usd_bdt='' OR fx_usd_aud=''`, f.USDBDT, f.USDAUD)
	s.DB.Exec(`UPDATE fin_bills SET fx_usd_bdt=?, fx_usd_aud=? WHERE fx_usd_bdt='' OR fx_usd_aud=''`, f.USDBDT, f.USDAUD)
	s.DB.Exec(`UPDATE fin_accounts SET fx_usd_bdt=?, fx_usd_aud=? WHERE fx_usd_bdt='' OR fx_usd_aud=''`, f.USDBDT, f.USDAUD)
	if len(items) > 0 {
		s.audit(nil, "update", "rates", 0, "Filled missing conversions for "+strconv.Itoa(len(items))+" transaction(s) with entered rates 1 USD = "+f.USDBDT+" BDT / "+f.USDAUD+" AUD", nil, f)
	}
	return len(items), nil
}

// MissingConversions counts entries without frozen rates.
func (s *Service) MissingConversions() int {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM fin_transactions WHERE deleted_at IS NULL AND (fx_usd_bdt='' OR fx_usd_aud='')`).Scan(&n)
	return n
}

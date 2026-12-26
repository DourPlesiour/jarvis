package finance

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Supported currencies. All three use two decimal places, so every amount is
// stored as an integer number of minor units (paisa / cents). Floating point
// is never used for money.
const (
	BDT = "BDT"
	USD = "USD"
	AUD = "AUD"
)

// Currencies lists the supported currencies in display order.
var Currencies = []string{BDT, USD, AUD}

// CurrencyInfo describes a currency for formatting.
type CurrencyInfo struct {
	Code   string `json:"code"`
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
}

// CurrencyInfos is sent to the interface.
var CurrencyInfos = []CurrencyInfo{
	{BDT, "৳", "Bangladeshi Taka"},
	{USD, "$", "US Dollar"},
	{AUD, "A$", "Australian Dollar"},
}

// ValidCurrency reports whether c is supported.
func ValidCurrency(c string) bool { return c == BDT || c == USD || c == AUD }

// Symbol returns the currency symbol.
func Symbol(c string) string {
	for _, ci := range CurrencyInfos {
		if ci.Code == c {
			return ci.Symbol
		}
	}
	return c
}

// Amount is an amount in minor units that accepts "1,234.56", "1234.5" or a
// JSON number when decoding. It always encodes as a decimal string.
type Amount int64

// UnmarshalJSON parses a decimal amount.
func (a *Amount) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == `""` {
		*a = 0
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		s = str
	}
	v, err := ParseAmount(s)
	if err != nil {
		return err
	}
	*a = Amount(v)
	return nil
}

// MarshalJSON writes the amount as a plain decimal string ("1234.50").
func (a Amount) MarshalJSON() ([]byte, error) { return json.Marshal(FormatPlain(int64(a))) }

// ErrAmount is returned for amounts that can't be parsed.
var ErrAmount = errors.New("invalid amount")

// maxMinor keeps amounts far away from int64 overflow even after conversion
// (one trillion in any currency).
const maxMinor = int64(1e14)

// ParseAmount converts a decimal string to minor units. Up to two decimals are
// accepted; thousands separators, spaces and currency symbols are ignored.
func ParseAmount(s string) (int64, error) {
	s = strings.TrimSpace(s)
	for _, sym := range []string{"৳", "A$", "$", "BDT", "USD", "AUD", "Tk", "tk"} {
		s = strings.ReplaceAll(s, sym, "")
	}
	s = strings.NewReplacer(",", "", " ", "", " ", "", "_", "").Replace(s)
	if s == "" {
		return 0, nil
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg, s = true, s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return 0, fmt.Errorf("%w: %q", ErrAmount, s)
	}
	if hasDot && len(frac) > 2 {
		// allow trailing zeros like "10.500" but never silently drop real digits
		if strings.TrimRight(frac[2:], "0") != "" {
			return 0, fmt.Errorf("%w: use at most two decimal places", ErrAmount)
		}
		frac = frac[:2]
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if whole == "" {
		whole = "0"
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%w: %q", ErrAmount, s)
		}
	}
	if len(whole) > 13 {
		return 0, fmt.Errorf("%w: too large", ErrAmount)
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := w*100 + f
	if v > maxMinor {
		return 0, fmt.Errorf("%w: too large", ErrAmount)
	}
	if neg {
		v = -v
	}
	return v, nil
}

// FormatPlain formats minor units as "1234.50" (no grouping), for inputs and exports.
func FormatPlain(minor int64) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	s := fmt.Sprintf("%d.%02d", minor/100, minor%100)
	if neg {
		s = "-" + s
	}
	return s
}

// FormatGrouped formats minor units as "1,234.50".
func FormatGrouped(minor int64) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	s := fmt.Sprintf("%s.%02d", b.String(), minor%100)
	if neg {
		s = "-" + s
	}
	return s
}

// FormatMoney formats with the currency symbol: "৳ 1,234.50", "-$12.00", "A$ 5.00".
func FormatMoney(minor int64, cur string) string {
	sym := Symbol(cur)
	if minor < 0 {
		return "-" + sym + " " + FormatGrouped(-minor)
	}
	return sym + " " + FormatGrouped(minor)
}

// ---------------------------------------------------------------- rates

// ParseRate parses a positive decimal exchange rate.
func ParseRate(s string) (*big.Rat, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return nil, errors.New("rate is empty")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() <= 0 {
		return nil, fmt.Errorf("invalid exchange rate %q", s)
	}
	return r, nil
}

// RateString stores a rate with up to 10 decimal places, trailing zeros removed.
func RateString(r *big.Rat) string {
	s := r.FloatString(10)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// MulRound multiplies minor units by a rate, rounding half away from zero.
func MulRound(minor int64, rate *big.Rat) int64 {
	v := new(big.Rat).Mul(new(big.Rat).SetInt64(minor), rate)
	return roundRat(v)
}

// DivRound divides minor units by a rate, rounding half away from zero.
func DivRound(minor int64, rate *big.Rat) int64 {
	v := new(big.Rat).Quo(new(big.Rat).SetInt64(minor), rate)
	return roundRat(v)
}

func roundRat(v *big.Rat) int64 {
	num, den := new(big.Int).Set(v.Num()), v.Denom()
	neg := num.Sign() < 0
	if neg {
		num.Neg(num)
	}
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Mul(r, big.NewInt(2)).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return q.Int64()
}

// FX is a set of exchange rates captured at one moment: how many BDT and AUD
// one US dollar buys. Every cross rate is derived from these two numbers, so a
// transaction that stores its FX can always be shown in any currency using the
// rates of its own day — never today's.
type FX struct {
	USDBDT string `json:"usdBdt"`
	USDAUD string `json:"usdAud"`
	Source string `json:"source"` // live | cached | manual | entered | none
	AsOf   string `json:"asOf"`
}

// Valid reports whether both rates are present and parseable.
func (f FX) Valid() bool {
	if f.USDBDT == "" || f.USDAUD == "" {
		return false
	}
	_, e1 := ParseRate(f.USDBDT)
	_, e2 := ParseRate(f.USDAUD)
	return e1 == nil && e2 == nil
}

// perUSD returns how many units of cur one USD buys.
func (f FX) perUSD(cur string) (*big.Rat, error) {
	switch cur {
	case USD:
		return big.NewRat(1, 1), nil
	case BDT:
		return ParseRate(f.USDBDT)
	case AUD:
		return ParseRate(f.USDAUD)
	}
	return nil, fmt.Errorf("unsupported currency %s", cur)
}

// Rate returns how many units of `to` one unit of `from` buys.
func (f FX) Rate(from, to string) (*big.Rat, error) {
	if from == to {
		return big.NewRat(1, 1), nil
	}
	a, err := f.perUSD(from)
	if err != nil {
		return nil, err
	}
	b, err := f.perUSD(to)
	if err != nil {
		return nil, err
	}
	return new(big.Rat).Quo(b, a), nil
}

// Convert converts minor units between currencies with these rates.
func (f FX) Convert(minor int64, from, to string) (int64, error) {
	if from == to {
		return minor, nil
	}
	r, err := f.Rate(from, to)
	if err != nil {
		return 0, err
	}
	return MulRound(minor, r), nil
}

// ConvertAll returns the amount in BDT, USD and AUD. Missing rates give nil
// (the amount in its own currency is always known).
func (f FX) ConvertAll(minor int64, from string) (bdt, usd, aud *int64) {
	conv := func(to string) *int64 {
		if to == from {
			v := minor
			return &v
		}
		if !f.Valid() {
			return nil
		}
		v, err := f.Convert(minor, from, to)
		if err != nil {
			return nil
		}
		return &v
	}
	return conv(BDT), conv(USD), conv(AUD)
}

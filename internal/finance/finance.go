// Package finance is Jarvis's Finance & Accounting module: personal and
// business ledgers in BDT, USD and AUD, invoices, bills, recurring items,
// budgets, reports, exports and finance backups.
//
// Accounting model: a cash-basis transaction ledger (not full double-entry).
// Income and expenses are recognised when money moves. Invoices are
// receivables and bills are payables until payments are recorded against them;
// each payment is one income/expense transaction, so it can never be counted
// twice. Transfers move money between accounts and are never income or
// expense. Every transaction freezes the exchange rates of the moment it was
// recorded, so history is never recalculated with today's rates.
package finance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"jarvis/internal/store"
)

// Environments.
const (
	Personal = "personal"
	Business = "business"
	All      = "all" // consolidated view (reports and dashboard only)
)

// ValidEnv reports whether e is a ledger environment.
func ValidEnv(e string) bool { return e == Personal || e == Business }

// UserError is a validation problem shown to the user as-is.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

func userErr(format string, a ...any) error { return &UserError{fmt.Sprintf(format, a...)} }

// IsUserError reports whether err should be shown as a 400.
func IsUserError(err error) bool {
	var u *UserError
	return errors.As(err, &u)
}

// DuplicateError asks the user to confirm a probable duplicate entry.
type DuplicateError struct {
	Msg   string `json:"message"`
	Code  string `json:"code"` // duplicate | invoice_payment
	Match any    `json:"match,omitempty"`
}

func (e *DuplicateError) Error() string { return e.Msg }

// ErrNotFound is returned for missing records.
var ErrNotFound = errors.New("not found")

// Settings are stored as JSON under settings key "finance.settings".
type Settings struct {
	ReportingCurrency map[string]string `json:"reportingCurrency"` // env -> currency

	// Invoicing
	InvoicePrefix         string `json:"invoicePrefix"`
	InvoicePad            int    `json:"invoicePad"`
	DefaultDueDays        int    `json:"defaultDueDays"`
	DefaultCurrency       string `json:"defaultInvoiceCurrency"`
	DefaultTaxLabel       string `json:"defaultTaxLabel"`
	DefaultTaxRate        string `json:"defaultTaxRate"`  // percent, e.g. "2.9"
	DefaultTaxFixed       string `json:"defaultTaxFixed"` // fixed part, e.g. "0.30"
	DefaultTaxMode        string `json:"defaultTaxMode"`  // gateway | collect
	DefaultTerms          string `json:"defaultTerms"`
	DefaultPayment        string `json:"defaultPaymentInstructions"`
	BusinessName          string `json:"businessName"`
	BusinessAddress       string `json:"businessAddress"`
	BusinessEmail         string `json:"businessEmail"`
	BusinessPhone         string `json:"businessPhone"`
	BusinessWebsite       string `json:"businessWebsite"`
	BusinessTaxID         string `json:"businessTaxId"`
	Logo                  string `json:"logo"` // data: URL (PNG/JPEG), kept inside the database
	InvoiceAccentColor    string `json:"invoiceAccentColor"`
	DefaultDepositAccount int64  `json:"defaultDepositAccount"`

	// Exchange rates
	RateAutoRefreshHours int    `json:"rateAutoRefreshHours"`
	ManualRates          bool   `json:"manualRates"`
	ManualUSDBDT         string `json:"manualUsdBdt"`
	ManualUSDAUD         string `json:"manualUsdAud"`
	ManualRatesSetAt     string `json:"manualRatesSetAt"`

	// Backups
	BackupDir      string `json:"backupDir"`
	AutoBackupDays int    `json:"autoBackupDays"`
	BackupKeep     int    `json:"backupKeep"`

	// Budgets
	BudgetWarnPct int `json:"budgetWarnPct"`

	// Pro tools (off unless you switch them on)
	ProTools  bool              `json:"proTools"`
	CostTypes map[string]string `json:"costTypes,omitempty"` // category id -> goods | variable | marketing | fixed

	// Lock (hashes only; see lock.go)
	PINHash      string `json:"pinHash,omitempty"`
	PINSalt      string `json:"pinSalt,omitempty"`
	RecoveryHash string `json:"recoveryHash,omitempty"`
	LockIdleMin  int    `json:"lockIdleMinutes"`
}

const settingsKey = "finance.settings"

func defaultSettings(documents string) Settings {
	return Settings{
		ReportingCurrency:    map[string]string{Personal: BDT, Business: USD},
		InvoicePrefix:        "INV-",
		InvoicePad:           4,
		DefaultDueDays:       14,
		DefaultCurrency:      USD,
		DefaultTaxLabel:      "Card fee",
		DefaultTaxMode:       TaxGateway,
		DefaultTaxRate:       "0",
		DefaultTerms:         "Payment is due by the date shown above. Thank you for your business.",
		RateAutoRefreshHours: 6,
		BackupDir:            filepath.Join(documents, "Jarvis Backups", "Finance"),
		AutoBackupDays:       1,
		BackupKeep:           14,
		BudgetWarnPct:        80,
		LockIdleMin:          10,
		InvoiceAccentColor:   "#2a80e3",
	}
}

func (s *Settings) normalize(d Settings) {
	if s.ReportingCurrency == nil {
		s.ReportingCurrency = map[string]string{}
	}
	for _, e := range []string{Personal, Business} {
		if !ValidCurrency(s.ReportingCurrency[e]) {
			s.ReportingCurrency[e] = d.ReportingCurrency[e]
		}
	}
	if s.InvoicePad < 1 || s.InvoicePad > 10 {
		s.InvoicePad = d.InvoicePad
	}
	if s.DefaultDueDays < 0 || s.DefaultDueDays > 365 {
		s.DefaultDueDays = d.DefaultDueDays
	}
	if !ValidCurrency(s.DefaultCurrency) {
		s.DefaultCurrency = d.DefaultCurrency
	}
	if s.RateAutoRefreshHours <= 0 || s.RateAutoRefreshHours > 168 {
		s.RateAutoRefreshHours = d.RateAutoRefreshHours
	}
	if s.BackupDir == "" {
		s.BackupDir = d.BackupDir
	}
	if s.AutoBackupDays < 0 {
		s.AutoBackupDays = d.AutoBackupDays
	}
	if s.BackupKeep <= 0 {
		s.BackupKeep = d.BackupKeep
	}
	if s.BudgetWarnPct <= 0 || s.BudgetWarnPct > 100 {
		s.BudgetWarnPct = d.BudgetWarnPct
	}
	if s.LockIdleMin <= 0 || s.LockIdleMin > 240 {
		s.LockIdleMin = d.LockIdleMin
	}
	for id, k := range s.CostTypes {
		if !validCostType(k) {
			delete(s.CostTypes, id)
		}
	}
	if s.InvoiceAccentColor == "" {
		s.InvoiceAccentColor = d.InvoiceAccentColor
	}
}

// Service is the Finance module.
type Service struct {
	DB        *store.DB
	DataDir   string // %LOCALAPPDATA%\Jarvis
	Documents string
	Log       *log.Logger
	HTTP      *http.Client
	Notify    func(title, msg string)
	Offline   func() bool                             // true = never use the internet
	NetLog    func(url, purpose, sent, result string) // records every request
	// Now is replaceable in tests.
	Now func() time.Time

	mu       sync.Mutex
	setMu    sync.RWMutex
	cached   *Settings
	defaults Settings
	lock     lockState
	rateMu   sync.Mutex
	lastRate rateAttempt
}

// New creates the service and seeds default categories on first use.
func New(db *store.DB, dataDir, documents string, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.New(os.Stderr, "", log.LstdFlags)
	}
	s := &Service{DB: db, DataDir: dataDir, Documents: documents, Log: logger, Now: time.Now,
		HTTP: &http.Client{Timeout: 12 * time.Second}}
	s.defaults = defaultSettings(documents)
	s.Settings() // load the cache
	if err := s.seed(); err != nil {
		logger.Printf("finance: seeding defaults failed: %v", err)
	}
	return s
}

// AttachmentDir is where receipts and documents are kept (inside the data
// folder, never the install folder, so updates can't touch them).
func (s *Service) AttachmentDir() string { return filepath.Join(s.DataDir, "Finance", "Attachments") }

// OutputDir is where generated PDFs and exports are written.
func (s *Service) OutputDir() string { return filepath.Join(s.Documents, "Jarvis Finance") }

// Today returns the local calendar date (YYYY-MM-DD).
func (s *Service) Today() string { return s.Now().Format(DateFmt) }

// DateFmt is the stored date format.
const DateFmt = "2006-01-02"

// ParseDate validates a YYYY-MM-DD date.
func ParseDate(d string) (time.Time, error) {
	t, err := time.ParseInLocation(DateFmt, strings.TrimSpace(d), time.Local)
	if err != nil {
		return time.Time{}, userErr("invalid date %q (use YYYY-MM-DD)", d)
	}
	if t.Year() < 1970 || t.Year() > 2200 {
		return time.Time{}, userErr("date %s is out of range", d)
	}
	return t, nil
}

// Settings returns the finance settings (hashes included; strip before sending).
// They are cached in memory: code running inside a database transaction may
// call this without touching the database (it allows only one connection).
func (s *Service) Settings() Settings {
	s.setMu.RLock()
	c := s.cached
	s.setMu.RUnlock()
	if c == nil {
		var st Settings
		found, err := s.DB.GetSetting(settingsKey, &st)
		if err != nil || !found {
			st = s.defaults
		}
		st.normalize(s.defaults)
		s.setMu.Lock()
		s.cached = &st
		s.setMu.Unlock()
		c = &st
	}
	out := *c
	out.ReportingCurrency = map[string]string{}
	for k, v := range c.ReportingCurrency {
		out.ReportingCurrency[k] = v
	}
	return out
}

// ReloadSettings drops the cached settings (after a restore).
func (s *Service) ReloadSettings() {
	s.setMu.Lock()
	s.cached = nil
	s.setMu.Unlock()
}

func (s *Service) setCached(st Settings) {
	s.setMu.Lock()
	s.cached = &st
	s.setMu.Unlock()
}

// PublicSettings returns settings without secrets.
func (s *Service) PublicSettings() map[string]any {
	st := s.Settings()
	b, _ := json.Marshal(st)
	var m map[string]any
	json.Unmarshal(b, &m)
	delete(m, "pinHash")
	delete(m, "pinSalt")
	delete(m, "recoveryHash")
	m["pinSet"] = st.PINHash != ""
	return m
}

// SaveSettings validates and stores user-editable settings. Lock hashes are
// preserved (they change only through lock.go).
func (s *Service) SaveSettings(in Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.Settings()
	in.PINHash, in.PINSalt, in.RecoveryHash = cur.PINHash, cur.PINSalt, cur.RecoveryHash
	if in.ManualRates {
		f := FX{USDBDT: in.ManualUSDBDT, USDAUD: in.ManualUSDAUD}
		if !f.Valid() {
			return cur, userErr("enter both manual exchange rates (BDT and AUD per 1 USD)")
		}
		if err := sanityCheckRates(f); err != nil {
			return cur, err
		}
		if in.ManualUSDBDT != cur.ManualUSDBDT || in.ManualUSDAUD != cur.ManualUSDAUD || !cur.ManualRates {
			in.ManualRatesSetAt = store.Now()
		}
	}
	if in.Logo != "" && !(strings.HasPrefix(in.Logo, "data:image/png;base64,") || strings.HasPrefix(in.Logo, "data:image/jpeg;base64,")) {
		return cur, userErr("the logo must be a PNG or JPEG image")
	}
	if len(in.Logo) > 2<<20 {
		return cur, userErr("the logo is too large (keep it under 1.5 MB)")
	}
	if in.DefaultTaxRate != "" {
		if _, err := parsePercentBP(in.DefaultTaxRate); err != nil {
			return cur, err
		}
	}
	if in.DefaultTaxFixed = strings.TrimSpace(in.DefaultTaxFixed); in.DefaultTaxFixed != "" {
		if v, err := ParseAmount(in.DefaultTaxFixed); err != nil || v < 0 {
			return cur, userErr("the default fixed fee isn't valid")
		}
	}
	if in.DefaultTaxMode != "" && in.DefaultTaxMode != TaxCollect && in.DefaultTaxMode != TaxGateway {
		return cur, userErr("unknown tax mode %q", in.DefaultTaxMode)
	}
	in.InvoicePrefix = strings.TrimSpace(in.InvoicePrefix)
	if len(in.InvoicePrefix) > 20 {
		return cur, userErr("invoice prefix is too long")
	}
	in.normalize(s.defaults)
	if err := s.DB.SetSetting(settingsKey, in); err != nil {
		return cur, err
	}
	s.setCached(in)
	s.audit(nil, "update", "settings", 0, "Finance settings changed", nil, nil)
	return in, nil
}

func (s *Service) saveSettingsRaw(st Settings) error {
	st.normalize(s.defaults)
	if err := s.DB.SetSetting(settingsKey, st); err != nil {
		return err
	}
	s.setCached(st)
	return nil
}

// ReportingCurrency returns the default reporting currency of an environment.
func (s *Service) ReportingCurrency(env string) string {
	st := s.Settings()
	if env == All {
		return st.ReportingCurrency[Business]
	}
	if c := st.ReportingCurrency[env]; ValidCurrency(c) {
		return c
	}
	return USD
}

// ---------------------------------------------------------------- audit

func (s *Service) audit(tx *sql.Tx, action, entity string, id int64, summary string, before, after any) {
	enc := func(v any) string {
		if v == nil {
			return ""
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	q := `INSERT INTO fin_audit(at,action,entity,entity_id,summary,before,after) VALUES(?,?,?,?,?,?,?)`
	args := []any{store.Now(), action, entity, id, summary, enc(before), enc(after)}
	var err error
	if tx != nil {
		_, err = tx.Exec(q, args...)
	} else {
		_, err = s.DB.Exec(q, args...)
	}
	if err != nil {
		s.Log.Printf("finance audit write failed: %v", err)
	}
}

// AuditEntry is one row of the audit history.
type AuditEntry struct {
	ID       int64  `json:"id"`
	At       string `json:"at"`
	Action   string `json:"action"`
	Entity   string `json:"entity"`
	EntityID int64  `json:"entityId"`
	Summary  string `json:"summary"`
	Before   string `json:"before,omitempty"`
	After    string `json:"after,omitempty"`
}

// Audit lists recent audit entries, optionally for one entity.
func (s *Service) Audit(entity string, id int64, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 2000 {
		limit = 300
	}
	q := `SELECT id,at,action,entity,entity_id,summary,before,after FROM fin_audit`
	args := []any{}
	if entity != "" {
		q += ` WHERE entity=?`
		args = append(args, entity)
		if id > 0 {
			q += ` AND entity_id=?`
			args = append(args, id)
		}
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Action, &e.Entity, &e.EntityID, &e.Summary, &e.Before, &e.After); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- seed

var defaultCategories = map[string]map[string][]string{
	Personal: {
		"income":  {"Salary", "Freelance Income", "Investment Income", "Gifts", "Other Income"},
		"expense": {"Food", "Transport", "Shopping", "Rent", "Utilities", "Healthcare", "Education", "Entertainment", "Subscriptions", "Bank & Transfer Fees", "Other"},
	},
	Business: {
		"income":  {"Service Income", "Freelance Income", "Business Revenue", "Product Sales", "Investment Income", "Other Income"},
		"expense": {"Software and Tools", "Marketing", "Advertising", "Internet and Communication", "Equipment", "Outsourcing", "Salaries", "Office Expenses", "Transaction Fees", "Travel", "Rent", "Other"},
	},
}

func (s *Service) seed() error {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM fin_categories`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return s.DB.Tx(func(tx *sql.Tx) error {
		now := store.Now()
		for env, kinds := range defaultCategories {
			for kind, names := range kinds {
				for _, name := range names {
					if _, err := tx.Exec(`INSERT OR IGNORE INTO fin_categories(env,kind,name,builtin,created_at) VALUES(?,?,?,1,?)`, env, kind, name, now); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------- helpers

func nullID(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func clean(s string, max int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

func ctxBG() (context.Context, context.CancelFunc) { return store.Ctx() }

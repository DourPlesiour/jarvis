package finance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Tick runs scheduled Finance work. It is called every minute by Jarvis's
// background loop and never blocks normal use: rate downloads time out
// quickly and failures (e.g. offline) are only logged.
func (s *Service) Tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.Log.Printf("finance background task error: %v", r)
		}
	}()
	if s.RatesDue() {
		if _, err := s.RefreshRates(ctx); err != nil {
			s.Log.Printf("finance: exchange rates not refreshed: %v", err)
		}
	}
	if notes := s.RunAutoRecurring(); len(notes) > 0 && s.Notify != nil {
		s.Notify("Jarvis · Finance", "Recorded automatically:\n"+strings.Join(notes, "\n"))
	}
	st := s.Settings()
	if st.AutoBackupDays > 0 && time.Since(s.LastAutoBackup()) > time.Duration(st.AutoBackupDays)*24*time.Hour && s.hasData() {
		if _, err := s.CreateBackup(ctx, true, "Scheduled backup"); err != nil {
			s.Log.Printf("finance: automatic backup failed: %v", err)
			if s.Notify != nil {
				s.Notify("Jarvis · Finance backup failed", err.Error())
			}
		} else {
			s.pruneAutoBackups(st.BackupKeep)
		}
	}
	s.dailyReminder()
}

func (s *Service) hasData() bool {
	var n int
	s.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM fin_accounts)+(SELECT COUNT(*) FROM fin_invoices)`).Scan(&n)
	return n > 0
}

// dailyReminder notifies once a day about overdue and due-today items.
func (s *Service) dailyReminder() {
	if s.Notify == nil {
		return
	}
	today := s.Today()
	var last string
	s.DB.GetSetting("finance.lastReminder", &last)
	if last == today || s.Now().Hour() < 8 {
		return
	}
	items, err := s.UpcomingItems(All, 0)
	if err != nil {
		return
	}
	var due, overdue int
	for _, it := range items {
		if it.Overdue {
			overdue++
		} else if it.Date == today {
			due++
		}
	}
	s.DB.SetSetting("finance.lastReminder", today)
	if due+overdue == 0 {
		return
	}
	msg := ""
	if due > 0 {
		msg += fmt.Sprintf("%d payment(s) due today. ", due)
	}
	if overdue > 0 {
		msg += fmt.Sprintf("%d overdue item(s).", overdue)
	}
	s.Notify("Jarvis · Finance reminders", strings.TrimSpace(msg)+" Open Finance › Upcoming to review.")
}

// SaveInvoicePDF writes an invoice PDF into Documents\Jarvis Finance\Invoices
// and returns its path (an existing file with the same name is kept and a
// numbered name is used instead).
func (s *Service) SaveInvoicePDF(id int64) (string, error) {
	v, err := s.Invoice(id)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.OutputDir(), "Invoices")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := safeFileName(v.Number + " - " + v.CustomerName)
	p := filepath.Join(dir, base+".pdf")
	for i := 2; ; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d).pdf", base, i))
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if err := s.InvoicePDF(f, v); err != nil {
		f.Close()
		os.Remove(p)
		return "", err
	}
	return p, f.Close()
}

// IsOutputFile reports whether p is inside the finance output folder (only
// those files may be opened from the interface).
func (s *Service) IsOutputFile(p string) bool {
	root := filepath.Clean(s.OutputDir()) + string(filepath.Separator)
	c := filepath.Clean(p)
	return strings.HasPrefix(strings.ToLower(c), strings.ToLower(root)) && strings.EqualFold(filepath.Ext(c), ".pdf")
}
